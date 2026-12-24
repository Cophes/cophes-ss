package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"strings"
	"time"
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

type introLayout struct {
	cols, rows   int
	logoX, logoY int
	logoW, logoH int
	linkY        int
	linkLines    []string
	compact      bool
}

// layoutIntro: ajusta la animación y el enlace al tamaño visible.
func layoutIntro(cols, rows, ancho, alto int) (introLayout, bool) {
	if cols < 8 || rows < 1 || ancho < 1 || alto < 1 {
		return introLayout{}, false
	}

	anchoUtil := cols - 2
	lineasURL := envolverIntro(portafolio, anchoUtil)
	if len(lineasURL) == 0 {
		return introLayout{}, false
	}

	separacion := 1
	altoLogo := rows - len(lineasURL) - separacion
	if altoLogo < 1 {
		separacion = 0
		altoLogo = rows - len(lineasURL)
	}
	if altoLogo < 1 {
		return introLayout{}, false
	}

	logoW, logoH := ajustarIntro(ancho, alto, min(ancho, anchoUtil), min(alto, altoLogo))
	compacta := logoW < 30 || logoH < 7
	if compacta {
		if anchoUtil >= 7 && altoLogo >= 2 {
			logoW, logoH = 7, 2
		} else {
			logoW, logoH = 6, 1
		}
	}

	bloqueH := logoH + separacion + len(lineasURL)
	if bloqueH > rows {
		separacion = 0
		bloqueH = logoH + len(lineasURL)
	}
	if bloqueH > rows {
		return introLayout{}, false
	}

	top := (rows - bloqueH) / 2
	return introLayout{
		cols:      cols,
		rows:      rows,
		logoX:     (cols - logoW) / 2,
		logoY:     top,
		logoW:     logoW,
		logoH:     logoH,
		linkY:     top + logoH + separacion,
		linkLines: lineasURL,
		compact:   compacta,
	}, true
}

// ajustarIntro: conserva la proporción del cuadro dentro de sus límites.
func ajustarIntro(ancho, alto, maxAncho, maxAlto int) (int, int) {
	if ancho < 1 || alto < 1 || maxAncho < 1 || maxAlto < 1 {
		return 0, 0
	}
	if maxAncho*alto <= maxAlto*ancho {
		w := maxAncho
		h := (w*alto + ancho/2) / ancho
		if h < 1 {
			h = 1
		}
		return w, h
	}
	h := maxAlto
	w := (h*ancho + alto/2) / alto
	if w < 1 {
		w = 1
	}
	return w, h
}

// envolverIntro: divide el enlace en límites legibles sin perder caracteres.
func envolverIntro(texto string, ancho int) []string {
	if ancho < 1 {
		return nil
	}
	r := []rune(texto)
	var lineas []string
	for len(r) > 0 {
		n := min(ancho, len(r))
		if n < len(r) {
			corte := 0
			for i := 1; i <= n; i++ {
				if r[i-1] == '/' || r[i-1] == '.' {
					corte = i
				}
			}
			if corte >= max(1, n/2) {
				n = corte
			}
		}
		lineas = append(lineas, string(r[:n]))
		r = r[n:]
	}
	return lineas
}

type introCelda struct {
	caracter byte
	estilo   string
}

// leerCuadroIntro: separa caracteres y colores ANSI del cuadro.
func leerCuadroIntro(cuadro string, ancho, alto int) [][]introCelda {
	matriz := make([][]introCelda, alto)
	lineas := strings.Split(cuadro, "\n")
	for y := range matriz {
		matriz[y] = make([]introCelda, ancho)
		for x := range matriz[y] {
			matriz[y][x] = introCelda{caracter: ' '}
		}
		if y >= len(lineas) {
			continue
		}

		linea := lineas[y]
		estilo := ""
		for i, x := 0, 0; i < len(linea) && x < ancho; {
			if linea[i] == '\x1b' && i+1 < len(linea) && linea[i+1] == '[' {
				if fin := strings.IndexByte(linea[i+2:], 'm'); fin >= 0 {
					fin += i + 3
					estilo = linea[i:fin]
					i = fin
					continue
				}
			}
			if linea[i] == '\r' {
				i++
				continue
			}
			matriz[y][x] = introCelda{caracter: linea[i], estilo: estilo}
			i++
			x++
		}
	}
	return matriz
}

// dibujarIntro: posiciona el cuadro y el enlace con coordenadas absolutas.
func dibujarIntro(cuadro string, indice, escritos, ancho, alto int, l introLayout) string {
	var b strings.Builder
	if l.compact {
		dibujarLogoCompacto(&b, indice, l)
	} else {
		celdas := leerCuadroIntro(cuadro, ancho, alto)
		for y := 0; y < l.logoH; y++ {
			fmt.Fprintf(&b, "\x1b[%d;%dH", l.logoY+y+1, l.logoX+1)
			sy := y * alto / l.logoH
			estilo := ""
			for x := 0; x < l.logoW; x++ {
				sx := x * ancho / l.logoW
				celda := celdas[sy][sx]
				if celda.estilo != estilo {
					if celda.estilo == "" {
						b.WriteString("\x1b[0m")
					} else {
						b.WriteString(celda.estilo)
					}
					estilo = celda.estilo
				}
				b.WriteByte(celda.caracter)
			}
			b.WriteString("\x1b[0m\x1b[K")
		}
	}

	restantes := []rune(portafolio)
	escritos = max(0, min(escritos, len(restantes)))
	for i, linea := range l.linkLines {
		visible := min(escritos, len([]rune(linea)))
		texto := string([]rune(linea)[:visible])
		x := (l.cols - len([]rune(linea))) / 2
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[38;5;108m%s\x1b[0m\x1b[K", l.linkY+i+1, x+1, texto)
		escritos -= visible
	}
	return b.String()
}

// dibujarLogoCompacto: marca legible con una sombra breve.
func dibujarLogoCompacto(b *strings.Builder, indice int, l introLayout) {
	marca := "Cophes"
	x := (l.cols - l.logoW) / 2
	fmt.Fprintf(b, "\x1b[%d;%dH", l.logoY+1, x+1)
	for i, c := range marca {
		color := 250
		if i == indice%len(marca) {
			color = 108
		}
		fmt.Fprintf(b, "\x1b[38;5;%dm%c", color, c)
	}
	b.WriteString("\x1b[0m\x1b[K")
	if l.logoH > 1 {
		fmt.Fprintf(b, "\x1b[%d;%dH\x1b[38;5;245m \\____/\x1b[0m\x1b[K", l.logoY+2, x+1)
	}
}

// intro: Cophes en 3D y el link del portafolio, centrados en la consola.
func intro() {
	ancho, alto, cuadros, err := cuadrosIntro()
	cols, filas := dimensiones()
	if err != nil || len(cuadros) == 0 || cols < 1 || filas < 1 {
		return
	}
	if _, ok := layoutIntro(cols, filas, ancho, alto); !ok {
		return
	}

	fmt.Print("\x1b[?25l\x1b[2J")
	defer fmt.Print("\x1b[0m\x1b[2J\x1b[H\x1b[?25h")

	ultimoAncho, ultimasFilas := cols, filas
	dibujar := func(cuadro string, indice, escritos int) {
		colsActuales, filasActuales := dimensiones()
		if colsActuales < 1 || filasActuales < 1 {
			return
		}
		if colsActuales != ultimoAncho || filasActuales != ultimasFilas {
			fmt.Print("\x1b[2J")
			ultimoAncho, ultimasFilas = colsActuales, filasActuales
		}
		l, ok := layoutIntro(colsActuales, filasActuales, ancho, alto)
		if !ok {
			fmt.Print("\x1b[2J")
			return
		}
		fmt.Print(dibujarIntro(cuadro, indice, escritos, ancho, alto, l))
	}

	for i, cuadro := range cuadros {
		dibujar(cuadro, i, 0)
		time.Sleep(time.Second / 15)
	}

	final := cuadros[len(cuadros)-1]
	for escritos := 1; escritos <= len(portafolio); escritos++ {
		dibujar(final, len(cuadros)-1, escritos)
		time.Sleep(22 * time.Millisecond)
	}

	limite := time.Now().Add(350 * time.Millisecond)
	for espera := time.Until(limite); espera > 0; espera = time.Until(limite) {
		dibujar(final, len(cuadros)-1, len(portafolio))
		time.Sleep(min(50*time.Millisecond, espera))
	}
}
