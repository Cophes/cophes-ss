package informe

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var (
	errTerminal      = errors.New("copia enviada a la terminal · si no se pega, usa e para guardarla")
	errRutaNoAbrible = errors.New("esa ruta no se puede abrir desde aquí")
)

// copiar usa el portapapeles del escritorio o, si no hay programa para ello, el de la terminal.
func copiar(s string) error {
	for _, orden := range [][]string{{"wl-copy", "-t", "text/plain"}, {"xclip", "-selection", "clipboard"}, {"xsel", "-ib"}} {
		if copiarCon(s, orden) == nil {
			return nil
		}
	}
	if _, err := os.Stdout.WriteString("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(s)) + "\a"); err != nil {
		return err
	}
	return errTerminal
}

func copiarCon(s string, orden []string) error {
	ctx, fin := context.WithTimeout(context.Background(), 2*time.Second)
	defer fin()
	cmd := exec.CommandContext(ctx, orden[0], orden[1:]...)
	cmd.Stdin = strings.NewReader(s)
	return cmd.Run()
}

// abrirCarpeta abre la carpeta del archivo en el gestor de archivos.
func abrirCarpeta(ruta string) error {
	if !filepath.IsAbs(ruta) {
		return errRutaNoAbrible
	}
	cmd := exec.Command("xdg-open", carpetaExistente(ruta))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
