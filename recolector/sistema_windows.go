package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"mcss/recolector/informe"
)

func entorno() (time.Time, string) {
	return inicioSS.Add(-windows.DurationSinceBoot()), versionWindows()
}

func avisar() {
	fmt.Println("Se revisarán la memoria del juego, mods, procesos, ventanas y canales abiertos,")
	fmt.Println("caché DNS, registros de ejecución, borrados de C:, tareas y categorías de limpieza.")
	fmt.Println("También se comprueban máquinas virtuales y grabadores abiertos.")
	fmt.Println("Se consultarán el perfil actual y los registros del sistema. Guarda el informe en una carpeta privada.")
}

func fuentes() []paso {
	return []paso{
		{"PROCESOS", "programas abiertos", procesos}, {"CANALES", "canales entre programas", canales},
		{"JAVAW", "Minecraft y su memoria (tarda)", javaw},
		{"DNS", "nombres en caché", dns}, {"VENTANAS", "ventanas ocultas a la captura", ventanas},
		{"SERVICIOS", "servicios que guardan rastros", servicios}, {"RASTROS BORRADOS (USN)", "archivos borrados de C:", usn},
		{"PREFETCH", "programas ejecutados", prefetch}, {"BAM", "programas ejecutados (BAM)", bam},
		{"JARS", "jars en el disco", jars}, {"UBICACIONES", "exe y jars sueltos, carpetas", ubicaciones},
		{"JUEGO", "carpetas, mods y logs del juego", juego},
		{"EVENTOS", "eventos de Windows", eventos}, {"OTROS RASTROS", "tareas, historial y drivers", rastros},
		{"ENTORNO", "máquina virtual y grabadores", entornoWindows},
	}
}

// entornoWindows revisa el fabricante del equipo y los programas de captura.
func entornoWindows(s *Seccion) error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	fabricante, _, err := k.GetStringValue("SystemManufacturer")
	producto, _, err2 := k.GetStringValue("SystemProductName")
	if err = errors.Join(err, err2); err != nil {
		return err
	}
	describirVM(s, familiaVM(fabricante, producto))
	nombres, _ := nombresProcesos()
	if len(nombres) == 0 {
		s.Estado = "parcial"
		s.add("NC", "no se pudo consultar la lista de programas abiertos")
	}
	describirProgramas(s, slices.Collect(maps.Values(nombres)))
	return nil
}

func finalizar(s *Seccion) {
	if procesos, ok := s.Datos.([]*ProcesoJava); ok {
		firmas := informe.FirmasIncluidas()
		for _, j := range procesos {
			j.Coincidencias = firmas.CompararMemoria(j.Textos)
			j.Textos = nil
			j.LineaComandos = ""
		}
	}

	if !windows.GetCurrentProcessToken().IsElevated() && s.Estado != "" && s.Estado != "ok" {
		s.add("NC", "sin permisos de administrador")
	}
}

func salida(nombre string) string {
	if dir, err := os.Getwd(); err == nil && os.Getenv("WINDIR") != "" && strings.HasPrefix(strings.ToLower(dir), strings.ToLower(os.Getenv("WINDIR"))) {
		if exe, err := os.Executable(); err == nil {
			nombre = filepath.Join(filepath.Dir(exe), nombre)
		}
	}

	return nombre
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

// perfiles devuelve la carpeta personal de la cuenta actual.
func perfiles() []string {
	dir, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(dir) {
		return nil
	}
	return []string{dir}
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

func dimensiones() (int, int) {
	var info windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(windows.Handle(os.Stdout.Fd()), &info) != nil {
		return 0, 0
	}
	cols := int(info.Window.Right-info.Window.Left) + 1
	filas := int(info.Window.Bottom-info.Window.Top) + 1
	return cols, filas
}
