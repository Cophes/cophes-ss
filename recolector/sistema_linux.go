package main

import (
	"errors"
	"os"
	"runtime"
	"time"

	"golang.org/x/sys/unix"
)

func entorno() (time.Time, string) {
	var ts unix.Timespec
	var boot time.Time
	if unix.ClockGettime(unix.CLOCK_BOOTTIME, &ts) == nil {
		boot = time.Now().Add(-time.Duration(ts.Nano()))
	}
	return boot, "Linux " + runtime.GOARCH
}

func fuentes() []paso {
	return []paso{
		{"JAVAW", "Minecraft de tu usuario", javaLinux},
		{"MEMORIA", "memoria privada de Minecraft", memoriaLinux},
		{"JARS", "JAR del juego y del perfil", jarsLinux},
		{"JUEGO", "perfiles y listas de mods", juego},
		{"HISTORIAL", "categorías de comandos", historial},
		{"ENTORNO", "máquina virtual y captura", entornoLinux},
	}
}

func dimensiones() (int, int) {
	w, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0
	}
	return int(w.Col), int(w.Row)
}

func estadoDeError(err error) string {
	switch {
	case errors.Is(err, os.ErrPermission):
		return "sin_permiso"
	case errors.Is(err, os.ErrNotExist):
		return "no_existe"
	default:
		return "error"
	}
}

func activarColor()               {}
func finalizar(*Seccion)          {}
func salida(nombre string) string { return nombre }
