package informe

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Pantalla de resultados: rojo ALTA, amarillo MEDIA.

var (
	estRojo     = lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Bold(true)
	estAmarillo = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	estVerde    = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	estTenue    = lipgloss.NewStyle().Faint(true)
	estNegrita  = lipgloss.NewStyle().Bold(true)
	estVista    = lipgloss.NewStyle().Bold(true).Underline(true)
	estRuta     = lipgloss.NewStyle().Underline(true)
	estBoton    = lipgloss.NewStyle().Foreground(lipgloss.Color("10")).Bold(true).Reverse(true)
	vistas      = []string{"hallazgos", "archivos y avisos", "línea de tiempo", "datos"}
)

const (
	filaMenu   = 6
	filaCuerpo = 8
	separador  = " · "
	boton      = " COPIAR INFORME "
)

func color(nivel string) lipgloss.Style {
	switch nivel {
	case "ALTA":
		return estRojo
	case "MEDIA":
		return estAmarillo
	}
	return lipgloss.NewStyle()
}

type pantalla struct {
	r           *Resultado
	rutaJSON    string
	vista       int // 0 hallazgos, 1 archivos y avisos, 2 linea de tiempo, 3 datos
	sel         int
	desp        int
	detalle     bool
	ancho, alto int
	aviso       string
	paraPegar   func() string
	copiar      func(string) error
	abrir       func(string) error
}

// fila: línea visible, el dato que copia, la ruta que abre y el hallazgo que muestra (desde 1).
type fila struct {
	texto, copia, ruta string
	hallazgo           int
}

func filas(textos []string, copia, ruta string) []fila {
	l := make([]fila, len(textos))
	for i, t := range textos {
		l[i] = fila{texto: t, copia: copia, ruta: ruta}
	}
	return l
}

// Mostrar abre la pantalla de resultados hasta que el usuario pulsa q.
func Mostrar(r *Resultado, datos []byte, firmas *Firmas, rutaJSON string) error {
	p := &pantalla{r: r, rutaJSON: rutaJSON, copiar: copiar, abrir: abrirCarpeta,
		paraPegar: func() string { return textoParaPegar(r, datos, firmas) }}
	_, err := tea.NewProgram(p, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
	return err
}

// textoParaPegar: el informe con los datos resumidos, los ID de mods y el registro técnico sin la lista de JAR.
func textoParaPegar(r *Resultado, datos []byte, firmas *Firmas) string {
	t := texto(r, 30) + "\nREGISTRO TÉCNICO · resumen sin inventario de JAR\n"
	var s registroSalida
	b, err := Registro(datos, firmas)
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err != nil {
		return t + "no disponible: " + err.Error() + "\n"
	}
	var ids []string
	for _, j := range s.Observaciones.Jars {
		if j.Contenedor == "" {
			for _, m := range j.Mods {
				ids = append(ids, m.ID)
			}
		}
	}
	slices.Sort(ids)
	if n := len(s.Observaciones.Jars); n > 0 {
		s.Cobertura.Truncado = true
		s.Cobertura.Omitidos.Jars += n
	}
	s.Observaciones.Jars = nil
	b, _ = json.Marshal(s)
	return t + "Otros mods de JAR principales (sin los identificados por firmas): " + strings.Join(slices.Compact(ids), ", ") + "\n" + string(b) + "\n"
}

// EsConsola: la salida es una consola interactiva (no un archivo ni una tuberia).
func EsConsola() bool {
	st, err := os.Stdout.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func (p *pantalla) Init() tea.Cmd { return nil }

func (p *pantalla) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		p.ancho, p.alto = m.Width, m.Height
	case tea.MouseMsg:
		switch {
		case m.Button == tea.MouseButtonWheelUp:
			p.mover(-3)
		case m.Button == tea.MouseButtonWheelDown:
			p.mover(3)
		case m.Action == tea.MouseActionPress:
			p.clic(m.X, m.Y, m.Button)
		}
	case tea.KeyMsg:
		p.aviso = ""
		switch m.String() {
		case "q", "ctrl+c":
			return p, tea.Quit
		case "esc", "backspace":
			p.detalle, p.desp = false, 0
		case "tab", "right":
			p.ver((p.vista + 1) % len(vistas))
		case "shift+tab", "left":
			p.ver((p.vista + len(vistas) - 1) % len(vistas))
		case "up", "k":
			p.mover(-1)
		case "down", "j":
			p.mover(1)
		case "pgup":
			p.mover(-p.altoCuerpo())
		case "pgdown", " ":
			p.mover(p.altoCuerpo())
		case "enter":
			if p.vista == 0 && !p.detalle && len(p.r.Hallazgos) > 0 {
				p.detalle, p.desp = true, 0
			}
		case "c":
			p.copiarInforme()
		case "e":
			p.exportar()
		}
	}
	return p, nil
}

func (p *pantalla) ver(vista int) { p.vista, p.detalle, p.desp = vista, false, 0 }

// clic: izquierdo elige vista o hallazgo y copia el dato; derecho abre la carpeta de la ruta.
func (p *pantalla) clic(x, y int, b tea.MouseButton) {
	p.aviso = ""
	h := p.altoCuerpo()
	y += max(0, h+10-p.alto) // filas de arriba que no caben en la consola
	izquierdo := b == tea.MouseButtonLeft
	switch {
	case izquierdo && y == filaMenu && lipgloss.Width(strings.Join(vistas, separador)) <= p.ancho:
		for i, v := range vistas {
			w := lipgloss.Width(v)
			if x >= 0 && x < w {
				p.ver(i)
				return
			}
			x -= w + lipgloss.Width(separador)
		}
	case izquierdo && y == filaCuerpo+h && x < lipgloss.Width(boton):
		p.copiarInforme()
	case y >= filaCuerpo && y < filaCuerpo+h:
		lineas := p.cuerpo()
		i := p.desde(lineas) + y - filaCuerpo
		if i >= len(lineas) {
			return
		}
		f := lineas[i]
		switch {
		case izquierdo && f.hallazgo > 0:
			p.sel, p.detalle, p.desp = f.hallazgo-1, true, 0
		case izquierdo && f.copia != "":
			dato := sinControl(f.copia, "")
			p.avisar(p.copiar(dato), "copiado: "+dato)
		case b == tea.MouseButtonRight && f.ruta != "":
			p.avisar(p.abrir(f.ruta), "carpeta abierta: "+f.ruta)
		}
	}
}

func (p *pantalla) copiarInforme() {
	p.avisar(p.copiar(sinControl(p.paraPegar(), "\n")), "informe copiado · ya se puede pegar")
}

func (p *pantalla) avisar(err error, bien string) {
	p.aviso = estVerde.Render(bien)
	if err != nil {
		p.aviso = estAmarillo.Render(err.Error())
	}
}

// sinControl cambia por espacios los caracteres de control, salvo los indicados.
func sinControl(s, salvo string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !strings.ContainsRune(salvo, r) {
			return ' '
		}
		return r
	}, s)
}

// carpetaExistente: la carpeta más cercana a la ruta que sigue en el disco.
func carpetaExistente(ruta string) string {
	for {
		if st, err := os.Stat(ruta); err == nil && st.IsDir() {
			return ruta
		}
		arriba := filepath.Dir(ruta)
		if arriba == ruta {
			return ""
		}
		ruta = arriba
	}
}

func (p *pantalla) mover(n int) {
	if p.vista == 0 && !p.detalle {
		p.sel = max(0, min(len(p.r.Hallazgos)-1, p.sel+n))
		return
	}
	p.desp = max(0, min(len(p.cuerpo())-p.altoCuerpo(), p.desp+n))
}

func (p *pantalla) exportar() {
	ruta := strings.TrimSuffix(strings.TrimSuffix(p.rutaJSON, ".gz"), ".json") + ".txt"
	f, err := os.OpenFile(ruta, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		_, err = f.WriteString(Texto(p.r))
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			os.Remove(ruta)
		}
	}
	if err != nil {
		p.aviso = estRojo.Render("no se pudo guardar el informe: " + err.Error())
		return
	}
	p.aviso = estVerde.Render("informe guardado en " + ruta)
}

// altoCuerpo: filas libres entre la cabecera y el pie.
func (p *pantalla) altoCuerpo() int { return max(3, p.alto-10) }

// desde: primera línea visible del cuerpo.
func (p *pantalla) desde(lineas []fila) int {
	if p.vista == 0 && !p.detalle {
		for i, f := range lineas {
			if f.hallazgo == p.sel+1 {
				return max(0, i+2-p.altoCuerpo())
			}
		}
	}
	return p.desp
}

func (p *pantalla) View() string {
	var b strings.Builder
	cab := p.r.Cabecera()
	b.WriteString(p.corta(estTenue.Render(cab[0])) + "\n" + p.corta(cab[1]) + "\n")
	b.WriteString(p.corta(estTenue.Render(resumenCobertura(p.r))) + "\n")
	for _, s := range strings.Split(textoPrioridad, "\n") {
		b.WriteString(p.corta(estTenue.Render(s)) + "\n")
	}
	b.WriteString("\n")
	var menu strings.Builder
	for i, v := range vistas {
		if i > 0 {
			menu.WriteString(estTenue.Render(separador))
		}
		if i == p.vista {
			menu.WriteString(estVista.Render(v))
		} else {
			menu.WriteString(estTenue.Render(v))
		}
	}
	if lipgloss.Width(menu.String()) > p.ancho {
		b.WriteString(p.corta(fmt.Sprintf("%d/%d · %s", p.vista+1, len(vistas), vistas[p.vista])))
	} else {
		b.WriteString(menu.String())
	}
	b.WriteString("\n\n")

	lineas := p.cuerpo()
	desde := p.desde(lineas)
	for i := 0; i < p.altoCuerpo(); i++ {
		if desde+i < len(lineas) {
			b.WriteString(p.corta(lineas[desde+i].texto))
		}
		b.WriteString("\n")
	}

	pie := "clic detalle · ↑↓ mover · tab vista · e guardar txt · q salir"
	switch {
	case p.detalle:
		pie = "clic copia · clic derecho abre carpeta · esc volver · e guardar txt · q salir"
	case p.vista == 1:
		pie = "clic copia · clic derecho abre carpeta · tab vista · e guardar txt · q salir"
	case p.vista != 0:
		pie = "clic copia · ↑↓ desplazar · tab vista · e guardar txt · q salir"
	}
	if p.aviso != "" {
		pie = p.aviso
	}
	b.WriteString(p.corta(estBoton.Render(boton)+estTenue.Render("  clic aquí o tecla c")) + "\n")
	b.WriteString(p.corta(estTenue.Render(pie)))
	return b.String()
}

func (p *pantalla) corta(s string) string {
	return lipgloss.NewStyle().MaxWidth(max(20, p.ancho)).Render(s)
}

// cuerpo: las filas de la vista actual, ya con color.
func (p *pantalla) cuerpo() []fila {
	r := p.r
	var l []fila
	switch {
	case p.vista == 0 && p.detalle:
		h := r.Hallazgos[p.sel]
		l = append(l, fila{texto: color(h.Nivel).Render("PRIORIDAD " + h.Nivel)})
		l = append(l, filas(partir(estNegrita.Render(h.Titulo), max(20, p.ancho)), h.Titulo, "")...)
		l = append(l, fila{})
		ancho := max(10, p.ancho-12)
		for _, d := range r.Detalle(h) {
			valor, copia := d[1], d[1]
			if d[2] != "" {
				valor, copia = strings.Replace(d[1], d[2], estRuta.Render(d[2]), 1), d[2]
			}
			for i, x := range partir(valor, ancho) {
				et := ""
				if i == 0 {
					et = d[0]
				}
				l = append(l, fila{texto: estNegrita.Render(pad(et, 10)) + "  " + x, copia: copia, ruta: d[2]})
			}
		}
	case p.vista == 0:
		l = append(l, filas(partir(estatusResultado(r).Render("RESULTADO · "+r.TituloVeredicto()), max(20, p.ancho)), "", "")...)
		for _, b := range r.Datos {
			if b.Seccion == "JARS" {
				for _, linea := range b.Lineas {
					if strings.HasPrefix(linea, "Perfil · ") {
						l = append(l, filas(partir(estTenue.Render(linea), max(20, p.ancho)), "", "")...)
						break
					}
				}
			}
		}
		l = append(l, fila{})
		if len(r.Archivos) > 0 {
			l = append(l, fila{texto: estTenue.Render(fmt.Sprintf("ARCHIVOS: %d · ver «archivos y avisos»", len(r.Archivos)))})
		}
		if len(r.Hallazgos) == 0 {
			l = append(l, fila{texto: estTenue.Render("No se registraron hallazgos en las secciones disponibles.")})
		}
		for i, h := range r.Hallazgos {
			t := fmt.Sprintf("%s %s  %s", map[bool]string{true: "›", false: " "}[i == p.sel], color(h.Nivel).Render(pad(h.Nivel, 5)), h.Titulo)
			if i == p.sel {
				t = estNegrita.Render(t)
			}
			if h.Cliente != "" && (h.Seccion == "JAVAW" || h.Seccion == "MEMORIA") && lipgloss.Width(t) > p.ancho {
				for _, linea := range partir(t, max(20, p.ancho)) {
					l = append(l, fila{texto: linea, hallazgo: i + 1})
				}
			} else {
				l = append(l, fila{texto: t, hallazgo: i + 1})
			}
		}
	case p.vista == 1:
		l = append(l, bloqueArchivos(r, p.ancho)...)
		if len(r.NoComprobado) > 0 {
			if len(r.Archivos) > 0 {
				l = append(l, fila{})
			}
			l = append(l, fila{texto: estNegrita.Render("AVISOS")})
			for _, n := range r.NoComprobado {
				l = append(l, filas(partir(estAmarillo.Render("  "+n), max(20, p.ancho)), n, "")...)
			}
		}
		if len(r.Archivos) == 0 && len(r.NoComprobado) == 0 {
			l = append(l, fila{texto: estTenue.Render("No hay archivos asociados ni avisos.")})
		}
	case p.vista == 2:
		for _, e := range r.Linea {
			t := e.Texto
			if e.Texto == "SS iniciada" {
				t = estNegrita.Render(t)
			}
			l = append(l, fila{texto: fmt.Sprintf("%14s  %s  %s", horaDia(e.Hora, r.Inicio), color(e.Nivel).Render(pad(e.Nivel, 5)), color(e.Nivel).Render(t)),
				copia: horaDia(e.Hora, r.Inicio) + "  " + e.Texto})
		}
	default:
		for _, s := range r.Datos {
			est := estTenue
			if s.Estado != "ok" {
				est = estAmarillo
			}
			l = append(l, fila{texto: estNegrita.Render(s.Seccion) + "  " + est.Render(estadoLectura(s.Estado)) + estTenue.Render(fmt.Sprintf("  %.1f s", float64(s.Ms)/1000))})
			for _, x := range s.Lineas {
				if strings.HasPrefix(x, prefijoSHA) {
					continue
				}
				if lipgloss.Width(x)+2 > p.ancho {
					l = append(l, filas(partir("  "+x, max(20, p.ancho-1)), x, "")...)
				} else {
					l = append(l, fila{texto: "  " + x, copia: x})
				}
			}
			l = append(l, fila{})
		}
	}
	return l
}

// bloqueArchivos: resumen de archivo, motivo y ruta.
func bloqueArchivos(r *Resultado, anchoPantalla int) []fila {
	if len(r.Archivos) == 0 {
		return nil
	}
	l := []fila{{texto: estNegrita.Render("ARCHIVOS · prioridad de revisión")}}
	for _, x := range r.Archivos {
		tipo, nombre, motivo := x.camposArchivo()
		ancho := max(20, anchoPantalla-2)
		encabezado := fmt.Sprintf("  %s  %s · %s", color(x.Nivel).Render(pad(x.Nivel, 5)), estNegrita.Render(tipo), estNegrita.Render(nombre))
		l = append(l, filas(partir(encabezado, ancho), x.Ruta, x.Ruta)...)
		if motivo != "" {
			l = append(l, filas(partir(estTenue.Render("    Motivo: ")+motivo, ancho), motivo, x.Ruta)...)
		}
		l = append(l, filas(partir(estTenue.Render("    Ruta: ")+estRuta.Render(x.Ruta)+estTenue.Render(x.Nota()), ancho), x.Ruta, x.Ruta)...)
		l = append(l, fila{})
	}
	return l
}

func estatusResultado(r *Resultado) lipgloss.Style {
	if r.Veredicto == "ANÁLISIS INCOMPLETO" {
		return estAmarillo.Bold(true)
	}
	return estNegrita
}

func partir(s string, ancho int) []string {
	return strings.Split(lipgloss.NewStyle().Width(ancho).Render(s), "\n")
}

func pad(s string, n int) string {
	if w := lipgloss.Width(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}
