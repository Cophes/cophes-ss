//go:build windows

package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Comprobaciones de javaw desde fuera del proceso.

type HiloRaro struct {
	TID    uint32 `json:"tid"`
	Inicio uint64 `json:"inicio"`
	Region string `json:"region"`
}

type RegionPE struct {
	Base    uint64 `json:"base"`
	Tam     uint64 `json:"tam"`
	Protect uint32 `json:"protect"`
}

type Desvio struct {
	Funcion string `json:"funcion"`
	Memoria string `json:"memoria"`
	Disco   string `json:"disco"`
	Destino string `json:"destino"`
	Firmado *bool  `json:"destino_firmado,omitempty"`
}

type HandleEscritura struct {
	PID      uint32 `json:"pid"`
	Proceso  string `json:"proceso"`
	Ruta     string `json:"ruta,omitempty"`
	Acceso   string `json:"acceso"`
	Padre    bool   `json:"padre"`
	Firmado  *bool  `json:"firmado,omitempty"`
	Firmante string `json:"firmante,omitempty"`
}

var pNtQueryInformationThread = ntdll.NewProc("NtQueryInformationThread")

const (
	threadQuerySetWin32StartAddress = 9
	maxTextosBytes                  = 30 << 20
)

// hilosRaros: hilos cuyo punto de inicio no esta en ningun modulo cargado (codigo inyectado a mano).
func hilosRaros(pid uint32, h windows.Handle, mods []Modulo) ([]HiloRaro, int, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return nil, 0, err
	}
	defer windows.CloseHandle(snap)
	var te windows.ThreadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	var raros []HiloRaro
	total := 0
	for err = windows.Thread32First(snap, &te); err == nil; err = windows.Thread32Next(snap, &te) {
		if te.OwnerProcessID != pid {
			continue
		}
		total++
		th, err := windows.OpenThread(windows.THREAD_QUERY_INFORMATION, false, te.ThreadID)
		if err != nil {
			continue
		}
		var ini uintptr
		r, _, _ := pNtQueryInformationThread.Call(uintptr(th), threadQuerySetWin32StartAddress, uintptr(unsafe.Pointer(&ini)), unsafe.Sizeof(ini), 0)
		windows.CloseHandle(th)
		if r != 0 || ini == 0 || moduloDe(uint64(ini), mods) != "" {
			continue
		}
		raros = append(raros, HiloRaro{TID: te.ThreadID, Inicio: uint64(ini), Region: describirRegion(h, ini)})
	}
	return raros, total, nil
}

func moduloDe(dir uint64, mods []Modulo) string {
	for _, m := range mods {
		if dir >= m.Base && dir < m.Base+uint64(m.Tam) {
			return filepath.Base(m.Ruta)
		}
	}
	return ""
}

func describirRegion(h windows.Handle, dir uintptr) string {
	var mbi windows.MemoryBasicInformation
	if windows.VirtualQueryEx(h, dir, &mbi, unsafe.Sizeof(mbi)) != nil {
		return "desconocida"
	}
	tipo := map[uint32]string{memPrivada: "privada", memMapeada: "mapeada", 0x1000000: "imagen"}[mbi.Type]
	return fmt.Sprintf("%s protect=0x%X base=0x%X", tipo, mbi.Protect, mbi.AllocationBase)
}

// esPE: la region empieza con cabecera MZ y firma PE valida (un DLL o EXE cargado a mano).
func esPE(b []byte) bool {
	if len(b) < 0x40 || b[0] != 'M' || b[1] != 'Z' {
		return false
	}
	off := binary.LittleEndian.Uint32(b[0x3C:])
	return off >= 0x40 && uint64(off)+4 <= uint64(len(b)) && string(b[off:off+4]) == "PE\x00\x00"
}

var funcionesVigiladas = []struct{ dll, fn string }{
	{"opengl32.dll", "wglSwapBuffers"}, {"gdi32.dll", "SwapBuffers"}, {"user32.dll", "GetAsyncKeyState"},
	{"ws2_32.dll", "send"}, {"ws2_32.dll", "recv"},
}

// desvios compara los primeros 16 bytes de funciones que suelen desviarse con los de la misma DLL cargada aqui.
func desvios(h windows.Handle, mods []Modulo) ([]Desvio, []string) {
	var lista []Desvio
	var avisos []string
	for _, f := range funcionesVigiladas {
		var m *Modulo
		for i := range mods {
			if strings.EqualFold(filepath.Base(mods[i].Ruta), f.dll) {
				m = &mods[i]
				break
			}
		}
		if m == nil {
			continue
		}
		if !m.Sistema {
			avisos = append(avisos, fmt.Sprintf("%s cargada desde fuera de Windows: %s", f.dll, m.Ruta))
			continue
		}
		propia, err := windows.LoadLibraryEx(m.Ruta, 0, 0)
		if err != nil {
			avisos = append(avisos, fmt.Sprintf("%s: no se pudo cargar para comparar: %v", f.dll, err))
			continue
		}
		dir, err := windows.GetProcAddress(propia, f.fn)
		if err != nil {
			continue
		}
		rva := uint64(dir) - uint64(propia)
		disco, mem := make([]byte, 16), make([]byte, 16)
		var n uintptr
		if windows.ReadProcessMemory(windows.CurrentProcess(), dir, &disco[0], 16, &n) != nil {
			continue
		}
		objetivo := m.Base + rva
		if windows.ReadProcessMemory(h, uintptr(objetivo), &mem[0], 16, &n) != nil || n != 16 {
			avisos = append(avisos, f.fn+": no se pudo leer")
			continue
		}
		if bytes.Equal(mem, disco) {
			continue
		}
		d := Desvio{Funcion: f.dll + "!" + f.fn, Memoria: hex.EncodeToString(mem), Disco: hex.EncodeToString(disco)}
		if uint64(propia) != m.Base {
			d.Destino = "base distinta en este proceso; comparacion aproximada"
		}
		if dest, ok := destinoSalto(h, objetivo, mem); ok {
			if mod := moduloDe(dest, mods); mod != "" {
				d.Destino = mod
				for _, x := range mods {
					if filepath.Base(x.Ruta) == mod && x.Firmado != nil {
						d.Firmado = x.Firmado
					}
				}
			} else {
				d.Destino = fmt.Sprintf("código sin archivo en disco (0x%X)", dest)
			}
		}
		lista = append(lista, d)
	}
	return lista, avisos
}

// destinoSalto interpreta los saltos tipicos de un desvio al inicio de una funcion.
func destinoSalto(h windows.Handle, dir uint64, b []byte) (uint64, bool) {
	le := binary.LittleEndian
	switch {
	case b[0] == 0xE9: // jmp rel32
		return uint64(int64(dir) + 5 + int64(int32(le.Uint32(b[1:])))), true
	case b[0] == 0xEB: // jmp rel8
		return uint64(int64(dir) + 2 + int64(int8(b[1]))), true
	case b[0] == 0xFF && b[1] == 0x25: // jmp [rip+rel32]
		ptr := uint64(int64(dir) + 6 + int64(int32(le.Uint32(b[2:]))))
		var dest uint64
		var n uintptr
		if windows.ReadProcessMemory(h, uintptr(ptr), (*byte)(unsafe.Pointer(&dest)), 8, &n) == nil && n == 8 {
			return dest, true
		}
	case b[0] == 0x48 && b[1] == 0xB8 && b[10] == 0xFF && b[11] == 0xE0: // mov rax, imm64 ; jmp rax
		return le.Uint64(b[2:]), true
	case b[0] == 0x68 && b[5] == 0xC3: // push imm32 ; ret
		return uint64(le.Uint32(b[1:])), true
	}
	return 0, false
}

const accesoEscritura = windows.PROCESS_VM_WRITE | windows.PROCESS_CREATE_THREAD

// Procesos del sistema que se nombran pero no se abren.
var procesosSistema = map[string]bool{"csrss.exe": true, "system": true, "lsass.exe": true, "wininit.exe": true,
	"services.exe": true, "smss.exe": true, "registry": true, "memory compression": true, "secure system": true}

// handlesConEscritura: procesos con un handle a javaw que permite escribir su memoria o crearle hilos.
func handlesConEscritura(pidJava uint32) ([]HandleEscritura, error) {
	propio, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pidJava)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(propio)
	tabla, err := tablaHandles()
	if err != nil {
		return nil, err
	}
	yo := uint64(windows.GetCurrentProcessId())
	var objeto uint64
	for _, e := range tabla {
		if e.pid == yo && e.valor == uint64(propio) {
			objeto = e.objeto
			break
		}
	}
	if objeto == 0 {
		if err := activarDepuracion(); err != nil {
			return nil, fmt.Errorf("direcciones del kernel ocultas y SeDebugPrivilege no disponible: %w", err)
		}
		if tabla, err = tablaHandles(); err != nil {
			return nil, err
		}
		for _, e := range tabla {
			if e.pid == yo && e.valor == uint64(propio) {
				objeto = e.objeto
				break
			}
		}
		if objeto == 0 {
			return nil, errors.New("Windows oculta las direcciones de los objetos")
		}
	}
	nombres, padres := nombresProcesos()
	var lista []HandleEscritura
	visto := map[uint32]bool{}
	for _, e := range tabla {
		pid := uint32(e.pid)
		if e.objeto != objeto || e.acceso&accesoEscritura == 0 || pid == pidJava || uint64(pid) == yo || visto[pid] {
			continue
		}
		visto[pid] = true
		x := HandleEscritura{PID: pid, Proceso: nombres[pid], Acceso: fmt.Sprintf("0x%X", e.acceso), Padre: padres[pidJava] == pid}
		if pid > 4 && !procesosSistema[strings.ToLower(x.Proceso)] {
			if hp, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); err == nil {
				buf := make([]uint16, windows.MAX_LONG_PATH)
				n := uint32(len(buf))
				if windows.QueryFullProcessImageName(hp, 0, &buf[0], &n) == nil {
					x.Ruta = windows.UTF16ToString(buf[:n])
					f, comprobada := firmaComprobada(x.Ruta)
					if comprobada {
						x.Firmado = &f
					}
					x.Firmante = firmanteDe(x.Ruta)
				}
				windows.CloseHandle(hp)
			}
		}
		lista = append(lista, x)
	}
	return lista, nil
}

type entradaHandle struct {
	objeto, pid, valor uint64
	acceso             uint32
}

// tablaHandles: SystemExtendedHandleInformation (clase 64), entradas de 40 bytes en x64.
func tablaHandles() ([]entradaHandle, error) {
	tam := uint32(8 << 20)
	for intento := 0; intento < 6; intento++ {
		buf := make([]byte, tam)
		var ret uint32
		err := windows.NtQuerySystemInformation(windows.SystemExtendedHandleInformation, unsafe.Pointer(&buf[0]), tam, &ret)
		if errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) {
			tam = max(tam*2, ret+1<<20)
			continue
		}
		if err != nil {
			return nil, err
		}
		le := binary.LittleEndian
		n := le.Uint64(buf)
		const ini, paso = 16, 40
		if ini+n*paso > uint64(len(buf)) {
			return nil, errors.New("tabla de handles truncada")
		}
		t := make([]entradaHandle, n)
		for i := range t {
			b := buf[ini+uint64(i)*paso:]
			t[i] = entradaHandle{objeto: le.Uint64(b), pid: le.Uint64(b[8:]), valor: le.Uint64(b[16:]), acceso: le.Uint32(b[24:])}
		}
		return t, nil
	}
	return nil, errors.New("tabla de handles demasiado grande")
}

func activarDepuracion() error {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
		return err
	}
	defer tok.Close()
	var luid windows.LUID
	if err := windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr("SeDebugPrivilege"), &luid); err != nil {
		return err
	}
	tp := windows.Tokenprivileges{PrivilegeCount: 1}
	tp.Privileges[0] = windows.LUIDAndAttributes{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}
	if err := windows.AdjustTokenPrivileges(tok, false, &tp, 0, nil, nil); err != nil {
		return err
	}
	if errors.Is(windows.GetLastError(), windows.ERROR_NOT_ALL_ASSIGNED) {
		return windows.ERROR_NOT_ALL_ASSIGNED
	}
	return nil
}

func nombresProcesos() (map[uint32]string, map[uint32]uint32) {
	nombres, padres := map[uint32]string{}, map[uint32]uint32{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nombres, padres
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		nombres[pe.ProcessID] = windows.UTF16ToString(pe.ExeFile[:])
		padres[pe.ProcessID] = pe.ParentProcessID
	}
	return nombres, padres
}

// Filtro por forma de los textos de memoria: rutas de clase Java, rutas de Windows, URLs, dominios,
// nombres de archivo e identificadores CamelCase.
var reForma = regexp.MustCompile(`[A-Za-z_$][\w$]*(?:/[\w$]+){2,}|[a-z_][\w$]*(?:\.[\w$]+){2,}|[A-Za-z]:\\|(?i:https?://|wss?://)|(?i:[a-z0-9-]{2,}\.(?:com|net|org|gg|io|xyz|dev|me|cc|ru|cn|club|pro|app|co|to|lol|wtf|vip|cloud|site|online|store|shop)\b)|(?i:\.(?:jar|dll|exe|class|sys)\b)`)
var reCamel = regexp.MustCompile(`[A-Za-z]*[a-z][A-Z][A-Za-z0-9]*`)

func filtrarPorForma(textos []string) []string {
	var r []string
	for _, t := range textos {
		if reForma.MatchString(t) || len(reCamel.FindString(t)) >= 6 {
			r = append(r, t)
		}
	}
	return r
}

// tamGzip mide cuanto ocupan los textos comprimidos (lo que pesaria enviarlos).
func tamGzip(textos []string) int {
	var b bytes.Buffer
	w, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	for _, t := range textos {
		w.Write([]byte(t))
		w.Write([]byte{'\n'})
	}
	w.Close()
	return b.Len()
}

// Lo que JAVAW deja a otras secciones.
var (
	inicioJava     time.Time // inicio del proceso Java abierto mas antiguo
	jarsDeProcesos []string  // jars de -jar / -javaagent que siguen en disco
)

// JarAusente: jar que el proceso Java usa o tiene en memoria y ya no esta en el disco.
type JarAusente struct {
	Ruta   string `json:"ruta"`
	Origen string `json:"origen"` // linea de comandos o memoria
}

var (
	// ruta absoluta de un jar como texto completo: C:\x.jar, C:/x.jar, /C:/x.jar, file:/C:/x.jar, ...x.jar!/
	reJarMemoria = regexp.MustCompile(`(?i)^(?:file:/{1,3}|/)?([a-z]:[\\/][^<>:"|?*;]+?\.jar)(?:!.*)?$`)
	reJarComando = regexp.MustCompile(`(?i)(?:-javaagent:|-jar\s+)("[^"]+?\.jar|[^\s"=]+?\.jar|[a-z]:\\[^"=]+?\.jar)`)
)

// jarsComando: rutas absolutas de -jar y -javaagent.
func jarsComando(linea string) []string {
	var res []string
	for _, m := range reJarComando.FindAllStringSubmatch(linea, -1) {
		if r := strings.Trim(m[1], `"`); filepath.IsAbs(r) {
			res = append(res, r)
		}
	}
	return res
}

// jarsAusentes: jars de la linea de comandos y de la memoria que ya no existen (borrados con el juego abierto).
func jarsAusentes(p *ProcesoJava) []JarAusente {
	vistos := map[string]bool{}
	dentro := map[string]map[string]bool{}
	var res []JarAusente
	probar := func(r, origen string) {
		r = strings.ReplaceAll(r, "/", `\`)
		if k := strings.ToLower(r); !vistos[k] {
			vistos[k] = true
			_, err := os.Stat(r)
			if errors.Is(err, fs.ErrNotExist) && !anidados(filepath.Dir(r), dentro)[strings.ToLower(filepath.Base(r))] {
				res = append(res, JarAusente{r, origen})
			}
		}
	}
	for _, r := range jarsComando(p.LineaComandos) {
		probar(r, "linea de comandos")
	}
	for _, t := range p.Textos {
		if len(t) > 6 && strings.EqualFold(t[len(t)-4:], ".jar") || strings.Contains(t, ".jar!") || strings.Contains(t, ".JAR!") {
			if m := reJarMemoria.FindStringSubmatch(t); m != nil {
				r := m[1]
				if u, err := url.PathUnescape(r); err == nil {
					r = u
				}
				probar(r, "memoria")
			}
		}
	}
	return res
}

// anidados: jars que los jars de una carpeta llevan dentro o citan en el Class-Path de su manifiesto.
func anidados(dir string, cache map[string]map[string]bool) map[string]bool {
	if m, ok := cache[dir]; ok {
		return m
	}
	m := map[string]bool{}
	cache[dir] = m
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".jar") {
			continue
		}
		z, err := zip.OpenReader(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		for _, f := range z.File {
			if strings.EqualFold(path.Ext(f.Name), ".jar") {
				m[strings.ToLower(path.Base(f.Name))] = true
			}
			if strings.EqualFold(f.Name, "META-INF/MANIFEST.MF") && f.UncompressedSize64 < 1<<20 {
				for _, r := range classPath(f) {
					m[strings.ToLower(path.Base(r))] = true
				}
			}
		}
		z.Close()
	}
	return m
}

// classPath: entradas del Class-Path de un manifiesto (las lineas que empiezan con espacio continuan la anterior).
func classPath(f *zip.File) []string {
	r, err := f.Open()
	if err != nil {
		return nil
	}
	b, _ := io.ReadAll(r)
	r.Close()
	txt := strings.ReplaceAll(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n ", "")
	for _, l := range strings.Split(txt, "\n") {
		if v, ok := strings.CutPrefix(l, "Class-Path:"); ok {
			return strings.Fields(v)
		}
	}
	return nil
}
