package main

import (
	"errors"
	"fmt"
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

func avisar() {
	fmt.Println("Se revisarán el proceso Java de Minecraft de tu usuario, sus opciones de arranque y")
	fmt.Println("los JAR que tiene abiertos, los mods y JAR del juego y las listas de mods de los")
	fmt.Println("últimos 14 días. No se leerá memoria.")
	fmt.Println("Del historial de bash, zsh y fish y de tus órdenes con sudo se guardan la categoría")
	fmt.Println("y la hora: borrado de mods, historial o registros, ptrace_scope y precarga de bibliotecas.")
	fmt.Println("También se comprueban máquinas virtuales, grabadores abiertos y ventanas ocultas a la captura.")
}

func fuentes() []paso {
	return []paso{
		{"JAVAW", "Minecraft de tu usuario", javaLinux},
		{"JARS", "JAR y mods del juego", jarsLinux},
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
