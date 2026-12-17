// Package informe lee el JSON de una SS y arma el resumen, los hallazgos, la linea de tiempo y los datos.
package informe

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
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
	Version, Equipo, Windows string
	Inicio, Arranque         time.Time
	Juego                    string
	Veredicto                string
	Cliente                  string
	Hallazgos                []Hallazgo
	Linea                    []Evento
	Archivos                 []Archivo
	Revisado                 []string
	NoComprobado             []string
	Datos                    []Bloque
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
	Nombre    string   `json:"nombre"`
	Memoria   []string `json:"memoria"`   // textos en la memoria de javaw
	DNS       []string `json:"dns"`       // dominios (tambien subdominios)
	Mods      []string `json:"mods"`      // id del mod en los logs del juego
	Carpetas  []string `json:"carpetas"`  // carpetas propias, en la del juego o en AppData
	Paquetes  []string `json:"paquetes"`  // prefijos de paquetes de clases, con barras
	Firmantes []string `json:"firmantes"` // quien firma su cargador
	Canales   []string `json:"canales"`   // inicio del nombre de sus named pipes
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

// Abrir lee un SS-*.json o SS-*.json.gz.
func Abrir(ruta string) ([]byte, error) {
	b, err := os.ReadFile(ruta)
	if err != nil || len(b) < 2 || b[0] != 0x1f || b[1] != 0x8b {
		return b, err
	}
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(z)
}

// Campos del JSON del recolector que usan las reglas.

type hallazgoCrudo struct {
	Nivel string    `json:"nivel"`
	Texto string    `json:"texto"`
	Hora  time.Time `json:"hora"`
	Rutas []string  `json:"rutas"`
}

type seccionCruda struct {
	Nombre    string          `json:"nombre"`
	Estado    string          `json:"estado"`
	Error     string          `json:"error"`
	Ms        int64           `json:"ms"`
	Hallazgos []hallazgoCrudo `json:"hallazgos"`
	Datos     json.RawMessage `json:"datos"`
}

type crudo struct {
	Version   string         `json:"version"`
	Inicio    time.Time      `json:"ss_iniciada"`
	Arranque  time.Time      `json:"arranque"`
	Equipo    string         `json:"equipo"`
	Windows   string         `json:"windows"`
	Secciones []seccionCruda `json:"secciones"`
}

type procesoJava struct {
	Minecraft *bool     `json:"minecraft"`
	PID       uint32    `json:"pid"`
	Ruta      string    `json:"ruta"`
	Inicio    time.Time `json:"inicio"`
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

type analisis struct {
	c      crudo
	r      *Resultado
	juego  procesoJava // el javaw del juego; PID 0 si Minecraft no esta abierto
	extras []Evento    // filas de la linea de tiempo que no son hallazgos

	pf        datosPrefetch
	vol       map[string]string
	usn       []eventoUSN
	bam       []entradaBAM
	procs     []procesoAbierto
	ubic      datosUbicaciones
	jars      map[string]jarDisco
	ordenJars []jarDisco
	juegos    map[uint32]bool
}

// Analizar arma el resultado. f puede ser nil.
func Analizar(datos []byte, f *Firmas) (*Resultado, error) {
	a := &analisis{}
	if err := json.Unmarshal(datos, &a.c); err != nil {
		return nil, fmt.Errorf("JSON de la SS ilegible: %w", err)
	}
	a.r = &Resultado{Version: a.c.Version, Equipo: a.c.Equipo, Windows: a.c.Windows, Inicio: a.c.Inicio, Arranque: a.c.Arranque}
	a.secciones()
	a.cobertura(f)
	a.cargar()
	a.inventario()
	a.minecraft()
	a.memoria(f)
	a.javaSuelto()
	if f != nil && !f.ejemplo {
		a.firmas(f)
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
		a.jars[strings.ToUpper(j.Ruta)] = j
	}
}

// datos decodifica los datos de la seccion cuyo nombre empieza por prefijo.
func (a *analisis) datos(prefijo string, v any) bool {
	for _, s := range a.c.Secciones {
		if strings.HasPrefix(s.Nombre, prefijo) && len(s.Datos) > 0 && string(s.Datos) != "null" {
			if json.Unmarshal(s.Datos, v) != nil {
				a.aviso(s.Nombre + ": datos incompatibles")
				return false
			}
			return true
		}
	}
	return false
}

// noComprobado reconoce los avisos de "no se pudo leer" de versiones anteriores a la 0.4.0.
func noComprobado(h hallazgoCrudo) bool {
	t := strings.ToLower(h.Texto)
	return h.Nivel == "NC" || strings.HasPrefix(t, "no comprobado") || strings.HasPrefix(t, "comprobado solo en parte") ||
		strings.Contains(t, "no se pudo leer") || strings.Contains(t, "no se puede abrir") || strings.Contains(t, "no comprobado")
}

func (a *analisis) secciones() {
	for _, s := range a.c.Secciones {
		b := Bloque{Seccion: s.Nombre, Estado: s.Estado, Ms: s.Ms}
		alerta, nc := false, false
		for _, h := range s.Hallazgos {
			switch {
			case h.Nivel != "" && h.Nivel != "ok" && noComprobado(h):
				nc = true
				a.r.NoComprobado = append(a.r.NoComprobado, s.Nombre+": "+limpiarNC(h.Texto))
			case h.Nivel == "ALTA" || h.Nivel == "MEDIA":
				alerta = true
				a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{Nivel: h.Nivel, Titulo: h.Texto, Que: h.Texto, Hora: h.Hora,
					Rutas: h.Rutas, Seccion: s.Nombre, Prueba: []string{"sección " + s.Nombre}})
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
	r := strings.ToLower(ruta)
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
		nombres = append(nombres, fmt.Sprintf("%s abierto desde %s, PID %d", nombre, hora(p.Inicio), p.PID))
		if !p.Inicio.IsZero() {
			a.extras = append(a.extras, Evento{Hora: p.Inicio, Texto: fmt.Sprintf("Inicio de %s (PID %d)", nombre, p.PID)})
		}
	}
	switch len(nombres) {
	case 0:
		a.r.Juego = "sin instancia identificada"
		a.aviso("JAVAW: no se pudo vincular una instancia activa con la partida")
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

func base(r string) string { return r[strings.LastIndex(r, `\`)+1:] }
func dir(r string) string {
	if i := strings.LastIndex(r, `\`); i >= 0 {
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
				h.Titulo = fmt.Sprintf("%s figura en Prefetch de Java · Java se ejecutó con el juego abierto (%s)", base(jar), antesDe(durante, a.c.Inicio))
				h.Que = fmt.Sprintf("%s se ejecutó a las %s con el juego abierto. Su registro menciona un JAR %s.", quien, hora(durante), donde)
			case !ult.IsZero() && !ult.After(a.c.Inicio) && a.c.Inicio.Sub(ult) < 24*time.Hour:
				h.Nivel = "MEDIA"
				h.Titulo = fmt.Sprintf("%s figura en Prefetch de Java (%s)", base(jar), antesDe(ult, a.c.Inicio))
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
			Modificado time.Time `json:"modificado"`
			Mods       []mod     `json:"mods"`
		} `json:"logs"`
	}
	a.datos("JUEGO", &juegos)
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
			var logs, pruebas []string
			var ultimo time.Time
			for _, j := range juegos {
				for _, l := range j.Logs {
					for _, m := range l.Mods {
						if id != "" && strings.EqualFold(m.ID, id) {
							ruta := l.Archivo
							if base(ruta) == ruta && j.Ruta != "" {
								ruta = strings.TrimRight(j.Ruta, `\`) + `\logs\` + ruta
							}
							logs = append(logs, ruta)
							pruebas = append(pruebas, fmt.Sprintf("%s · %s %s · modificado %s", base(ruta), m.ID, m.Version, horaDia(l.Modificado, a.c.Inicio)))
							if l.Modificado.After(ultimo) {
								ultimo = l.Modificado
							}
							break
						}
					}
				}
			}
			if len(logs) == 0 {
				continue
			}
			a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{Nivel: "ALTA", Seccion: "JUEGO", Cliente: cl.Nombre, Rutas: logs, Hora: ultimo,
				Titulo: fmt.Sprintf("ID %s asociado a %s · registros del juego: %d (último cambio %s)", id, cl.Nombre, len(logs), antesDe(ultimo, a.c.Inicio)),
				Que:    fmt.Sprintf("El ID %s de la lista de mods coincide con %s.", id, cl.Nombre),
				Prueba: pruebas})
		}
		for _, j := range juegos {
			for _, e := range j.Entradas {
				for _, c := range cl.Carpetas {
					if e.Carpeta && c != "" && strings.EqualFold(e.Nombre, c) {
						a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{Nivel: "ALTA", Seccion: "JUEGO", Cliente: cl.Nombre, Tipo: "Carpeta en disco", Limite: "El nombre de una carpeta no demuestra ejecución.", Rutas: []string{strings.TrimRight(j.Ruta, `\`) + `\` + e.Nombre},
							Titulo: fmt.Sprintf("Carpeta %s asociada a %s en %s", e.Nombre, cl.Nombre, j.Ruta),
							Que:    fmt.Sprintf("La carpeta del juego tiene una carpeta %s, cuyo nombre coincide con %s.", e.Nombre, cl.Nombre),
							Prueba: []string{fmt.Sprintf("JUEGO: %s\\%s", j.Ruta, e.Nombre)}})
					}
				}
			}
		}
		for _, jar := range a.ordenJars {
			var prueba []string
			for _, m := range jar.Mods {
				if m.ID != "" && slices.ContainsFunc(cl.Mods, func(id string) bool { return strings.EqualFold(id, m.ID) }) {
					prueba = append(prueba, "ID de mod coincidente · "+m.ID)
					for _, j := range juegos {
						for _, l := range j.Logs {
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
		paquete:
			for _, p := range jar.Paquetes {
				for _, x := range cl.Paquetes {
					if x != "" && (p == x || strings.HasPrefix(p, x+"/")) {
						prueba = append(prueba, "Paquete de clases coincidente · "+p)
						break paquete
					}
				}
			}
			if len(prueba) == 0 {
				continue
			}
			a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{Nivel: "ALTA", Seccion: "JARS", Cliente: cl.Nombre, Rutas: []string{jar.Ruta},
				Titulo: fmt.Sprintf("%s · contenido asociado a %s", base(jar.Ruta), cl.Nombre),
				Que:    fmt.Sprintf("El contenido de %s coincide con indicadores de %s.", base(jar.Ruta), cl.Nombre),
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
		if h.Tipo == "Registro del juego" && !h.Hora.IsZero() && h.Hora.Before(a.juego.Inicio) {
			h.Tipo = "Registro anterior al juego"
			h.Nivel = "MEDIA"
			h.Titulo = "Registro anterior · " + h.Titulo
		}
		if h.Tipo == "Ejecución anterior al juego" {
			h.Nivel = "MEDIA"
		}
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
		anterior, disco := true, true
		for _, h := range r.Hallazgos {
			if h.Cliente != nombre {
				continue
			}
			anterior = anterior && (h.Tipo == "Registro anterior al juego" || h.Tipo == "Ejecución anterior al juego")
			disco = disco && (h.Tipo == "En disco" || h.Tipo == "Carpeta en disco")
		}
		switch {
		case anterior:
			clientes[i] += " (solo registros anteriores al juego)"
		case disco:
			clientes[i] += " (solo en disco)"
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

// antesDe: "5 min antes de la SS".
func antesDe(t, ss time.Time) string {
	d := ss.Sub(t)
	switch {
	case t.IsZero():
		return "hora desconocida"
	case d < 0:
		return "después del inicio de la SS"
	case d < time.Minute:
		return "segundos antes de la SS"
	case d < time.Hour:
		return fmt.Sprintf("%d min antes de la SS", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h antes de la SS", int(d.Hours()))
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
		h.Nivel, h.Cliente = "ALTA", cl.Nombre
		if h.Seccion == "UBICACIONES" || h.Seccion == "CANALES" {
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
			Titulo: fmt.Sprintf("%s · posible cargador de %s · %s, última ejecución %s", base(ruta), cl.Nombre, vecesN(p.Ejecuciones), antesDe(p.Ultimas[0], a.c.Inicio)),
			Que:    fmt.Sprintf("%s se ejecutó %s. Últimas veces: %s.%s", ruta, vecesN(p.Ejecuciones), strings.Join(horas, ", "), sigue(p.Existe)),
			Prueba: append([]string{"Prefetch " + p.Archivo}, prueba...)})
		for _, t := range p.Ultimas[1:] {
			a.extras = append(a.extras, Evento{Hora: t, Texto: fmt.Sprintf("Se ejecuta %s · posible relación con %s", ruta, cl.Nombre)})
		}
	}

	var javas []struct {
		PID     uint32 `json:"pid"`
		Handles []struct {
			PID uint32 `json:"pid"`
		} `json:"handles_con_escritura"`
	}
	a.datos("JAVAW", &javas)
	acceso := map[uint32]uint32{}
	for _, j := range javas {
		if !a.juegos[j.PID] {
			continue
		}
		for _, h := range j.Handles {
			acceso[h.PID] = j.PID
		}
	}
	for _, p := range a.procs {
		if !firma(p.Firmante) {
			continue
		}
		h := Hallazgo{Seccion: "PROCESOS", Hora: p.Inicio, Rutas: []string{p.Ruta},
			Titulo: fmt.Sprintf("%s abierto (PID %d) · certificado asociado a %s", base(p.Ruta), p.PID, cl.Nombre),
			Que:    fmt.Sprintf("%s (PID %d) está abierto desde las %s.", p.Ruta, p.PID, hora(p.Inicio)),
			Prueba: []string{"Certificado a nombre de " + p.Firmante}}
		if j, ok := acceso[p.PID]; ok {
			h.Titulo += ", con acceso a la memoria de Minecraft"
			h.Que += fmt.Sprintf(" Puede escribir en la memoria de Minecraft (PID %d).", j)
		}
		nuevo(h)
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
					Titulo: fmt.Sprintf("Carpeta asociada a %s: %s (último cambio %s)", cl.Nombre, c.Ruta, antesDe(c.Modificada, a.c.Inicio)),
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
			Titulo: fmt.Sprintf("%s ejecutado desde la raíz de %s con Minecraft abierto (%s)", base(ruta), d, antesDe(durante, a.c.Inicio)),
			Que:    fmt.Sprintf("Prefetch registra %s en total y un inicio a las %s con el juego abierto.%s", vecesN(p.Ejecuciones), hora(durante), sigue(p.Existe)),
			Limite: "La ubicación y la hora no demuestran interacción con el juego.",
			Prueba: []string{"Prefetch " + p.Archivo}})
	}
}

// archivos: la ruta principal de cada hallazgo, si sigue ahi y donde mas aparece.
func (a *analisis) archivos() {
	visto := map[string]int{}
	for _, h := range a.r.Hallazgos {
		if len(h.Rutas) == 0 || h.Tipo == "Registro del juego" || h.Tipo == "Registro anterior al juego" {
			continue
		}
		ruta := h.Rutas[0]
		u := strings.ToUpper(ruta)
		if len(ruta) < 3 || ruta[1] != ':' {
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
		a.r.Archivos = append(a.r.Archivos, Archivo{Ruta: ruta, Tipo: h.Tipo, Motivo: motivo(h), Nivel: h.Nivel, Cliente: h.Cliente, Estado: a.estado(ruta), Otras: a.otras(ruta)})
	}
}

// estado: lo que se sabe de la ruta ahora mismo; "" si ninguna seccion la vio.
func (a *analisis) estado(ruta string) string {
	u := strings.ToUpper(ruta)
	igual := func(x string) bool { return strings.ToUpper(x) == u }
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
	b, d := strings.ToUpper(base(ruta)), strings.ToUpper(dir(ruta))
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
func (a *analisis) otras(ruta string) []string {
	u, b := strings.ToUpper(ruta), strings.ToUpper(base(ruta))
	var r []string
	add := func(s string) {
		if len(r) < 6 && !slices.Contains(r, s) {
			r = append(r, s)
		}
	}
	mismo := func(x string) bool { return x != "" && strings.ToUpper(base(x)) == b && strings.ToUpper(x) != u }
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
		if strings.EqualFold(j.Ruta, ruta) {
			continue
		}
		if hash := a.jars[u].SHA256; len(hash) == 64 && strings.EqualFold(hash, j.SHA256) {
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
