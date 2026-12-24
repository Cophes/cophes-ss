package main

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/charmbracelet/x/ansi"
)

const repositorio = "https://github.com/Cophes/cophes-ss"

var (
	entradaSS   = bufio.NewReader(os.Stdin)
	escrituraSS sync.Mutex
)

type avisoSS struct {
	ancho  int
	color  bool
	lineas []string
}

func (a *avisoSS) texto(estilo, texto string) {
	for _, linea := range strings.Split(ansi.Wrap(texto, a.ancho, ""), "\n") {
		if a.color && estilo != "" && linea != "" {
			linea = estilo + linea + normal
		}
		a.lineas = append(a.lineas, linea)
	}
}

func (a *avisoSS) mostrar(cols, filas int) string {
	var b strings.Builder
	pad := ""
	if a.color {
		pad = strings.Repeat(" ", max(0, (cols-a.ancho)/2))
		if filas > 0 {
			b.WriteString(strings.Repeat("\n", max(0, (filas-len(a.lineas)-2)/2)))
		}
	}
	for _, l := range a.lineas {
		if l != "" {
			b.WriteString(pad + l)
		}
		b.WriteString("\n")
	}
	b.WriteString(pad)
	if a.color {
		b.WriteString(verde + "› " + normal)
	} else {
		b.WriteString("> ")
	}
	return b.String()
}

func nuevoAviso(cols int, color bool) avisoSS {
	if cols < 1 {
		cols = 80
	}
	return avisoSS{ancho: max(1, min(70, cols-3)), color: color}
}

func pantallaConsentimiento(sistema string, registro bool, cols, filas int, color bool) string {
	a := nuevoAviso(cols, color)
	a.texto(verde+"\x1b[1m", "COPHES SS   /   "+sistema+"   ·   v"+version)
	a.texto(tenue, strings.Repeat("─", a.ancho))
	a.texto("\x1b[1m", "Revisión local de Minecraft")
	a.texto("", "Java, mods, registros del juego, JAR y ZIP del perfil.")
	if sistema == "Windows" {
		a.texto("", "Procesos, ventanas, canales, grabadores, VM y DNS.")
		a.texto("", "Ejecutables y controladores. Registros de ejecución y borrados que pueden incluir otras cuentas.")
		a.texto("", "Servicios, tareas, eventos e historial de PowerShell.")
	} else {
		a.texto("", "Procesos, ventanas, grabadores, VM y cámaras virtuales.")
		a.texto("", "Historial de terminal y sudo por categoría y hora.")
	}
	a.texto("", "")
	a.texto("", "Informe local con rutas, horas y datos del PC. Sin envío.")
	a.texto("", "No se buscan contraseñas ni se guardan conversaciones.")
	a.texto("", "La memoria del juego se autoriza por separado.")
	a.texto(verde, "Código público  "+repositorio)
	a.texto("", "")
	if registro {
		a.texto("", "Incluye registro de señales, mods y huellas de JAR.")
		a.texto(verde, "Enter       Aceptar con registro técnico")
	} else {
		a.texto(verde, "Enter       Aceptar y crear el informe local")
		a.texto("", "R + Enter   Añadir registro de señales, mods y huellas")
	}
	a.texto("", "N + Enter   Cancelar")
	return a.mostrar(cols, filas)
}

func nombreSistema() string {
	if runtime.GOOS == "windows" {
		return "Windows"
	}
	return "Linux"
}

func avisoMemoria(pids []uint32, cols int, color bool) string {
	a := nuevoAviso(cols, color)
	var ids []string
	for _, pid := range pids {
		ids = append(ids, strconv.FormatUint(uint64(pid), 10))
	}
	a.texto(amarillo+"\x1b[1m", "PERMISO ADICIONAL   /   Memoria de Minecraft")
	a.texto("", "Solo en esta revisión y con tu cuenta · PID "+strings.Join(ids, ", "))
	a.texto("", "La memoria del juego puede contener datos privados. Se buscan indicios de clientes y se guardan resultados técnicos, sin volcados.")
	a.texto(verde, "S + Enter   Autorizar si el sistema lo permite")
	a.texto("", "Enter       Seguir sin revisar la memoria")
	return a.mostrar(cols, 0)
}

func autorizaMemoria(entrada *bufio.Reader) bool {
	respuesta, err := entrada.ReadString('\n')
	return err == nil && strings.EqualFold(strings.TrimSpace(respuesta), "s")
}

// pedirMemoria solicita permiso para las instancias confirmadas.
func pedirMemoria(pids []uint32) bool {
	if len(pids) == 0 {
		return false
	}
	escrituraSS.Lock()
	defer escrituraSS.Unlock()
	if consola {
		fmt.Print("\r\x1b[K")
	}
	cols, _ := dimensiones()
	fmt.Print("\n" + avisoMemoria(pids, cols, consola))
	ok := autorizaMemoria(entradaSS)
	fmt.Println()
	return ok
}
