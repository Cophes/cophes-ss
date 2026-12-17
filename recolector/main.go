// Minecraft SS: recolector.
//
// Compilar: go build -trimpath -ldflags "-s -w" -o ss-recolector.exe .
// ss-recolector.exe -abrir SS-<fecha>.json.gz abre una SS guardada.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"mcss/recolector/informe"
)

const version = "0.7.1"

const (
	verde    = "\x1b[32m"
	amarillo = "\x1b[33m"
	rojo     = "\x1b[31m"
	tenue    = "\x1b[2m"
	normal   = "\x1b[0m"
)

// Hallazgo es una linea de una seccion. Nivel: "ALTA", "MEDIA", "ok", "" (dato) o "NC" (no se pudo comprobar).
type Hallazgo struct {
	Nivel string    `json:"nivel"`
	Texto string    `json:"texto"`
	Hora  time.Time `json:"hora,omitzero"`
	Rutas []string  `json:"rutas,omitempty"`
}

// Estado de una seccion: "ok", "parcial", "sin_permiso", "no_existe", "no_compatible" o "error".
type Seccion struct {
	Nombre    string     `json:"nombre"`
	Estado    string     `json:"estado"`
	Version   string     `json:"version"`
	Ms        int64      `json:"ms"`
	Error     string     `json:"error,omitempty"`
	Hallazgos []Hallazgo `json:"hallazgos"`
	Datos     any        `json:"datos"`
}

func (s *Seccion) add(nivel, formato string, a ...any) {
	s.Hallazgos = append(s.Hallazgos, Hallazgo{Nivel: nivel, Texto: fmt.Sprintf(formato, a...)})
}

// alerta: hallazgo con hora y rutas para el detalle.
func (s *Seccion) alerta(nivel string, cuando time.Time, rutas []string, formato string, a ...any) {
	s.Hallazgos = append(s.Hallazgos, Hallazgo{nivel, fmt.Sprintf(formato, a...), cuando, rutas})
}

var (
	inicioSS time.Time
	arranque time.Time
	consola  bool
)

func main() {
	abrir := flag.String("abrir", "", "abre una SS guardada (SS-<fecha>.json.gz) sin recoger nada")
	flag.Parse()
	activarColor()
	consola = informe.EsConsola()
	if *abrir != "" {
		b, err := informe.Abrir(*abrir)
		if err == nil {
			err = resultados(b, *abrir)
		}
		if err != nil {
			fmt.Println(rojo + err.Error() + normal)
			os.Exit(1)
		}
		return
	}

	if consola {
		intro()
	}
	fmt.Printf("Cophes SS %s · revisión local de Minecraft\n", version)
	fmt.Println("Se revisarán la memoria del juego, mods, procesos, ventanas y canales abiertos,")
	fmt.Println("caché DNS, registros de ejecución y borrado de archivos, tareas y comandos de limpieza.")
	fmt.Println("Se guardará un informe local con rutas, horas y datos técnicos. No se enviará automáticamente.")
	fmt.Println("Pulsa Enter para aceptar o escribe N y pulsa Enter para cancelar.")
	respuesta, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil || strings.TrimSpace(respuesta) != "" {
		fmt.Println("Revisión cancelada.")
		return
	}
	inicioSS = time.Now()
	arranque = inicioSS.Add(-windows.DurationSinceBoot())
	equipo, _ := os.Hostname()
	ver := versionWindows()
	fmt.Printf("SS iniciada %s · %s · %s · arranque %s\n", hora(inicioSS), equipo, ver, hora(arranque))
	fmt.Printf("Minecraft SS %s · solo lectura · el informe se guarda en este PC\n\n", version)
	admin := windows.GetCurrentProcessToken().IsElevated()

	pasos := []struct {
		nombre, que string
		f           func(*Seccion) error
	}{
		{"PROCESOS", "programas abiertos", procesos}, {"CANALES", "canales entre programas", canales},
		{"JAVAW", "Minecraft y su memoria (tarda)", javaw},
		{"DNS", "nombres en caché", dns}, {"VENTANAS", "ventanas ocultas a la captura", ventanas},
		{"SERVICIOS", "servicios que guardan rastros", servicios}, {"RASTROS BORRADOS (USN)", "archivos borrados", usn},
		{"PREFETCH", "programas ejecutados", prefetch}, {"BAM", "programas ejecutados (BAM)", bam},
		{"JARS", "jars en el disco", jars}, {"UBICACIONES", "exe y jars sueltos, carpetas", ubicaciones},
		{"JUEGO", "carpetas, mods y logs del juego", juego},
		{"EVENTOS", "eventos de Windows", eventos}, {"OTROS RASTROS", "tareas, historial y drivers", rastros},
	}
	var secciones []*Seccion
	for _, p := range pasos {
		s := &Seccion{Nombre: p.nombre, Version: version}
		fin := progreso(p.nombre, p.que)
		t := time.Now()
		func() {
			defer func() {
				if r := recover(); r != nil {
					s.Error = fmt.Sprint("fallo interno: ", r)
					s.Estado = "error"
				}
			}()
			if err := p.f(s); err != nil {
				s.Error = err.Error()
				s.Estado = estadoDeError(err)
			}
		}()
		if procesos, ok := s.Datos.([]*ProcesoJava); ok {
			firmas := informe.FirmasIncluidas()
			for _, j := range procesos {
				j.Coincidencias = firmas.CompararMemoria(j.Textos)
				j.Textos = nil
				j.LineaComandos = ""
			}
		}
		s.Ms = time.Since(t).Milliseconds()
		if s.Estado == "" {
			s.Estado = "ok"
		}
		if s.Error != "" {
			s.add("NC", "%s", s.Error)
		}
		if !admin && s.Estado != "ok" {
			s.add("NC", "sin permisos de administrador")
		}
		fin(s)
		secciones = append(secciones, s)
	}

	ruta, b := guardar(map[string]any{
		"version": version, "ss_iniciada": inicioSS, "arranque": arranque, "equipo": equipo, "windows": ver, "secciones": secciones,
	})
	if b == nil {
		os.Exit(1)
	}
	if err := resultados(b, ruta); err != nil {
		fmt.Println(rojo + "no se pudo mostrar el resultado: " + err.Error() + normal)
	}
}

// resultados analiza el JSON y abre la pantalla, o imprime el informe si la salida no es una consola.
func resultados(b []byte, ruta string) error {
	r, err := informe.Analizar(b, informe.FirmasIncluidas())
	if err != nil {
		return err
	}
	if !consola {
		fmt.Print("\n" + informe.Texto(r))
		return nil
	}
	return informe.Mostrar(r, ruta)
}

// progreso escribe una linea por seccion; mientras trabaja, la linea gira y cuenta los segundos.
func progreso(nombre, que string) func(*Seccion) {
	etiqueta := fmt.Sprintf("  %-24s %-34s", nombre, que)
	listo := make(chan struct{})
	var wg sync.WaitGroup
	if consola {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := time.Now()
			for i := 0; ; i++ {
				fmt.Printf("\r%s %c %ds", etiqueta, `|/-\`[i%4], int(time.Since(t).Seconds()))
				select {
				case <-listo:
					return
				case <-time.After(200 * time.Millisecond):
				}
			}
		}()
	}
	return func(s *Seccion) {
		close(listo)
		wg.Wait()
		estado, color := "ok", verde
		if s.Estado != "ok" {
			estado, color = "no comprobado", amarillo
		}
		borrar := ""
		if consola {
			borrar = "\r\x1b[K"
		}
		fmt.Printf("%s%s %s%-13s%s %s%5.1f s%s\n", borrar, etiqueta, color, estado, normal, tenue, float64(s.Ms)/1000, normal)
	}
}

// estadoDeError distingue "no se pudo comprobar" (permiso, no existe, no compatible) de un fallo.
func estadoDeError(err error) string {
	switch {
	case errors.Is(err, windows.ERROR_ACCESS_DENIED), errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD), errors.Is(err, os.ErrPermission):
		return "sin_permiso"
	case errors.Is(err, windows.ERROR_FILE_NOT_FOUND), errors.Is(err, windows.ERROR_PATH_NOT_FOUND), errors.Is(err, os.ErrNotExist):
		return "no_existe"
	case errors.Is(err, windows.ERROR_NOT_SUPPORTED), errors.Is(err, windows.ERROR_INVALID_FUNCTION), errors.Is(err, windows.ERROR_CALL_NOT_IMPLEMENTED):
		return "no_compatible"
	}
	return "error"
}

// guardar escribe SS-<fecha>.json.gz y devuelve su ruta y el JSON (nil si fallo).
func guardar(datos map[string]any) (string, []byte) {
	b, err := json.MarshalIndent(datos, "", " ")
	if err != nil {
		fmt.Println(rojo + "no se pudo crear el JSON: " + err.Error() + normal)
		return "", nil
	}
	var gz bytes.Buffer
	w, _ := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	w.Write(b)
	w.Close()
	nombre := "SS-" + inicioSS.Format("2006-01-02_150405") + ".json.gz"
	if dir, err := os.Getwd(); err == nil && strings.HasPrefix(strings.ToLower(dir), strings.ToLower(os.Getenv("WINDIR"))) {
		if exe, err := os.Executable(); err == nil {
			nombre = filepath.Join(filepath.Dir(exe), nombre)
		}
	}
	archivo, err := os.OpenFile(nombre, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		_, err = archivo.Write(gz.Bytes())
		err = errors.Join(err, archivo.Close())
	}
	if err != nil {
		fmt.Println(rojo + "no se pudo guardar: " + err.Error() + normal)
		return "", nil
	}
	abs, _ := filepath.Abs(nombre)
	suma := sha256.Sum256(gz.Bytes())
	fmt.Printf("\nGuardado %s · %.1f MB (%.1f MB sin comprimir) · sha256 %s\n",
		abs, float64(gz.Len())/1e6, float64(len(b))/1e6, hex.EncodeToString(suma[:]))
	return abs, b
}

func activarColor() {
	windows.SetConsoleOutputCP(65001)
	h := windows.Handle(os.Stdout.Fd())
	var modo uint32
	if windows.GetConsoleMode(h, &modo) == nil {
		windows.SetConsoleMode(h, modo|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
}

func versionWindows() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return "Windows ?"
	}
	defer k.Close()
	disp, _, _ := k.GetStringValue("DisplayVersion")
	build, _, _ := k.GetStringValue("CurrentBuild")
	ubr, _, _ := k.GetIntegerValue("UBR")
	nombre := "Windows 10"
	if n, _ := strconv.Atoi(build); n >= 22000 {
		nombre = "Windows 11"
	}
	return fmt.Sprintf("%s %s (%s.%d)", nombre, disp, build, ubr)
}

// Utilidades compartidas por las secciones.

// perfiles: carpetas de usuario en C:\Users (sin Public, Default ni enlaces).
func perfiles() []string {
	raiz := os.Getenv("SystemDrive") + `\Users`
	entradas, _ := os.ReadDir(raiz)
	var r []string
	for _, e := range entradas {
		switch strings.ToLower(e.Name()) {
		case "public", "default", "default user", "all users":
			continue
		}
		if e.IsDir() && e.Type()&os.ModeSymlink == 0 {
			r = append(r, filepath.Join(raiz, e.Name()))
		}
	}
	return r
}

func hora(t time.Time) string { return t.Local().Format("15:04:05") }

// antes describe t respecto al inicio de la SS: "12 min antes del inicio".
func antes(t time.Time) string {
	d := inicioSS.Sub(t)
	switch {
	case d < 0:
		return "despues del inicio"
	case d < time.Hour:
		return fmt.Sprintf("%d min antes del inicio", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h antes del inicio", int(d.Hours()))
	}
	return fmt.Sprintf("%d dias antes del inicio", int(d.Hours()/24))
}

func filetime(ft uint64) time.Time {
	f := windows.Filetime{LowDateTime: uint32(ft), HighDateTime: uint32(ft >> 32)}
	return time.Unix(0, f.Nanoseconds())
}

// utf16z decodifica UTF-16LE hasta el primer cero.
func utf16z(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		c := uint16(b[i]) | uint16(b[i+1])<<8
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}
