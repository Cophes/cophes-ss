//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"mcss/recolector/firmante"
	"mcss/recolector/informe"
	"mcss/recolector/minecraftid"
)

const (
	memPrivada         = 0x20000
	memMapeada         = 0x40000 // heap de Java en memoria mapeada (ZGC)
	minTexto           = 6       // caracteres minimos de un texto en memoria
	maxTexto           = 512     // se corta lo que pase de aqui
	bloque             = 4 << 20
	paginasEjecutables = windows.PAGE_EXECUTE | windows.PAGE_EXECUTE_READ | windows.PAGE_EXECUTE_READWRITE | windows.PAGE_EXECUTE_WRITECOPY
)

type Modulo struct {
	Ruta    string `json:"ruta"`
	Base    uint64 `json:"base"`
	Tam     uint32 `json:"tam"`
	Sistema bool   `json:"sistema"`           // dentro de %windir% (firmado por catalogo)
	Firmado *bool  `json:"firmado,omitempty"` // firma incrustada; solo fuera de %windir%
}

type ProcesoJava struct {
	PID                  uint32                 `json:"pid"`
	Minecraft            bool                   `json:"minecraft"`
	Ruta                 string                 `json:"ruta"`
	Inicio               time.Time              `json:"inicio"`
	Perfil               string                 `json:"perfil"`
	LineaComandos        string                 `json:"-"`
	Modulos              []Modulo               `json:"modulos"`
	DLLPrefetchNoCargada []string               `json:"dll_prefetch_no_cargadas"`
	ZonasEjecutables     int                    `json:"zonas_ejecutables_sin_archivo"`
	BytesEjecutables     uint64                 `json:"bytes_zonas_ejecutables"`
	BytesLeidos          uint64                 `json:"bytes_leidos"`
	LecturaLimitada      bool                   `json:"lectura_limitada,omitempty"`
	LecturaMs            int64                  `json:"lectura_ms"`
	HilosTotal           int                    `json:"hilos_total"`
	HilosRaros           []HiloRaro             `json:"hilos_fuera_de_modulos"`
	PEPrivados           []RegionPE             `json:"pe_en_memoria_privada"`
	Desvios              []Desvio               `json:"funciones_desviadas"`
	AvisosDesvios        []string               `json:"avisos_desvios,omitempty"`
	HandlesEscritura     []HandleEscritura      `json:"handles_con_escritura"`
	ErrorHandles         string                 `json:"error_handles,omitempty"`
	TextosBytesAntes     int                    `json:"textos_bytes_antes_filtro"`
	TextosFiltrados      bool                   `json:"textos_filtrados_por_forma"`
	TextosBytes          int                    `json:"textos_bytes"`
	TextosGzip           int                    `json:"textos_bytes_gzip"`
	JarsAusentes         []JarAusente           `json:"jars_ausentes"`
	Textos               []string               `json:"-"`
	Comparados           int                    `json:"clientes_comparados,omitempty"`
	Clientes             int                    `json:"clientes_lista,omitempty"`
	Coincidencias        []informe.Coincidencia `json:"coincidencias_memoria"`
}

// javaw: linea de comandos, DLL cargadas con su firma y textos de memoria de clientes confirmados.
func javaw(s *Seccion) error {
	carpetasMinecraftActivas = nil
	carpetasMinecraftSinRuta = 0
	procesos, err := procesosJavaInfo()
	if err != nil {
		return err
	}
	lista := []*ProcesoJava{}
	if len(procesos) == 0 {
		s.add("NC", "Minecraft no confirmado: no hay procesos Java para identificar")
		s.Estado = "parcial"
		s.Datos = lista
		return nil
	}
	var confirmados []procesoJavaDetectado
	for _, proc := range procesos {
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, proc.PID)
		if err != nil {
			s.add("NC", "Java PID %d: no se pudo consultar el proceso para identificar el juego: %v", proc.PID, err)
			s.Estado = "parcial"
			continue
		}
		if !mismaCuenta(h) {
			windows.CloseHandle(h)
			s.Estado = "parcial"
			s.add("NC", "Se omitió un proceso Java de otra cuenta o sin propietario verificable")
			continue
		}
		linea, err := lineaComandosConError(h)
		ruta := rutaProceso(h)
		inicio, inicioOk := inicioProcesoHandle(h)
		windows.CloseHandle(h)
		if err != nil {
			s.add("NC", "Java PID %d: no se pudo consultar su linea de comandos", proc.PID)
			s.Estado = "parcial"
			continue
		}
		if !inicioOk {
			s.add("NC", "Java PID %d: no se pudo validar la identidad del proceso", proc.PID)
			s.Estado = "parcial"
			continue
		}
		identidad := minecraftid.Identificar(minecraftid.Proceso{
			Ruta: ruta, LineaComandos: linea, ProcesoPadre: proc.PadreNombre,
		})
		switch identidad.Estado {
		case minecraftid.Confirmado:
			limpia, secretos := ocultarSecretos(linea)
			confirmados = append(confirmados, procesoJavaDetectado{
				PID: proc.PID, Ruta: ruta, Inicio: inicio,
				LineaComandos: limpia, Secretos: secretos,
			})
		case minecraftid.Ambiguo:
			s.add("NC", "Java PID %d: no se pudo confirmar que sea Minecraft (%s)", proc.PID, identidad.Motivo)
			s.Estado = "parcial"
		}
	}
	if len(confirmados) == 0 {
		if s.Estado != "parcial" {
			s.add("NC", "Minecraft no confirmado: ningun proceso Java coincide con argumentos del cliente")
			s.Estado = "parcial"
		}
		s.Datos = lista
		return nil
	}

	var pids []uint32
	for _, p := range confirmados {
		pids = append(pids, p.PID)
	}
	permitida := pedirMemoria(pids)
	if !permitida {
		s.Estado = "parcial"
		s.add("NC", "Lectura de memoria omitida por decisión del usuario")
	}
	windir := strings.ToLower(os.Getenv("WINDIR")) + `\`
	var pfDLL []string
	if permitida {
		pfDLL = dllEnPrefetchJavaw()
	}
	for _, detectado := range confirmados {
		pid := detectado.PID
		p := &ProcesoJava{PID: pid, Minecraft: true, Ruta: detectado.Ruta, Inicio: detectado.Inicio,
			LineaComandos: detectado.LineaComandos}
		dir := minecraftid.DirJuego(p.LineaComandos)
		registrarCarpetaMinecraft(dir)
		if filepath.IsAbs(dir) {
			p.Perfil = filepath.Clean(dir)
		}
		if !p.Inicio.IsZero() && (inicioJava.IsZero() || p.Inicio.Before(inicioJava)) {
			inicioJava = p.Inicio
		}
		for _, r := range jarsComando(p.LineaComandos) {
			if _, err := os.Stat(r); err == nil {
				jarsDeProcesos = append(jarsDeProcesos, r)
			}
		}
		cl := strings.ToLower(p.LineaComandos)
		if strings.Contains(cl, "-javaagent") {
			s.alerta("MEDIA",
				p.Inicio, jarsComando(p.LineaComandos), "Minecraft (PID %d) se abrio con -javaagent %s", pid, strings.Join(jarsComando(p.LineaComandos), " "))
		}
		if strings.Contains(cl, "-xbootclasspath") {
			s.alerta("MEDIA", p.Inicio, nil,
				"Minecraft (PID %d) se abrio con -Xbootclasspath", pid)
		}
		if !permitida {
			lista = append(lista, p)
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, pid)
		if err != nil {
			s.add("NC", "Minecraft PID %d no se puede abrir para analizar su memoria: %v", pid, err)
			s.Estado = "parcial"
			lista = append(lista, p)
			continue
		}
		inicioActual, inicioOk := inicioProcesoHandle(h)
		if !inicioOk || !inicioActual.Equal(detectado.Inicio) || !mismaCuenta(h) {
			windows.CloseHandle(h)
			s.add("NC", "Minecraft PID %d cambio de proceso antes de analizar la memoria", pid)
			s.Estado = "parcial"
			lista = append(lista, p)
			continue
		}
		secretos := detectado.Secretos
		if p.Inicio.IsZero() {
			p.Inicio, _ = inicioProceso(pid)
		}
		p.Modulos, err = modulos(pid, windir)
		if err != nil || len(p.Modulos) == 0 {
			s.Estado = "parcial"
			s.add("NC", "Minecraft PID %d · no se pudo completar la lista de módulos", pid)
		}
		if len(p.Modulos) > 0 {
			p.Ruta = p.Modulos[0].Ruta
		}
		cargadas := map[string]bool{}
		for _, m := range p.Modulos {
			cargadas[strings.ToUpper(filepath.Base(m.Ruta))] = true
		}
		for _, d := range pfDLL {
			if !cargadas[d] {
				p.DLLPrefetchNoCargada = append(p.DLLPrefetchNoCargada, d)
			}
		}
		incompletos, interrumpida := leerMemoria(h, p, secretos)
		if interrumpida {
			s.Estado = "parcial"
			s.add("NC", "Minecraft PID %d · se interrumpió la consulta de regiones de memoria", pid)
		}
		if p.LecturaLimitada {
			s.Estado = "parcial"
			s.add("NC", "Minecraft PID %d · límite de lectura de memoria alcanzado", pid)
		}
		if p.BytesLeidos == 0 {
			s.Estado = "parcial"
			s.add("NC", "Minecraft PID %d · no se pudo leer la memoria", pid)
		} else if incompletos > 0 {
			s.Estado = "parcial"
			s.add("NC", "Minecraft PID %d · bloques de memoria sin leer por completo: %d", pid, incompletos)
		}
		p.JarsAusentes = jarsAusentes(p)
		var errHilos error
		p.HilosRaros, p.HilosTotal, errHilos = hilosRaros(pid, h, p.Modulos)
		if len(p.Modulos) == 0 {
			p.HilosRaros = nil
		}
		if errHilos != nil {
			s.add("NC", "hilos de Minecraft PID %d: %v", pid, errHilos)
			s.Estado = "parcial"
		} else if p.HilosRaros == nil {
			p.HilosRaros = []HiloRaro{}
		}
		if p.PEPrivados == nil {
			p.PEPrivados = []RegionPE{}
		}
		p.Desvios, p.AvisosDesvios = desvios(h, p.Modulos)
		if p.Desvios == nil {
			p.Desvios = []Desvio{}
		}
		if p.HandlesEscritura, err = handlesConEscritura(pid); err != nil {
			p.ErrorHandles = err.Error()
			s.Estado = "parcial"
		}
		windows.CloseHandle(h)
		lista = append(lista, p)

		limpio := errHilos == nil && p.ErrorHandles == "" && len(p.HilosRaros) == 0 && len(p.PEPrivados) == 0
		for _, d := range p.Desvios {
			limpio = limpio && d.Firmado != nil && *d.Firmado
		}
		if limpio {
			s.add("ok", "PID %d: revision de hilos, regiones y funciones completada", pid)
		}
		s.add("", "PID %d · abierto %s · %d DLL · %d MB leidos en %d ms · %d textos unicos (%.1f MB)",
			pid, hora(p.Inicio), len(p.Modulos), p.BytesLeidos>>20, p.LecturaMs, len(p.Textos), float64(p.TextosBytes)/1e6)
		for _, j := range p.JarsAusentes {
			nivel := "MEDIA"
			if j.Origen != "memoria" || strings.Contains(strings.ToLower(j.Ruta), `\mods\`) {
				nivel = "ALTA"
			}
			s.alerta(nivel, time.Time{}, []string{j.Ruta}, "%s figura en %s de Minecraft (PID %d) · archivo ausente en esa ruta", filepath.Base(j.Ruta), j.Origen, pid)
		}
		var sinFirma []string
		for _, m := range p.Modulos {
			if m.Firmado != nil && !*m.Firmado {
				sinFirma = append(sinFirma, filepath.Base(m.Ruta))
			}
		}
		if len(sinFirma) > 0 {
			s.add("", "DLL sin firma detectada fuera de Windows: %s", strings.Join(sinFirma, " "))
		}
		if len(p.DLLPrefetchNoCargada) > 0 {
			s.add("", "%d DLL en el Prefetch de javaw que ya no estan cargadas", len(p.DLLPrefetchNoCargada))
		}
		s.add("", "%d zonas ejecutables sin archivo (%d MB; el JIT de Java tambien las crea)", p.ZonasEjecutables, p.BytesEjecutables>>20)
		if p.TextosFiltrados {
			s.add("", "textos filtrados por forma: %.1f MB -> %.1f MB (%.1f MB comprimidos)",
				float64(p.TextosBytesAntes)/1e6, float64(p.TextosBytes)/1e6, float64(p.TextosGzip)/1e6)
		}
		if len(p.HilosRaros) > 0 {
			s.alerta("ALTA", time.Time{}, nil, "Minecraft (PID %d) · hilos que empiezan fuera de los módulos identificados: %d de %d", pid, len(p.HilosRaros), p.HilosTotal)
		}
		for _, x := range p.PEPrivados {
			s.alerta("ALTA", time.Time{}, nil, "Minecraft (PID %d) · posible ejecutable en memoria sin archivo asociado (%.1f MB)", pid, float64(x.Tam)/(1<<20))
		}
		for _, d := range p.Desvios {
			nivel := "MEDIA"
			if d.Firmado != nil && *d.Firmado {
				nivel = ""
			}
			s.alerta(nivel, time.Time{}, nil, "Minecraft (PID %d) · %s redirigida a %s", pid, d.Funcion, d.Destino)
		}
		for _, a := range p.AvisosDesvios {
			s.add("", "%s", a)
		}
		for _, x := range p.HandlesEscritura {
			nivel := ""
			if !x.Padre && x.Ruta != "" && !strings.HasPrefix(strings.ToLower(x.Ruta), windir) {
				nivel = "MEDIA"
			}
			quien := fmt.Sprintf("%s (PID %d)", x.Proceso, x.PID)
			if x.Firmante != "" {
				quien = fmt.Sprintf("%s (PID %d, certificado a nombre de %s)", x.Proceso, x.PID, x.Firmante)
			}
			var rutas []string
			if x.Ruta != "" {
				rutas = []string{x.Ruta}
			}
			s.alerta(nivel, time.Time{}, rutas, "%s %s (acceso %s)%s",
				quien, informe.PermisoJava(x.Acceso), x.Acceso, map[bool]string{true: " · es su proceso padre"}[x.Padre])
		}
		if p.ErrorHandles != "" {
			s.add("NC", "permisos de acceso a Minecraft PID %d: %s", pid, p.ErrorHandles)
		}
	}
	s.Datos = lista
	return nil
}

func mismaCuenta(h windows.Handle) bool {
	var token windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	titular, err := token.GetTokenUser()
	if err != nil {
		return false
	}
	actual, err := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && actual.User.Sid.Equals(titular.User.Sid)
}

type procesoJavaSistema struct {
	PID         uint32
	Padre       uint32
	PadreNombre string
	Nombre      string
}

type procesoJavaDetectado struct {
	PID           uint32
	Ruta          string
	Inicio        time.Time
	LineaComandos string
	Secretos      []string
}

func procesosJavaInfo() ([]procesoJavaSistema, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	type procesoSnap struct {
		pid, padre uint32
		nombre     string
	}
	var todos []procesoSnap
	nombres := map[uint32]string{}
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		n := strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
		todos = append(todos, procesoSnap{pe.ProcessID, pe.ParentProcessID, n})
		nombres[pe.ProcessID] = n
	}
	if err != nil && !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	var lista []procesoJavaSistema
	for _, p := range todos {
		if p.nombre == "javaw.exe" || p.nombre == "java.exe" {
			lista = append(lista, procesoJavaSistema{PID: p.pid, Padre: p.padre, PadreNombre: nombres[p.padre], Nombre: p.nombre})
		}
	}
	return lista, nil
}

func lineaComandosConError(h windows.Handle) (string, error) {
	var n uint32
	windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, nil, 0, &n)
	if n == 0 {
		return "", errors.New("linea de comandos no disponible")
	}
	buf := make([]uint64, (n+7)/8) // alineado a 8 para el UNICODE_STRING
	if err := windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), n, &n); err != nil {
		return "", err
	}
	return (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0])).String(), nil
}

func rutaProceso(h windows.Handle) string {
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func inicioProcesoHandle(h windows.Handle) (time.Time, bool) {
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &u) != nil {
		return time.Time{}, false
	}
	return time.Unix(0, c.Nanoseconds()), true
}

func modulos(pid uint32, windir string) ([]Modulo, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPMODULE|windows.TH32CS_SNAPMODULE32, pid)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var me windows.ModuleEntry32
	me.Size = uint32(unsafe.Sizeof(me))
	var lista []Modulo
	for err = windows.Module32First(snap, &me); err == nil; err = windows.Module32Next(snap, &me) {
		m := Modulo{Ruta: windows.UTF16ToString(me.ExePath[:]), Base: uint64(me.ModBaseAddr), Tam: me.ModBaseSize}
		m.Sistema = strings.HasPrefix(strings.ToLower(m.Ruta), windir)
		if !m.Sistema {
			f, comprobada := firmaComprobada(m.Ruta)
			if comprobada {
				m.Firmado = &f
			}
		}
		lista = append(lista, m)
	}
	if err != nil && !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return lista, err
	}
	return lista, nil
}

// firmantes: quien firma cada exe ya leido.
var firmantes = map[string]string{}

// firmanteDe: nombre de quien firmo el exe ("" sin firma o si no se pudo leer).
func firmanteDe(ruta string) string {
	k := strings.ToLower(ruta)
	if f, ok := firmantes[k]; ok {
		return f
	}
	f, _ := firmante.De(ruta)
	firmantes[k] = f
	return f
}

func firmaValida(ruta string) bool {
	f, _ := firmaComprobada(ruta)
	return f
}

func firmaComprobada(ruta string) (bool, bool) {
	info := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: windows.StringToUTF16Ptr(ruta)}
	d := windows.WinTrustData{Size: uint32(unsafe.Sizeof(windows.WinTrustData{})), UIChoice: windows.WTD_UI_NONE,
		RevocationChecks: windows.WTD_REVOKE_NONE, UnionChoice: windows.WTD_CHOICE_FILE,
		StateAction: windows.WTD_STATEACTION_VERIFY, FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&info)}
	err := windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &d)
	d.StateAction = windows.WTD_STATEACTION_CLOSE
	windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &d)
	if err == nil {
		return true, true
	}
	if errors.Is(err, windows.Errno(windows.TRUST_E_NOSIGNATURE)) {
		return false, true
	}
	return false, false
}

// dllEnPrefetchJavaw: DLL que javaw cargo al arrancar segun su Prefetch (nombres en mayusculas).
func dllEnPrefetchJavaw() []string {
	pfs, _ := filepath.Glob(`C:\Windows\Prefetch\JAVAW.EXE-*.pf`)
	visto := map[string]bool{}
	var r []string
	for _, f := range pfs {
		p, err := leerPF(f)
		if err != nil {
			continue
		}
		for _, c := range p.Cargados {
			b := strings.ToUpper(filepath.Base(c))
			if strings.HasSuffix(b, ".DLL") && !visto[b] {
				visto[b] = true
				r = append(r, b)
			}
		}
	}
	sort.Strings(r)
	return r
}

var (
	reSecreto = regexp.MustCompile(`(?i)(\S*(?:token|session|password|secret)\S*?)([ =:])("[^"]*"|\S+)`)
	reJWT     = regexp.MustCompile(`(?:^|[^A-Za-z0-9])eyJ[A-Za-z0-9_-]{16,}`)
)

func ocultarSecretos(cl string) (string, []string) {
	var secretos []string
	for _, m := range reSecreto.FindAllStringSubmatch(cl, -1) {
		if len(m[3]) >= 8 {
			secretos = append(secretos, strings.Trim(m[3], `"`))
		}
	}
	return reSecreto.ReplaceAllString(cl, "$1$2<oculto>"), secretos
}

// guardable filtra JWT y secretos detectados al iniciar Java.
func guardable(t string, secretos []string) bool {
	if reJWT.MatchString(t) {
		return false
	}
	for _, s := range secretos {
		if strings.Contains(t, s) || (len(t) >= 16 && strings.Contains(s, t)) {
			return false
		}
	}
	return true
}

// leerMemoria extrae textos ASCII y UTF-16 sin duplicados.
func leerMemoria(h windows.Handle, p *ProcesoJava, secretos []string) (incompletos int, interrumpida bool) {
	t := time.Now()
	unicos := map[string]struct{}{}
	buf := make([]byte, bloque)
	var mbi windows.MemoryBasicInformation
recorrido:
	for dir := uintptr(0); ; {
		if err := windows.VirtualQueryEx(h, dir, &mbi, unsafe.Sizeof(mbi)); err != nil {
			interrumpida = !errors.Is(err, windows.ERROR_INVALID_PARAMETER)
			break
		}
		if mbi.State == windows.MEM_COMMIT && (mbi.Type == memPrivada || mbi.Type == memMapeada) && mbi.Protect&(windows.PAGE_NOACCESS|windows.PAGE_GUARD) == 0 {
			if mbi.Type == memPrivada && mbi.Protect&paginasEjecutables != 0 {
				p.ZonasEjecutables++
				p.BytesEjecutables += uint64(mbi.RegionSize)
			}
			pe := mbi.Type == memPrivada && mbi.BaseAddress == mbi.AllocationBase
			for o := uintptr(0); o < mbi.RegionSize; o += bloque {
				if p.BytesLeidos >= 8<<30 || len(unicos) >= 3_000_000 || time.Since(t) > 45*time.Second {
					p.LecturaLimitada = true
					break recorrido
				}
				tam := min(bloque, mbi.RegionSize-o)
				var leidos uintptr
				err := windows.ReadProcessMemory(h, mbi.BaseAddress+o, &buf[0], tam, &leidos)
				if err != nil || leidos < tam {
					incompletos++
				}
				if leidos == 0 {
					continue
				}
				p.BytesLeidos += uint64(leidos)
				if pe && o == 0 && esPE(buf[:min(leidos, 4096)]) {
					p.PEPrivados = append(p.PEPrivados, RegionPE{uint64(mbi.BaseAddress), uint64(mbi.RegionSize), mbi.Protect})
				}
				extraerTextos(buf[:leidos], unicos)
			}
		}
		sig := mbi.BaseAddress + mbi.RegionSize
		if sig <= dir {
			interrumpida = true
			break
		}
		dir = sig
	}
	p.Textos = make([]string, 0, len(unicos))
	for k := range unicos {
		if !guardable(k, secretos) {
			continue
		}
		p.Textos = append(p.Textos, k)
		p.TextosBytes += len(k)
	}
	sort.Strings(p.Textos)
	p.TextosBytesAntes = p.TextosBytes
	if p.TextosBytes > maxTextosBytes {
		p.Textos = filtrarPorForma(p.Textos)
		p.TextosFiltrados = true
		p.TextosBytes = 0
		for _, k := range p.Textos {
			p.TextosBytes += len(k)
		}
	}
	p.TextosGzip = tamGzip(p.Textos)
	p.LecturaMs = time.Since(t).Milliseconds()
	return incompletos, interrumpida
}

func imprimible(c byte) bool { return c >= 0x20 && c < 0x7F }

func extraerTextos(b []byte, unicos map[string]struct{}) {
	guardar := func(s []byte) {
		if len(s) > maxTexto {
			s = s[:maxTexto]
		}
		if _, ok := unicos[string(s)]; !ok {
			unicos[string(s)] = struct{}{}
		}
	}
	// ASCII
	ini := -1
	for i := 0; i <= len(b); i++ {
		if i < len(b) && imprimible(b[i]) {
			if ini < 0 {
				ini = i
			}
			continue
		}
		if ini >= 0 && i-ini >= minTexto {
			guardar(b[ini:i])
		}
		ini = -1
	}
	// UTF-16LE
	for par := 0; par < 2; par++ {
		var t []byte
		for i := par; i+1 < len(b); i += 2 {
			if imprimible(b[i]) && b[i+1] == 0 {
				t = append(t, b[i])
				continue
			}
			if len(t) >= minTexto {
				guardar(t)
			}
			t = t[:0]
		}
		if len(t) >= minTexto {
			guardar(t)
		}
	}
}
