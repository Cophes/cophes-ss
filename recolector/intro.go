package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/windows"
)

// intro.gz: cuadros de Cophes en 3D.
//
//go:embed intro.gz
var introGz []byte

const portafolio = "https://me.cophes.online"

// cuadrosIntro: ancho, alto y cuadros de la intro.
func cuadrosIntro() (int, int, []string, error) {
	r, err := gzip.NewReader(bytes.NewReader(introGz))
	if err != nil {
		return 0, 0, nil, err
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return 0, 0, nil, err
	}
	cab, resto, _ := strings.Cut(string(b), "\n")
	var ancho, alto int
	if _, err := fmt.Sscan(cab, &ancho, &alto); err != nil {
		return 0, 0, nil, err
	}
	return ancho, alto, strings.Split(resto, "\f"), nil
}

// intro: Cophes en 3D y el link del portafolio, centrados en la consola.
func intro() {
	var info windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(windows.Handle(os.Stdout.Fd()), &info) != nil {
		return
	}
	cols := int(info.Window.Right-info.Window.Left) + 1
	filas := int(info.Window.Bottom-info.Window.Top) + 1
	ancho, alto, cuadros, err := cuadrosIntro()
	if err != nil || cols < ancho || filas < alto+3 {
		return
	}
	margen := strings.Repeat(" ", (cols-ancho)/2)
	fmt.Print("\x1b[?25l\x1b[2J")
	defer fmt.Print("\x1b[0m\x1b[2J\x1b[H\x1b[?25h")
	for _, c := range cuadros {
		var s strings.Builder
		s.WriteString("\x1b[H\n")
		for _, l := range strings.Split(c, "\n") {
			s.WriteString(margen + l + "\x1b[0m\x1b[K\n")
		}
		fmt.Print(s.String())
		time.Sleep(time.Second / 15)
	}
	fmt.Print("\n" + strings.Repeat(" ", (cols-utf8.RuneCountInString(portafolio))/2))
	for _, ch := range portafolio {
		fmt.Print(string(ch))
		time.Sleep(45 * time.Millisecond)
	}
	time.Sleep(1200 * time.Millisecond)
}
