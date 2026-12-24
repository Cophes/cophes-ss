// Package informe lee el JSON de una SS y arma el resumen, los hallazgos, la linea de tiempo y los datos.
package informe

import (
	"bufio"
	"compress/gzip"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"mcss/recolector/minecraftlogs"
)

// Hallazgo es una linea de la lista principal y su detalle. Nivel: "ALTA" o "MEDIA".
type Hallazgo struct {
	Tipo, Limite string
	Nivel        string
	Titulo       string
	Que          string
	Hora         time.Time
	Rutas        []string
	Prueba       []string
	Seccion      string
	Cliente      string
	jar          *jarDisco
	sha          string
}

// Evento es una fila de la linea de tiempo. Nivel: "ALTA", "MEDIA" o "" (contexto).
type Evento struct {
	Hora  time.Time
	Nivel string
	Texto string
}

// Bloque reune lo informativo de una seccion (vista de datos).
type Bloque struct {
	Seccion string
	Estado  string
	Ms      int64
	Lineas  []string
}

type Resultado struct {
	Version, Equipo, Sistema, Plataforma string
	Inicio, Arranque                     time.Time
	Juego                                string
	Veredicto                            string
	Cliente                              string
	memoriaCobertura, memoriaClientes    string
	Hallazgos                            []Hallazgo
	Linea                                []Evento
	Archivos                             []Archivo
	Revisado                             []string
	NoComprobado                         []string
	Datos                                []Bloque
}

// Archivo: la ruta principal de un hallazgo, si sigue ahi y donde mas aparece.
type Archivo struct {
	Tipo    string
	Motivo  string
	Ruta    string
	Nivel   string
	Cliente string
	Estado  string   // "sigue ahí", "ya no está", "borrado 17:20:03", "abierto ahora (PID 9)" o "" si no se sabe
	Otras   []string // copias, renombrados y movidos
}

// Cliente: indicadores de un cheat.
type Cliente struct {
	Nombre        string   `json:"nombre"`
	SHA256        []string `json:"sha256,omitempty"`
	MemoriaPrevia string   `json:"memoria_previa,omitempty"`
	Memoria       []string `json:"memoria"`   // textos en la memoria de javaw
	DNS           []string `json:"dns"`       // dominios (tambien subdominios)
	Mods          []string `json:"mods"`      // id del mod en los logs del juego
	Carpetas      []string `json:"carpetas"`  // carpetas propias, en la del juego o en AppData
	Paquetes      []string `json:"paquetes"`  // prefijos de paquetes de clases, con barras
	Firmantes     []string `json:"firmantes"` // quien firma su cargador
	Canales       []string `json:"canales"`   // inicio del nombre de sus named pipes
}

func (cl Cliente) coincideSHA256(sha string) bool {
	if len(sha) != 64 || len(cl.SHA256) == 0 {
		return false
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return false
	}
	return slices.ContainsFunc(cl.SHA256, func(h string) bool { return strings.EqualFold(h, sha) })
}

type Firmas struct {
	ejemplo  bool
	Clientes []Cliente `json:"clientes"`
}

func LeerFirmas(ruta string) (*Firmas, error) {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	f := &Firmas{}
	return f, json.Unmarshal(b, f)
}

const maxInforme = 128 << 20

// Abrir lee un SS-*.json o SS-*.json.gz.
func Abrir(ruta string) ([]byte, error) {
	if st, err := os.Stat(ruta); err != nil {
		return nil, err
	} else if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s no es un archivo", ruta)
	}
	f, err := os.Open(ruta)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := bufio.NewReader(f)
	var entrada io.Reader = h
	if cab, _ := h.Peek(2); len(cab) == 2 && cab[0] == 0x1f && cab[1] == 0x8b {
		z, err := gzip.NewReader(h)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		entrada = z
	}
	b, err := io.ReadAll(io.LimitReader(entrada, maxInforme+1))
	if len(b) > maxInforme {
		return nil, fmt.Errorf("el informe excede 128 MiB descomprimido")
	}
	return b, err
}

// Campos del JSON del recolector que usan las reglas.

type hallazgoCrudo struct {
	Nivel string    `json:"nivel"`
	Texto string    `json:"texto"`
	Hora  time.Time `json:"hora"`
	Rutas []string  `json:"rutas"`
	SHA   string    `json:"sha256"`
}

type seccionCruda struct {
	Nombre    string          `json:"nombre"`
	Estado    string          `json:"estado"`
	Error     string          `json:"error"`
	Ms        int64           `json:"ms"`
	Fin       time.Time       `json:"fin"`
	Hallazgos []hallazgoCrudo `json:"hallazgos"`
	Datos     json.RawMessage `json:"datos"`
}

type crudo struct {
	Version    string         `json:"version"`
	Inicio     time.Time      `json:"ss_iniciada"`
	Arranque   time.Time      `json:"arranque"`
	Equipo     string         `json:"equipo"`
	Windows    string         `json:"windows"`
	Sistema    string         `json:"sistema"`
	Plataforma string         `json:"plataforma"`
	Secciones  []seccionCruda `json:"secciones"`
}

type procesoJava struct {
	Minecraft *bool     `json:"minecraft"`
	PID       uint32    `json:"pid"`
	Ruta      string    `json:"ruta"`
	Inicio    time.Time `json:"inicio"`
	Perfil    *string   `json:"perfil"` // nil si el informe no lo registró
	Handles   []struct {
		procesoAbierto
		Acceso string `json:"acceso"`
	} `json:"handles_con_escritura"`
}

type archivoPF struct {
	Archivo     string      `json:"archivo"`
	Programa    string      `json:"programa"`
	Ejecuciones uint32      `json:"ejecuciones"`
	Ultimas     []time.Time `json:"ultimas"`
	Cargados    []string    `json:"cargados"`
	Ruta        string      `json:"ruta"`
	Existe      *bool       `json:"existe"`
	Firmante    string      `json:"firmante"`
}

type datosPrefetch struct {
	Archivos  []archivoPF       `json:"archivos"`
	Volumenes map[string]string `json:"volumenes"`
	JarsJava  []struct {
		Ruta   string `json:"ruta"`
		Existe *bool  `json:"existe"`
	} `json:"jars_java"`
}

type eventoUSN struct {
	Hora         time.Time `json:"hora"`
	Tipo         string    `json:"tipo"`
	Nombre       string    `json:"nombre"`
	NombreNuevo  string    `json:"nombre_nuevo"`
	Carpeta      string    `json:"carpeta"`
	CarpetaNueva string    `json:"carpeta_nueva"`
}

type entradaBAM struct {
	Ruta       string    `json:"ruta"`
	Ultima     time.Time `json:"ultima"`
	YaNoExiste bool      `json:"ya_no_existe"`
}

type procesoAbierto struct {
	Firmado  *bool     `json:"firmado"`
	PID      uint32    `json:"pid"`
	Ruta     string    `json:"ruta"`
	Inicio   time.Time `json:"inicio"`
	Firmante string    `json:"firmante"`
}

// datosUbicaciones: exe y jars sueltos y carpetas de programas.
type datosUbicaciones struct {
	Archivos []struct {
		Ruta       string    `json:"ruta"`
		Creado     time.Time `json:"creado"`
		Modificado time.Time `json:"modificado"`
		Firmante   string    `json:"firmante"`
	} `json:"archivos"`
	Carpetas []struct {
		Ruta       string    `json:"ruta"`
		Creada     time.Time `json:"creada"`
		Modificada time.Time `json:"modificada"`
	} `json:"carpetas"`
}

type clienteEnArranque struct {
	pid     uint32
	cliente string
}

type analisis struct {
	arranques map[clienteEnArranque]string
	c         crudo
	r         *Resultado
	juego     procesoJava // el javaw del juego; PID 0 si Minecraft no esta abierto
	extras    []Evento    // filas de la linea de tiempo que no son hallazgos

	pf        datosPrefetch
	vol       map[string]string
	usn       []eventoUSN
	bam       []entradaBAM
	procs     []procesoAbierto
	ubic      datosUbicaciones
	jars      map[string]jarDisco
	ordenJars []jarDisco
	juegos    map[uint32]bool
	sesiones  []procesoJava
	lectura   time.Time // cuándo terminó la lectura de los registros del juego
}

// Analizar arma el resultado. f puede ser nil.
func Analizar(datos []byte, f *Firmas) (*Resultado, error) {
	a := &analisis{}
	if err := json.Unmarshal(datos, &a.c); err != nil {
		return nil, fmt.Errorf("JSON de la SS ilegible: %w", err)
	}
	if a.c.Sistema == "" {
		a.c.Sistema = a.c.Windows
	}
	if a.c.Plataforma == "" {
		a.c.Plataforma = "windows"
	}
	if a.c.Plataforma != "windows" && a.c.Plataforma != "linux" {
		return nil, fmt.Errorf("plataforma de SS desconocida")
	}
	a.r = &Resultado{Version: a.c.Version, Equipo: a.c.Equipo, Sistema: a.c.Sistema, Plataforma: a.c.Plataforma, Inicio: a.c.Inicio, Arranque: a.c.Arranque}
	a.secciones()
	a.cobertura(f)
	a.cargar()
	a.inventario()
	a.minecraft()
	if f != nil && !f.ejemplo {
		a.firmas(f)
	}
	if a.c.Plataforma == "windows" {
		a.memoria(f)
		a.javaSuelto()
	} else {
		a.memoriaLinux()
	}
	a.enRaiz()
	a.cerrar()
	return a.r, nil
}

func (a *analisis) cargar() {
	a.datos("PREFETCH", &a.pf)
	a.vol = volumenes(a.pf)
	var usn struct {
		Eventos []eventoUSN `json:"eventos"`
	}
	a.datos("RASTROS BORRADOS", &usn)
	a.usn = usn.Eventos
	sort.SliceStable(a.usn, func(i, j int) bool { return a.usn[i].Hora.Before(a.usn[j].Hora) })
	a.datos("BAM", &a.bam)
	a.datos("PROCESOS", &a.procs)
	a.datos("UBICACIONES", &a.ubic)
	var jars []jarDisco
	a.datos("JARS", &jars)
	a.ordenJars = jars
	a.jars = make(map[string]jarDisco, len(jars))
	for _, j := range jars {
		if _, visto := a.jars[a.clave(j.Ruta)]; !visto || !j.Borrado {
			a.jars[a.clave(j.Ruta)] = j
		}
	}
}

// datos decodifica los datos de la seccion cuyo nombre empieza por prefijo.
func (a *analisis) datos(prefijo string, v any) bool {
	for _, s := range a.c.Secciones {
		if strings.HasPrefix(s.Nombre, prefijo) && len(s.Datos) > 0 && string(s.Datos) != "null" {
			if json.Unmarshal(s.Datos, v) != nil {
				for i, b := range a.r.Datos {
					if b.Seccion == s.Nombre && b.Estado == "ok" {
						a.r.Datos[i].Estado = "parcial"
					}
				}
				a.r.Revisado = slices.DeleteFunc(a.r.Revisado, func(nombre string) bool { return nombre == s.Nombre })
				a.aviso(s.Nombre + ": datos incompatibles")
				return false
			}
			return true
		}
	}
	return false
}

// noComprobado reconoce los avisos de informes anteriores.
func noComprobado(h hallazgoCrudo) bool {
	t := strings.ToLower(h.Texto)
	return h.Nivel == "NC" || strings.HasPrefix(t, "no comprobado") || strings.HasPrefix(t, "comprobado solo en parte") ||
		strings.Contains(t, "no se pudo leer") || strings.Contains(t, "no se puede abrir") || strings.Contains(t, "no comprobado")
}

func (a *analisis) secciones() {
	for _, s := range a.c.Secciones {
		b := Bloque{Seccion: s.Nombre, Estado: s.Estado, Ms: s.Ms}
		alerta, nc := false, false
		if (s.Nombre == "JARS" || s.Nombre == "JUEGO") && s.Estado == "ok" && (len(s.Datos) == 0 || string(s.Datos) == "null") {
			nc = true
			a.aviso(s.Nombre + ": sin datos de inventario")
		}
		for _, h := range s.Hallazgos {
			switch {
			case h.Nivel != "" && h.Nivel != "ok" && noComprobado(h):
				nc = true
				a.r.NoComprobado = append(a.r.NoComprobado, s.Nombre+": "+limpiarNC(h.Texto))
			case h.Nivel == "ALTA" || h.Nivel == "MEDIA":
				alerta = true
				a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{Nivel: h.Nivel, Titulo: h.Texto, Que: h.Texto, Hora: h.Hora,
					Rutas: h.Rutas, sha: h.SHA, Seccion: s.Nombre, Prueba: []string{"sección " + s.Nombre}})
			default:
				b.Lineas = append(b.Lineas, h.Texto)
			}
		}
		if s.Estado != "ok" && !nc {
			motivo := s.Estado
			if s.Error != "" {
				motivo = s.Error
			}
			a.r.NoComprobado = append(a.r.NoComprobado, s.Nombre+": "+motivo)
		}
		if nc && b.Estado == "ok" {
			b.Estado = "parcial"
		}
		if s.Estado == "ok" && !alerta && !nc {
			a.r.Revisado = append(a.r.Revisado, s.Nombre)
		}
		a.r.Datos = append(a.r.Datos, b)
	}
}

func limpiarNC(t string) string {
	for _, p := range []string{"NO COMPROBADO ", "NO COMPROBADO"} {
		t = strings.TrimPrefix(t, p)
	}
	return strings.TrimSpace(t)
}

var lanzadores = []struct{ marca, nombre string }{
	{`\.lunarclient\`, "Lunar"}, {`\lunar client\`, "Lunar"}, {`\.feather\`, "Feather"}, {`\badlion`, "Badlion"},
	{`\.badlion`, "Badlion"}, {`\prismlauncher\`, "Prism"}, {`\multimc\`, "MultiMC"}, {`\polymc\`, "PolyMC"},
	{`\curseforge\`, "CurseForge"}, {`\tlauncher\`, "TLauncher"}, {`\.tlauncher\`, "TLauncher"}, {`\atlauncher\`, "ATLauncher"},
	{`\modrinthapp\`, "Modrinth"}, {`\com.modrinth.theseus\`, "Modrinth"}, {`\gdlauncher`, "GDLauncher"},
	{`\.labymod`, "LabyMod"}, {`\labymodlauncher`, "LabyMod"}, {`\salwyrr`, "Salwyrr"}, {`\.technic\`, "Technic"},
	{`\.minecraft\`, "Minecraft"},
}

// lanzador: nombre del launcher dueno de la ruta, o "" si esta fuera de toda carpeta de juego.
func lanzador(ruta string) string {
	r := strings.ToLower(strings.ReplaceAll(ruta, "/", `\`))
	for _, l := range lanzadores {
		if strings.Contains(r, l.marca) {
			return l.nombre
		}
	}
	return ""
}

// minecraft: procesos Java del juego y su launcher.
func (a *analisis) minecraft() {
	var procs []procesoJava
	a.datos("JAVAW", &procs)
	a.juegos = map[uint32]bool{}
	var nombres []string
	for _, p := range procs {
		nombre := lanzador(p.Ruta)
		if p.PID == 0 || (p.Minecraft != nil && !*p.Minecraft) || (p.Minecraft == nil && nombre == "") {
			continue
		}
		if nombre == "" {
			nombre = "Minecraft"
		}
		if p.Minecraft == nil {
			nombre += " (según ruta)"
		}
		a.juegos[p.PID] = true
		a.juego = p
		a.sesiones = append(a.sesiones, p)
		nombres = append(nombres, fmt.Sprintf("%s abierto desde %s, PID %d", nombre, hora(p.Inicio), p.PID))
		if !p.Inicio.IsZero() {
			a.extras = append(a.extras, Evento{Hora: p.Inicio, Texto: fmt.Sprintf("Inicio de %s (PID %d)", nombre, p.PID)})
		}
	}
	switch len(nombres) {
	case 0:
		a.r.Juego = "sin instancia identificada"
		if !slices.ContainsFunc(a.r.NoComprobado, func(s string) bool { return strings.HasPrefix(s, "JAVAW: ") }) {
			a.aviso("JAVAW: no se pudo vincular una instancia activa con la partida")
		}
	case 1:
		if a.juego.Inicio.IsZero() || a.juego.Inicio.After(a.c.Inicio) {
			a.aviso("JAVAW: hora de inicio desconocida o posterior a la SS")
			a.juego = procesoJava{}
		}
	default:
		a.aviso("JAVAW: varias instancias abiertas. No se atribuyeron ejecuciones a una partida concreta")
		a.juego = procesoJava{}
	}
	if len(nombres) > 0 {
		a.r.Juego = strings.Join(nombres, " · ")
	}
}

var (
	reVolumen = regexp.MustCompile(`^\\VOLUME\{[0-9a-fA-F]+-([0-9a-fA-F]{8})\}`)
	// Instaladores y herramientas de modding que abren Java fuera del juego.
	reInstalador = regexp.MustCompile(`(?i)(fabric-installer|quilt-installer|forge-.*installer|neoforge-.*installer|optifine)`)
	// Librerias que sueltan su DLL en Temp y la borran al cerrar Java.
	reLibreria = regexp.MustCompile(`(?i)^(jna|sqlite|netty|lwjgl|jansi|conpty|zstd|jinput|libzstd)`)
)

// volumenes: numero de serie -> letra.
func volumenes(pf datosPrefetch) map[string]string {
	if pf.Volumenes != nil {
		return pf.Volumenes
	}
	m := map[string]string{}
	for _, j := range pf.JarsJava {
		if len(j.Ruta) < 3 || j.Ruta[1] != ':' {
			continue
		}
		for _, p := range pf.Archivos {
			for _, c := range p.Cargados {
				if x := reVolumen.FindStringSubmatchIndex(c); x != nil && strings.EqualFold(c[x[1]:], j.Ruta[2:]) {
					m[strings.ToUpper(c[x[2]:x[3]])] = strings.ToUpper(j.Ruta[:2])
				}
			}
		}
	}
	return m
}

func traducir(ruta string, vol map[string]string) string {
	x := reVolumen.FindStringSubmatchIndex(ruta)
	if x == nil {
		return ruta
	}
	if l, ok := vol[strings.ToUpper(ruta[x[2]:x[3]])]; ok {
		return l + ruta[x[1]:]
	}
	return ruta
}

func (a *analisis) clave(r string) string {
	if a.c.Plataforma == "linux" {
		return r
	}
	return strings.ToUpper(r)
}

func (a *analisis) unir(dir string, partes ...string) string {
	sep := `\`
	if a.c.Plataforma == "linux" {
		sep = "/"
	}
	return strings.TrimRight(dir, sep) + sep + strings.Join(partes, sep)
}

func base(r string) string { return r[strings.LastIndexAny(r, `\/`)+1:] }
func dir(r string) string {
	if i := strings.LastIndexAny(r, `\/`); i >= 0 {
		return r[:i]
	}
	return ""
}

func enTemp(r string) bool {
	u := strings.ToUpper(r)
	return strings.Contains(u, `\APPDATA\LOCAL\TEMP\`) || strings.Contains(u, `\WINDOWS\TEMP\`)
}

// jarDelJuego: jars de launchers, de la instalacion de Java y los que extrae el launcher en Temp.
func jarDelJuego(jar, exe string) bool {
	u := strings.ToUpper(jar)
	if lanzador(jar) != "" {
		return true
	}
	if exe != "" && strings.HasPrefix(u, strings.ToUpper(dir(dir(exe)))+`\`) {
		return true
	}
	n := base(u)
	return strings.Contains(u, `\LUNAR-FABRIC-SHIM-`) && (strings.HasPrefix(n, "ICHOR-") || strings.HasPrefix(n, "MIXINEXTRAS-"))
}

// javaSuelto: Java que abre un jar fuera de las carpetas del juego y la DLL de Temp que carga y se borra.
func (a *analisis) javaSuelto() {
	for _, p := range a.pf.Archivos {
		if (p.Programa != "JAVA.EXE" && p.Programa != "JAVAW.EXE") || len(p.Ultimas) == 0 {
			continue
		}
		exe := ""
		var jars, dlls []string
		for _, c := range p.Cargados {
			r := traducir(c, a.vol)
			switch u := strings.ToUpper(r); {
			case base(u) == p.Programa && exe == "":
				exe = r
			case strings.HasSuffix(u, ".JAR"):
				jars = append(jars, r)
			case strings.HasSuffix(u, ".DLL") && enTemp(u):
				dlls = append(dlls, r)
			}
		}
		ult := p.Ultimas[0]
		delJuego := exe != "" && a.juego.Ruta != "" && strings.EqualFold(exe, a.juego.Ruta)
		durante := a.horaEjecucion(p.Ultimas)
		sesion := !durante.IsZero()
		quien := "Otro proceso de Java"
		if !delJuego && exe != "" {
			quien = "Un Java distinto al de Minecraft (" + exe + ")"
		}
		prueba := []string{fmt.Sprintf("Prefetch %s: %s, la última a las %s", p.Archivo, veces(p.Ejecuciones), hora(ult))}
		for _, b := range a.bam {
			if exe != "" && strings.EqualFold(b.Ruta, exe) {
				prueba = append(prueba, fmt.Sprintf("BAM: %s usado por última vez a las %s", b.Ruta, hora(b.Ultima)))
			}
		}

		sueltos := 0
		for _, jar := range jars {
			if jarDelJuego(jar, exe) {
				continue
			}
			sueltos++
			h := Hallazgo{Seccion: "PREFETCH", Tipo: "Rastro de Java", Limite: "Prefetch asocia esta ruta con Java. No indica qué JAR se usó en cada arranque ni si modificó el juego.", Hora: ult, Rutas: []string{jar}, Prueba: prueba}
			if exe != "" {
				h.Rutas = append(h.Rutas, exe)
			}
			donde := "fuera de las carpetas de juego reconocidas"
			if len(dir(jar)) == 2 {
				donde = "en la raíz de la unidad " + dir(jar) + ", " + donde
			}
			switch {
			case sesion && !reInstalador.MatchString(base(jar)):
				h.Nivel = "MEDIA"
				h.Hora = durante
				h.Titulo = fmt.Sprintf("%s figura en Prefetch de Java · Java se ejecutó con el juego abierto (%s)", base(jar), AntesDe(durante, a.c.Inicio))
				h.Que = fmt.Sprintf("%s se ejecutó a las %s con el juego abierto. Su registro menciona un JAR %s.", quien, hora(durante), donde)
			case !ult.IsZero() && !ult.After(a.c.Inicio) && a.c.Inicio.Sub(ult) < 24*time.Hour:
				h.Nivel = "MEDIA"
				h.Titulo = fmt.Sprintf("%s figura en Prefetch de Java (%s)", base(jar), AntesDe(ult, a.c.Inicio))
				h.Que = fmt.Sprintf("%s tiene un JAR %s en su registro de arranque.", quien, donde)
			default:
				a.extras = append(a.extras, Evento{Hora: ult, Texto: fmt.Sprintf("Último inicio de Java · Prefetch menciona %s", jar)})
				continue
			}
			a.r.Hallazgos = append(a.r.Hallazgos, h)
		}
		if sueltos == 0 && sesion && !delJuego {
			a.extras = append(a.extras, Evento{Hora: durante, Texto: fmt.Sprintf("%s se ejecuta con Minecraft abierto, sin jar visible en su Prefetch", nombreExe(exe, p.Programa))})
		}

		for _, dll := range dlls {
			n := base(dll)
			for _, e := range a.usn {
				d := e.Hora.Sub(ult)
				if (e.Tipo != "borrado_directo" && e.Tipo != "eliminado") || !strings.EqualFold(e.Nombre, n) || !strings.EqualFold(dir(dll), strings.TrimRight(e.Carpeta, `\`)) || d < 0 || d > 10*time.Minute {
					continue
				}
				nivel := "ALTA"
				if reLibreria.MatchString(n) {
					nivel = "MEDIA"
				}
				rutas := []string{dll}
				if exe != "" {
					rutas = append(rutas, exe)
				}
				a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{Nivel: nivel, Seccion: "PREFETCH + USN", Tipo: "Borrado de DLL", Hora: e.Hora, Rutas: rutas,
					Titulo: fmt.Sprintf("%s figura en Prefetch de Java y se borró a los %s del arranque de Java", n, dur(d)),
					Que:    fmt.Sprintf("Prefetch menciona una biblioteca temporal. El diario de Windows registró el borrado en esa ruta a las %s.", hora(e.Hora)),
					Limite: "El registro no identifica quién la borró. También hay bibliotecas legítimas que se eliminan al cerrar.",
					Prueba: append(slices.Clone(prueba), fmt.Sprintf("USN · %s en %s", e.Nombre, e.Carpeta))})
				break
			}
		}
	}
}

func veces(n uint32) string {
	if n == 1 {
		return "1 ejecución"
	}
	return fmt.Sprintf("%d ejecuciones", n)
}

func nombreExe(exe, programa string) string {
	if exe == "" {
		return programa
	}
	return exe
}

// firmas: indicadores de cada cliente.
func (a *analisis) firmas(f *Firmas) {
	a.arranques = make(map[clienteEnArranque]string)
	var dns []struct {
		Nombre string `json:"nombre"`
	}
	a.datos("DNS", &dns)
	var juegos []struct {
		Ruta     string `json:"ruta"`
		Entradas []struct {
			Nombre  string `json:"nombre"`
			Carpeta bool   `json:"carpeta"`
		} `json:"entradas"`
		Logs []struct {
			Archivo    string    `json:"archivo"`
			HoraLista  string    `json:"hora_lista"`
			Estado     string    `json:"estado"`
			Modificado time.Time `json:"modificado"`
			Mods       []mod     `json:"mods"`
		} `json:"logs"`
	}
	a.datos("JUEGO", &juegos)
	a.lectura = a.c.Inicio
	for _, s := range a.c.Secciones {
		if s.Nombre == "JUEGO" && s.Fin.After(a.lectura) {
			a.lectura = s.Fin
		}
	}
	for _, cl := range f.Clientes {
		a.cargadores(cl)
	dominios:
		for _, d := range dns {
			for _, x := range cl.DNS {
				x = strings.ToLower(x)
				if n := strings.ToLower(d.Nombre); n == x || strings.HasSuffix(n, "."+x) {
					a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{Nivel: "MEDIA", Seccion: "DNS", Cliente: cl.Nombre,
						Titulo: fmt.Sprintf("Dominio asociado a %s en la caché DNS", cl.Nombre),
						Que:    fmt.Sprintf("La caché DNS contiene un dominio asociado a %s.", cl.Nombre),
						Prueba: []string{"caché DNS de Windows"}})
					break dominios
				}
			}
		}
		for _, id := range cl.Mods {
			// registros que mencionan el ID, por clase
			var grupos [4]grupoRegistros
			for _, j := range juegos {
				for _, l := range j.Logs {
					for _, m := range l.Mods {
						if id == "" || !strings.EqualFold(m.ID, id) {
							continue
						}
						ruta := l.Archivo
						if base(ruta) == ruta && j.Ruta != "" {
							ruta = a.unir(j.Ruta, "logs", ruta)
						}
						perfilValido := minecraftlogs.PerfilLog(j.Ruta, ruta, a.c.Plataforma) != ""
						clase, fecha, pid := a.claseRegistro(ruta, l.Modificado, l.HoraLista, l.Estado == "parcial" || !perfilValido)
						prueba := fmt.Sprintf("%s · %s %s · modificado %s", base(ruta), m.ID, m.Version, horaDia(l.Modificado, a.c.Inicio))
						if pid != 0 {
							a.arranques[clienteEnArranque{pid, cl.Nombre}] = fmt.Sprintf("El cliente también figura en la lista de arranque de las %s del PID %d.", l.HoraLista, pid)
							a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{
								Nivel: "ALTA", Seccion: "JUEGO", Tipo: "Registro del juego", Cliente: cl.Nombre, Hora: fecha,
								Titulo: fmt.Sprintf("%s %s · lista de arranque de Minecraft · PID %d · %s", cl.Nombre, m.Version, pid, l.HoraLista),
								Que:    fmt.Sprintf("El ID %s figura en latest.log. La carpeta y la hora coinciden con el arranque del PID %d.", id, pid),
								Limite: "La lista no confirma que el mod terminara de cargar ni que se usara en el servidor.",
								Rutas:  []string{ruta}, Prueba: []string{prueba},
							})
							break
						}
						g := &grupos[clase]
						g.rutas = append(g.rutas, ruta)
						g.pruebas = append(g.pruebas, prueba)
						if fecha.After(g.ultimo) {
							g.ultimo = fecha
						}
						break
					}
				}
			}
			for clase, g := range grupos {
				if len(g.rutas) > 0 {
					a.agregarRegistro(clase, g, id, cl.Nombre)
				}
			}
		}
		for _, j := range juegos {
			for _, e := range j.Entradas {
				for _, c := range cl.Carpetas {
					if e.Carpeta && c != "" && strings.EqualFold(e.Nombre, c) {
						a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{Nivel: "MEDIA", Seccion: "JUEGO", Cliente: cl.Nombre, Tipo: "Carpeta en disco", Limite: "El nombre de una carpeta no demuestra ejecución.", Rutas: []string{a.unir(j.Ruta, e.Nombre)},
							Titulo: fmt.Sprintf("%s · solo el nombre de la carpeta %s", cl.Nombre, e.Nombre),
							Que:    fmt.Sprintf("La carpeta del juego tiene una carpeta %s, cuyo nombre coincide con %s.", e.Nombre, cl.Nombre),
							Prueba: []string{"JUEGO: " + a.unir(j.Ruta, e.Nombre)}})
					}
				}
			}
		}
		for _, jar := range a.ordenJars {
			prueba, principal := cl.coincidencias(jar)
			if len(prueba) == 0 {
				continue
			}
			perfil := minecraftlogs.PerfilJar(jar.Ruta, a.c.Plataforma)
			for _, m := range jar.Mods {
				if perfil != "" && !jar.Borrado && m.ID != "" && slices.ContainsFunc(cl.Mods, func(id string) bool { return strings.EqualFold(id, m.ID) }) {
					for _, j := range juegos {
						for _, l := range j.Logs {
							if minecraftlogs.PerfilLog(j.Ruta, l.Archivo, a.c.Plataforma) != perfil {
								continue
							}
							if slices.ContainsFunc(l.Mods, func(otro mod) bool {
								return strings.EqualFold(m.ID, otro.ID) && m.Version != "" && m.Version == otro.Version
							}) {
								prueba = append(prueba, fmt.Sprintf("El mismo ID y versión figuran en %s (modificado %s). El registro no identifica el archivo exacto.", l.Archivo, horaDia(l.Modificado, a.c.Inicio)))
								break
							}
						}
					}
				}
			}
			tipo, limite := jar.uso()
			nivel := "MEDIA"
			if principal && (jar.Abierto || jar.Borrado) {
				nivel = "ALTA"
			}
			titulo := fmt.Sprintf("%s · %s · %s", cl.Nombre, tipo, base(jar.Ruta))
			que := fmt.Sprintf("El contenido de %s coincide con indicadores de %s.", base(jar.Ruta), cl.Nombre)
			if !principal {
				prueba = append(prueba, "Contenedor · "+tipo)
				tipo = "JAR interno"
				titulo = fmt.Sprintf("%s · JAR interno en %s · carga sin confirmar", cl.Nombre, base(jar.Ruta))
				que = fmt.Sprintf("La coincidencia con %s está en un JAR interno de %s.", cl.Nombre, base(jar.Ruta))
				limite = "Encontrar el componente dentro del archivo no demuestra que Minecraft lo cargara."
			} else if jar.deshabilitadoSoloEnDisco() {
				titulo = fmt.Sprintf("%s · deshabilitado por extensión, solo en disco · contenido asociado a %s", base(jar.Ruta), cl.Nombre)
				que = fmt.Sprintf("El archivo %s está deshabilitado por su extensión .jar.disabled y solo consta en disco. Su contenido coincide con indicadores de %s.", base(jar.Ruta), cl.Nombre)
			} else if jar.Origen == "perfil" && !jar.Abierto && !jar.Borrado {
				titulo = fmt.Sprintf("%s · solo en disco, revisión del perfil · %s", cl.Nombre, base(jar.Ruta))
				limite = "La revisión adicional del perfil encontró este archivo. No se comprobó que Minecraft lo abriera."
			}
			a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{Nivel: nivel, Seccion: "JARS", Tipo: tipo, Limite: limite, Cliente: cl.Nombre, Rutas: []string{jar.Ruta}, jar: &jar,
				Titulo: titulo,
				Que:    que,
				Prueba: prueba})
		}
	}
}

func (a *analisis) cerrar() {
	r := a.r
	// Horas en la zona del PC de la SS.
	loc := r.Inicio.Location()
	for i := range r.Hallazgos {
		h := &r.Hallazgos[i]
		a.contexto(h)
		h.Hora = h.Hora.In(loc)
	}
	a.cambios()
	for i := range a.extras {
		a.extras[i].Hora = a.extras[i].Hora.In(loc)
	}
	rango := map[string]int{"ALTA": 0, "MEDIA": 1}
	sort.SliceStable(r.Hallazgos, func(i, j int) bool {
		x, y := r.Hallazgos[i], r.Hallazgos[j]
		if rango[x.Nivel] != rango[y.Nivel] {
			return rango[x.Nivel] < rango[y.Nivel]
		}
		if x.Hora.IsZero() != y.Hora.IsZero() {
			return !x.Hora.IsZero()
		}
		return x.Hora.Before(y.Hora)
	})
	r.Veredicto = "SIN COINCIDENCIAS"
	if len(r.NoComprobado) > 0 {
		r.Veredicto = "ANÁLISIS INCOMPLETO"
	}
	if len(r.Hallazgos) > 0 {
		r.Veredicto = "HALLAZGOS"
	}
	var clientes []string
	for _, h := range r.Hallazgos {
		if h.Cliente != "" && !slices.Contains(clientes, h.Cliente) {
			clientes = append(clientes, h.Cliente)
		}
	}
	for i, nombre := range clientes {
		anterior, disco, soloRastros := true, true, true
		for _, h := range r.Hallazgos {
			if h.Cliente != nombre {
				continue
			}
			anterior = anterior && (h.Tipo == "Registro anterior al juego" || h.Tipo == "Ejecución anterior al juego")
			enDisco := h.Tipo == "En disco" || h.Tipo == "Carpeta en disco"
			disco = disco && enDisco
			soloRastros = soloRastros && (enDisco || h.Tipo == "JAR interno" || h.Tipo == "Caché DNS" || h.Tipo == "Ejecución anterior al juego" || (h.esRegistroJuego() && h.Tipo != "Registro del juego"))
		}
		switch {
		case anterior:
			clientes[i] += " (solo registros anteriores al juego)"
		case disco:
			clientes[i] += " (solo en disco)"
		case soloRastros:
			clientes[i] += " (sin evidencia de uso actual)"
		}
	}
	r.Cliente = strings.Join(clientes, ", ")
	a.archivos()

	if !r.Arranque.IsZero() {
		r.Linea = append(r.Linea, Evento{Hora: r.Arranque, Texto: "arranque del PC"})
	}
	r.Linea = append(r.Linea, a.extras...)
	for _, h := range r.Hallazgos {
		if !h.Hora.IsZero() {
			r.Linea = append(r.Linea, Evento{Hora: h.Hora, Nivel: h.Nivel, Texto: h.Titulo})
		}
	}
	r.Linea = append(r.Linea, Evento{Hora: r.Inicio, Texto: "SS iniciada"})
	sort.SliceStable(r.Linea, func(i, j int) bool { return r.Linea[i].Hora.Before(r.Linea[j].Hora) })
}

func hora(t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	return t.Format("15:04:05")
}

// horaDia: la hora, con el dia delante si no es el de la SS.
func horaDia(t, ss time.Time) string {
	if y, m, d := t.Date(); !t.IsZero() && (y != ss.Year() || m != ss.Month() || d != ss.Day()) {
		return t.Format("02/01 15:04:05")
	}
	return hora(t)
}

// AntesDe sitúa una hora respecto al inicio de la SS.
func AntesDe(t, ss time.Time) string {
	d := ss.Sub(t)
	switch {
	case t.IsZero():
		return "hora desconocida"
	case d < 0:
		return "después del inicio de la SS"
	case d < time.Second:
		return "al inicio de la SS"
	case d < time.Hour:
		return dur(d) + " antes de la SS"
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h %d min antes de la SS", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%d días antes de la SS", int(d.Hours()/24))
}

func dur(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d.Seconds()))
	}
	return fmt.Sprintf("%d min %d s", int(d.Minutes()), int(d.Seconds())%60)
}

// rutaExe: la ruta del exe de un Prefetch, con su letra de unidad si se conoce.
func (a *analisis) rutaExe(p archivoPF) string {
	if p.Ruta != "" {
		return p.Ruta
	}
	for _, c := range p.Cargados {
		if strings.EqualFold(base(c), p.Programa) {
			return traducir(c, a.vol)
		}
	}
	return ""
}

func vecesN(n uint32) string {
	if n == 1 {
		return "1 vez"
	}
	return fmt.Sprintf("%d veces", n)
}

func sigue(e *bool) string {
	switch {
	case e == nil:
		return ""
	case *e:
		return " Sigue en esa ruta."
	}
	return " Ya no está en esa ruta."
}

// cargadores: lo que deja fuera del juego un cliente que se inyecta con su propio programa.
func (a *analisis) cargadores(cl Cliente) {
	if len(cl.Firmantes)+len(cl.Carpetas)+len(cl.Canales) == 0 {
		return
	}
	firma := func(n string) bool {
		for _, x := range cl.Firmantes {
			if n != "" && strings.EqualFold(n, x) {
				return true
			}
		}
		return false
	}
	enCarpeta := func(ruta string) bool {
		u := strings.ToUpper(ruta) + `\`
		for _, c := range cl.Carpetas {
			if strings.Contains(u, `\`+strings.ToUpper(c)+`\`) {
				return true
			}
		}
		return false
	}
	vistos := map[string]bool{}
	nuevo := func(h Hallazgo) {
		h.Cliente = cl.Nombre
		if h.Nivel == "" {
			h.Nivel = "MEDIA"
		}
		a.r.Hallazgos = append(a.r.Hallazgos, h)
	}

	for _, p := range a.pf.Archivos {
		if strings.HasPrefix(p.Programa, "JAVA") || len(p.Ultimas) == 0 {
			continue
		}
		var prueba []string
		if firma(p.Firmante) {
			prueba = append(prueba, "Certificado del archivo actual a nombre de "+p.Firmante)
		}
		for _, c := range p.Cargados {
			if enCarpeta(c) {
				prueba = append(prueba, "Prefetch menciona "+traducir(c, a.vol))
				break
			}
		}
		if len(prueba) == 0 {
			continue
		}
		ruta := nombreExe(a.rutaExe(p), p.Programa)
		vistos[strings.ToUpper(ruta)] = true
		var horas []string
		for _, t := range p.Ultimas {
			horas = append(horas, horaDia(t, a.c.Inicio))
		}
		tipo := "Ejecución registrada"
		if !a.horaEjecucion(p.Ultimas).IsZero() {
			tipo = "Ejecución con el juego abierto"
		} else if !a.juego.Inicio.IsZero() && p.Ultimas[0].Before(a.juego.Inicio) {
			tipo = "Ejecución anterior al juego"
		}
		nuevo(Hallazgo{Seccion: "PREFETCH", Tipo: tipo, Limite: "La coincidencia se basa en la ruta o el certificado actual. No acredita que el programa modificara Minecraft.", Hora: p.Ultimas[0], Rutas: []string{ruta},
			Titulo: fmt.Sprintf("%s · posible cargador de %s · %s, última ejecución %s", base(ruta), cl.Nombre, vecesN(p.Ejecuciones), AntesDe(p.Ultimas[0], a.c.Inicio)),
			Que:    fmt.Sprintf("%s se ejecutó %s. Últimas veces: %s.%s", ruta, vecesN(p.Ejecuciones), strings.Join(horas, ", "), sigue(p.Existe)),
			Prueba: append([]string{"Prefetch " + p.Archivo}, prueba...)})
		for _, t := range p.Ultimas[1:] {
			a.extras = append(a.extras, Evento{Hora: t, Texto: fmt.Sprintf("Se ejecuta %s · posible relación con %s", ruta, cl.Nombre)})
		}
	}

	vinculados := map[uint32]string{}
	for _, j := range a.sesiones {
		if j.Minecraft == nil || !*j.Minecraft {
			continue
		}
		for _, h := range j.Handles {
			if h.PID == 0 || h.PID == j.PID || h.Ruta == "" || !firma(h.Firmante) {
				continue
			}
			nivel, estado := "MEDIA", "firma sin validar"
			if h.Firmado != nil && *h.Firmado {
				estado = "firma validada sin comprobar revocación"
				if mascara, err := strconv.ParseUint(h.Acceso, 0, 32); err == nil && mascara&0x22 != 0 {
					nivel = "ALTA"
				}
			}
			vinculados[h.PID] = a.clave(h.Ruta)
			nuevo(Hallazgo{Nivel: nivel, Seccion: "JAVAW", Tipo: "Acceso al juego", Rutas: []string{h.Ruta},
				Titulo: fmt.Sprintf("%s (PID %d) · posible cargador de %s con acceso a Minecraft (PID %d)", base(h.Ruta), h.PID, cl.Nombre, j.PID),
				Que:    fmt.Sprintf("El proceso %s (PID %d).", PermisoJava(h.Acceso), j.PID),
				Limite: "Se observó el permiso de acceso. No se comprobó que el programa lo usara.",
				Prueba: []string{"JAVAW · certificado a nombre de " + h.Firmante + " · " + estado}})
		}
	}
	for _, p := range a.procs {
		if !firma(p.Firmante) || (p.Ruta != "" && vinculados[p.PID] == a.clave(p.Ruta)) {
			continue
		}
		nuevo(Hallazgo{Seccion: "PROCESOS", Hora: p.Inicio, Rutas: []string{p.Ruta},
			Titulo: fmt.Sprintf("%s abierto (PID %d) · certificado asociado a %s", base(p.Ruta), p.PID, cl.Nombre),
			Que:    fmt.Sprintf("%s (PID %d) está abierto desde las %s.", p.Ruta, p.PID, hora(p.Inicio)),
			Prueba: []string{"Certificado a nombre de " + p.Firmante}})
	}

	for _, x := range a.ubic.Archivos {
		if !firma(x.Firmante) || vistos[strings.ToUpper(x.Ruta)] {
			continue
		}
		vistos[strings.ToUpper(x.Ruta)] = true
		nuevo(Hallazgo{Seccion: "UBICACIONES", Rutas: []string{x.Ruta},
			Titulo: fmt.Sprintf("%s en disco · certificado asociado a %s", base(x.Ruta), cl.Nombre),
			Que:    fmt.Sprintf("%s: creado %s, modificado %s.", x.Ruta, horaDia(x.Creado, a.c.Inicio), horaDia(x.Modificado, a.c.Inicio)),
			Prueba: []string{"Certificado a nombre de " + x.Firmante + ". Identidad sin verificar."}})
	}

	for _, c := range a.ubic.Carpetas {
		for _, n := range cl.Carpetas {
			if strings.EqualFold(base(c.Ruta), n) {
				nuevo(Hallazgo{Seccion: "UBICACIONES", Hora: c.Modificada, Rutas: []string{c.Ruta},
					Titulo: fmt.Sprintf("Carpeta asociada a %s: %s (último cambio %s)", cl.Nombre, c.Ruta, AntesDe(c.Modificada, a.c.Inicio)),
					Que:    fmt.Sprintf("%s existe: creada %s, último cambio %s.", c.Ruta, horaDia(c.Creada, a.c.Inicio), horaDia(c.Modificada, a.c.Inicio)),
					Prueba: []string{"carpetas de programas en AppData y en el perfil"}})
			}
		}
	}

	var canales []string
	a.datos("CANALES", &canales)
	n := 0
	for _, c := range canales {
		for _, x := range cl.Canales {
			if x != "" && strings.HasPrefix(strings.ToLower(c), strings.ToLower(x)) {
				n++
				break
			}
		}
	}
	if n > 0 {
		nuevo(Hallazgo{Seccion: "CANALES", Titulo: fmt.Sprintf("Canal abierto con nombre asociado a %s", cl.Nombre),
			Que:    fmt.Sprintf("Hay %d canal(es) abierto(s) con el nombre que usa %s.", n, cl.Nombre),
			Prueba: []string{"named pipes abiertas al empezar la SS"}})
	}

	accion := map[string]string{"eliminado": "se borra", "borrado_directo": "se borra", "a_papelera": "va a la papelera", "papelera_vaciada": "se vacía de la papelera",
		"renombrado": "se renombra", "movido": "se mueve"}
	m := 0
	for _, e := range a.usn {
		if m < 10 && enCarpeta(e.Carpeta) {
			m++
			a.extras = append(a.extras, Evento{Hora: e.Hora, Texto: fmt.Sprintf("%s: %s %s\\%s", cl.Nombre, accion[e.Tipo], e.Carpeta, e.Nombre)})
		}
	}
}

// enRaiz: programas ejecutados desde la raiz de una unidad con Minecraft abierto.
func (a *analisis) enRaiz() {
	marcadas := map[string]bool{}
	for _, h := range a.r.Hallazgos {
		for _, r := range h.Rutas {
			marcadas[strings.ToUpper(r)] = true
		}
	}
	for _, p := range a.pf.Archivos {
		ruta := a.rutaExe(p)
		d := dir(ruta)
		durante := a.horaEjecucion(p.Ultimas)
		if strings.HasPrefix(p.Programa, "JAVA") || p.Programa == "SS-RECOLECTOR.EXE" || len(d) != 2 || d[1] != ':' ||
			durante.IsZero() || marcadas[strings.ToUpper(ruta)] {
			continue
		}
		a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{Nivel: "MEDIA", Seccion: "PREFETCH", Tipo: "Ejecución", Hora: durante, Rutas: []string{ruta},
			Titulo: fmt.Sprintf("%s ejecutado desde la raíz de %s con Minecraft abierto (%s)", base(ruta), d, AntesDe(durante, a.c.Inicio)),
			Que:    fmt.Sprintf("Prefetch registra %s en total y un inicio a las %s con el juego abierto.%s", vecesN(p.Ejecuciones), hora(durante), sigue(p.Existe)),
			Limite: "La ubicación y la hora no demuestran interacción con el juego.",
			Prueba: []string{"Prefetch " + p.Archivo}})
	}
}

// archivos: la ruta principal de cada hallazgo, si sigue ahi y donde mas aparece.
func (a *analisis) archivos() {
	visto := map[string]int{}
	for _, h := range a.r.Hallazgos {
		if len(h.Rutas) == 0 || h.esRegistroJuego() {
			continue
		}
		ruta := h.Rutas[0]
		u := a.clave(ruta)
		jar, _ := a.jarDe(h)
		if jar.Borrado {
			u += "\x00"
		}
		if a.c.Plataforma == "linux" && !strings.HasPrefix(ruta, "/") || a.c.Plataforma != "linux" && (len(ruta) < 3 || ruta[1] != ':') {
			continue
		}
		if i, ok := visto[u]; ok {
			ar := &a.r.Archivos[i]
			if h.Cliente != "" && ar.Cliente == "" {
				ar.Cliente = h.Cliente
				ar.Tipo = h.Tipo
				ar.Motivo = motivo(h)
			}
			continue
		}
		visto[u] = len(a.r.Archivos)
		estado := a.estado(ruta)
		if jar.Borrado {
			estado = "borrado, abierto por Minecraft"
		}
		a.r.Archivos = append(a.r.Archivos, Archivo{Ruta: ruta, Tipo: h.Tipo, Motivo: motivo(h), Nivel: h.Nivel, Cliente: h.Cliente, Estado: estado, Otras: a.otras(ruta, jar.SHA256)})
	}
}

// estado: lo que se sabe de la ruta ahora mismo; "" si ninguna seccion la vio.
func (a *analisis) estado(ruta string) string {
	u := a.clave(ruta)
	igual := func(x string) bool { return a.clave(x) == u }
	for _, p := range a.procs {
		if igual(p.Ruta) {
			return fmt.Sprintf("abierto ahora (PID %d)", p.PID)
		}
	}
	for _, x := range a.ubic.Archivos {
		if igual(x.Ruta) {
			return "sigue ahí"
		}
	}
	for _, x := range a.ubic.Carpetas {
		if igual(x.Ruta) {
			return "sigue ahí"
		}
	}
	if _, ok := a.jars[u]; ok {
		return "sigue ahí"
	}
	b, d := a.clave(base(ruta)), strings.ToUpper(dir(ruta))
	for i := len(a.usn) - 1; i >= 0; i-- {
		e := a.usn[i]
		if strings.ToUpper(e.Nombre) != b || strings.ToUpper(e.Carpeta) != d {
			continue
		}
		cuando := horaDia(e.Hora, a.c.Inicio)
		switch e.Tipo {
		case "borrado_directo", "eliminado":
			return "borrado " + cuando
		case "a_papelera":
			return "enviado a la papelera " + cuando
		case "renombrado":
			return "renombrado a " + e.NombreNuevo + " " + cuando
		case "movido":
			if e.CarpetaNueva != "" {
				return "movido a " + e.CarpetaNueva + " " + cuando
			}
		}
	}
	var existe *bool
	for _, p := range a.pf.Archivos {
		if igual(a.rutaExe(p)) && p.Existe != nil {
			existe = p.Existe
		}
	}
	for _, j := range a.pf.JarsJava {
		if igual(j.Ruta) && j.Existe != nil {
			existe = j.Existe
		}
	}
	for _, x := range a.bam {
		if igual(x.Ruta) && x.YaNoExiste {
			f := false
			existe = &f
		}
	}
	switch {
	case existe == nil:
		return ""
	case *existe:
		return "sigue ahí"
	}
	return "ya no está"
}

// otras: donde mas aparece un archivo con el mismo nombre: otras carpetas, renombrados y movidos.
func (a *analisis) otras(ruta, hash string) []string {
	u, b := a.clave(ruta), a.clave(base(ruta))
	var r []string
	add := func(s string) {
		if len(r) < 6 && !slices.Contains(r, s) {
			r = append(r, s)
		}
	}
	mismo := func(x string) bool { return x != "" && a.clave(base(x)) == b && a.clave(x) != u }
	for _, p := range a.pf.Archivos {
		if x := a.rutaExe(p); mismo(x) && len(p.Ultimas) > 0 {
			add(fmt.Sprintf("mismo nombre ejecutado desde %s (último %s)", x, horaDia(p.Ultimas[0], a.c.Inicio)))
		}
	}
	for _, x := range a.bam {
		if mismo(x.Ruta) {
			add(fmt.Sprintf("mismo nombre usado desde %s (último %s)", x.Ruta, horaDia(x.Ultima, a.c.Inicio)))
		}
	}
	for _, x := range a.ubic.Archivos {
		if mismo(x.Ruta) {
			add("mismo nombre en " + x.Ruta)
		}
	}
	for _, j := range a.ordenJars {
		if a.clave(j.Ruta) == u {
			continue
		}
		if len(hash) == 64 && strings.EqualFold(hash, j.SHA256) {
			add("mismo SHA-256 en " + j.Ruta)
		} else if mismo(j.Ruta) {
			add("mismo nombre en " + j.Ruta)
		}
	}
	for _, e := range a.usn {
		cuando := horaDia(e.Hora, a.c.Inicio)
		switch {
		case e.Tipo == "renombrado" && strings.EqualFold(e.Carpeta, dir(ruta)) && strings.ToUpper(e.Nombre) == b:
			add(fmt.Sprintf("renombrado a %s en %s (%s)", e.NombreNuevo, e.Carpeta, cuando))
		case e.Tipo == "renombrado" && strings.EqualFold(e.Carpeta, dir(ruta)) && strings.ToUpper(e.NombreNuevo) == b:
			add(fmt.Sprintf("antes se llamaba %s (%s)", e.Nombre, cuando))
		case e.Tipo == "movido" && (strings.EqualFold(e.Carpeta, dir(ruta)) || strings.EqualFold(e.CarpetaNueva, dir(ruta))) && strings.ToUpper(e.Nombre) == b && e.CarpetaNueva != "":
			add(fmt.Sprintf("movido de %s a %s (%s)", e.Carpeta, e.CarpetaNueva, cuando))
		}
	}
	return r
}

// PermisoJava interpreta la máscara de acceso registrada por Windows.
func PermisoJava(mascara string) string {
	n, err := strconv.ParseUint(mascara, 0, 32)
	if err == nil {
		switch n & 0x22 {
		case 0x22:
			return "puede escribir en la memoria de Minecraft y crear hilos"
		case 0x20:
			return "puede escribir en la memoria de Minecraft"
		case 0x02:
			return "puede crear hilos en Minecraft"
		}
	}
	return "tiene acceso al proceso de Minecraft"
}
