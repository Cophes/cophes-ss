package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestLayoutIntroCabeEnTerminalesSinteticas(t *testing.T) {
	ancho, alto, _, err := cuadrosIntro()
	if err != nil {
		t.Fatal(err)
	}
	pruebas := []struct {
		cols, rows int
		compacta   bool
	}{
		{120, 32, false},
		{80, 24, false},
		{60, 18, false},
		{40, 12, false},
		{24, 8, true},
		{10, 6, true},
		{8, 6, true},
	}

	for _, prueba := range pruebas {
		l, ok := layoutIntro(prueba.cols, prueba.rows, ancho, alto)
		if !ok {
			t.Fatalf("layoutIntro(%d, %d) no cabe", prueba.cols, prueba.rows)
		}
		if l.compact != prueba.compacta {
			t.Fatalf("layoutIntro(%d, %d).compact = %t", prueba.cols, prueba.rows, l.compact)
		}
		if l.logoX < 1 || l.logoX+l.logoW > prueba.cols-1 {
			t.Fatalf("logo fuera de columnas en %dx%d: x=%d ancho=%d", prueba.cols, prueba.rows, l.logoX, l.logoW)
		}
		if l.logoY < 0 || l.logoY+l.logoH > prueba.rows || l.linkY+len(l.linkLines) > prueba.rows {
			t.Fatalf("bloque fuera de filas en %dx%d: %+v", prueba.cols, prueba.rows, l)
		}
		for _, linea := range l.linkLines {
			if len([]rune(linea)) > prueba.cols-2 {
				t.Fatalf("enlace recortado en %dx%d: %q", prueba.cols, prueba.rows, linea)
			}
		}
		if got := strings.Join(l.linkLines, ""); got != portafolio {
			t.Fatalf("enlace alterado en %dx%d: %q", prueba.cols, prueba.rows, got)
		}
	}
}

func TestLayoutIntroOmiteTerminalSinEspacio(t *testing.T) {
	ancho, alto, _, err := cuadrosIntro()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := layoutIntro(8, 5, ancho, alto); ok {
		t.Fatal("se dibujó un bloque que no cabe en 8x5")
	}
}

func TestDibujarIntroUsaCoordenadasAbsolutas(t *testing.T) {
	ancho, alto, cuadros, err := cuadrosIntro()
	if err != nil || len(cuadros) == 0 {
		t.Fatalf("cuadrosIntro: %v", err)
	}
	l, ok := layoutIntro(80, 24, ancho, alto)
	if !ok {
		t.Fatal("layout de 80x24 no disponible")
	}
	salida := dibujarIntro(cuadros[len(cuadros)-1], 26, len(portafolio), ancho, alto, l)
	if strings.ContainsAny(salida, "\r\n") {
		t.Fatal("la salida contiene saltos de línea")
	}
	if !strings.Contains(salida, portafolio) {
		t.Fatal("no aparece el enlace completo")
	}

	posiciones := regexp.MustCompile(`\x1b\[(\d+);(\d+)H`).FindAllStringSubmatch(salida, -1)
	if len(posiciones) == 0 {
		t.Fatal("no hay posiciones ANSI absolutas")
	}
	for _, p := range posiciones {
		var fila, columna int
		if _, err := fmt.Sscanf(p[1]+" "+p[2], "%d %d", &fila, &columna); err != nil {
			t.Fatal(err)
		}
		if fila < 1 || fila > l.rows || columna < 1 || columna >= l.cols {
			t.Fatalf("posición ANSI fuera de 80x24: fila=%d columna=%d", fila, columna)
		}
	}
}

func TestDibujarIntroCompactaMarcaUnaVez(t *testing.T) {
	ancho, alto, cuadros, err := cuadrosIntro()
	if err != nil || len(cuadros) == 0 {
		t.Fatalf("cuadrosIntro: %v", err)
	}
	l, ok := layoutIntro(24, 8, ancho, alto)
	if !ok || !l.compact {
		t.Fatal("layout compacto de 24x8 no disponible")
	}
	salida := dibujarIntro(cuadros[len(cuadros)-1], 26, len(portafolio), ancho, alto, l)
	if strings.ContainsAny(salida, "\r\n") {
		t.Fatal("la salida compacta contiene saltos de línea")
	}
	if strings.Count(ansi.Strip(salida), "Cophes") != 1 || !strings.Contains(ansi.Strip(salida), "\\____/") {
		t.Fatal("la marca compacta perdió la profundidad o se repitió")
	}
	for _, linea := range l.linkLines {
		if !strings.Contains(salida, linea) {
			t.Fatalf("falta la línea del enlace %q", linea)
		}
	}
}
