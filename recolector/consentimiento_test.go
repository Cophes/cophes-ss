package main

import (
	"bufio"
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestAvisosConsola(t *testing.T) {
	for _, sistema := range []string{"Windows", "Linux"} {
		for _, registro := range []bool{false, true} {
			for _, color := range []bool{false, true} {
				for _, cols := range []int{40, 60, 80, 100, 120} {
					inicio := pantallaConsentimiento(sistema, registro, cols, 24, color)
					memoria := avisoMemoria([]uint32{123, 456}, cols, color)
					for _, texto := range []string{inicio, memoria} {
						for _, linea := range strings.Split(texto, "\n") {
							if ansi.StringWidth(linea) >= cols || !color && strings.Contains(linea, "\x1b") {
								t.Fatalf("ancho %d, línea %q", cols, linea)
							}
						}
					}
					if cols < 60 {
						continue
					}
					if strings.Count(inicio, "\n") >= 24 || !strings.Contains(inicio, repositorio) ||
						!strings.Contains(inicio, "N + Enter") || strings.Contains(inicio, "R + Enter") == registro ||
						strings.Contains(inicio, "DNS") != (sistema == "Windows") ||
						strings.Contains(inicio, "sudo") != (sistema == "Linux") {
						t.Fatal(inicio)
					}
					if !strings.Contains(memoria, "PID 123, 456") || !strings.Contains(memoria, "S + Enter") {
						t.Fatal(memoria)
					}
				}
			}
		}
	}
}

func TestPermisosSeparados(t *testing.T) {
	for _, caso := range []struct {
		entrada                    string
		general, registro, memoria bool
	}{
		{"\n", true, false, false}, {"R\r\n", true, true, false},
		{"s\n", false, false, true}, {" S \r\n", false, false, true},
		{"n\n", false, false, false}, {"si\n", false, false, false},
		{"", false, false, false}, {"s", false, false, false},
	} {
		lector := func() *bufio.Reader { return bufio.NewReader(strings.NewReader(caso.entrada)) }
		ok, extra := consentimiento(lector().ReadString('\n'))
		if ok != caso.general || extra != caso.registro || autorizaMemoria(lector()) != caso.memoria {
			t.Fatalf("respuesta %q", caso.entrada)
		}
	}
	if ok, _ := consentimiento("r", io.EOF); ok || pedirMemoria(nil) {
		t.Fatal("permiso sin confirmación")
	}
}
