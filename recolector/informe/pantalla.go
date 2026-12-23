package informe

import (
	"fmt"
	"os"
	"strings"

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
	vistas      = []string{"hallazgos", "archivos y avisos", "línea de tiempo", "datos"}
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
}

// Mostrar abre la pantalla de resultados hasta que el usuario pulsa q.
func Mostrar(r *Resultado, rutaJSON string) error {
	_, err := tea.NewProgram(&pantalla{r: r, rutaJSON: rutaJSON}, tea.WithAltScreen()).Run()
	return err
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
	case tea.KeyMsg:
		p.aviso = ""
		switch m.String() {
		case "q", "ctrl+c":
			return p, tea.Quit
		case "esc", "backspace":
			p.detalle, p.desp = false, 0
		case "tab", "right":
			p.vista, p.detalle, p.desp = (p.vista+1)%len(vistas), false, 0
		case "shift+tab", "left":
			p.vista, p.detalle, p.desp = (p.vista+len(vistas)-1)%len(vistas), false, 0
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
		case "e":
			p.exportar()
		}
	}
	return p, nil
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
			menu.WriteString(estTenue.Render(" · "))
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

	lineas, desde := p.cuerpo(), p.desp
	h := p.altoCuerpo()
	if p.vista == 0 && !p.detalle {
		desde = max(0, p.sel+p.primeraFila()+2-h)
	}
	for i := 0; i < h; i++ {
		if desde+i < len(lineas) {
			b.WriteString(p.corta(lineas[desde+i]))
		}
		b.WriteString("\n")
	}

	pie := "↑↓ mover · enter detalle · tab vista · e exportar · q salir"
	switch {
	case p.detalle:
		pie = "↑↓ desplazar · esc volver · tab vista · e exportar · q salir"
	case p.vista != 0:
		pie = "↑↓ desplazar · tab vista · e exportar · q salir"
	}
	if p.aviso != "" {
		pie = p.aviso
	}
	b.WriteString("\n" + p.corta(estTenue.Render(pie)))
	return b.String()
}

func (p *pantalla) corta(s string) string {
	return lipgloss.NewStyle().MaxWidth(max(20, p.ancho)).Render(s)
}

// cuerpo: las filas de la vista actual, ya con color.
func (p *pantalla) cuerpo() []string {
	r := p.r
	var l []string
	switch {
	case p.vista == 0 && p.detalle:
		h := r.Hallazgos[p.sel]
		l = append(l, color(h.Nivel).Render("PRIORIDAD "+h.Nivel))
		l = append(l, partir(estNegrita.Render(h.Titulo), max(20, p.ancho))...)
		l = append(l, "")
		ancho := max(10, p.ancho-12)
		for _, d := range r.Detalle(h) {
			for i, x := range strings.Split(lipgloss.NewStyle().Width(ancho).Render(d[1]), "\n") {
				et := ""
				if i == 0 {
					et = d[0]
				}
				l = append(l, estNegrita.Render(pad(et, 10))+"  "+x)
			}
		}
	case p.vista == 0:
		l = append(l, partir(estatusResultado(r).Render("RESULTADO · "+r.TituloVeredicto()), max(20, p.ancho))...)
		l = append(l, "")
		if len(r.Archivos) > 0 {
			l = append(l, estTenue.Render(fmt.Sprintf("ARCHIVOS: %d · ver «archivos y avisos»", len(r.Archivos))))
		}
		if len(r.Hallazgos) == 0 {
			l = append(l, estTenue.Render("No se registraron hallazgos en las secciones disponibles."))
		}
		for i, h := range r.Hallazgos {
			fila := fmt.Sprintf("%s %s  %s", map[bool]string{true: "›", false: " "}[i == p.sel], color(h.Nivel).Render(pad(h.Nivel, 5)), h.Titulo)
			if i == p.sel {
				fila = estNegrita.Render(fila)
			}
			l = append(l, fila)
		}
	case p.vista == 1:
		l = append(l, bloqueArchivos(r, p.ancho)...)
		if len(r.NoComprobado) > 0 {
			if len(r.Archivos) > 0 {
				l = append(l, "")
			}
			l = append(l, estNegrita.Render("AVISOS"))
			for _, n := range r.NoComprobado {
				l = append(l, partir(estAmarillo.Render("  "+n), max(20, p.ancho))...)
			}
		}
		if len(r.Archivos) == 0 && len(r.NoComprobado) == 0 {
			l = append(l, estTenue.Render("No hay archivos asociados ni avisos."))
		}
	case p.vista == 2:
		for _, e := range r.Linea {
			t := e.Texto
			if e.Texto == "SS iniciada" {
				t = estNegrita.Render(t)
			}
			l = append(l, fmt.Sprintf("%14s  %s  %s", horaDia(e.Hora, r.Inicio), color(e.Nivel).Render(pad(e.Nivel, 5)), color(e.Nivel).Render(t)))
		}
	default:
		for _, s := range r.Datos {
			est := estTenue
			if s.Estado != "ok" {
				est = estAmarillo
			}
			l = append(l, estNegrita.Render(s.Seccion)+"  "+est.Render(estadoLectura(s.Estado))+estTenue.Render(fmt.Sprintf("  %.1f s", float64(s.Ms)/1000)))
			for _, x := range s.Lineas {
				if lipgloss.Width(x)+2 > p.ancho {
					l = append(l, partir("  "+x, max(20, p.ancho-1))...)
				} else {
					l = append(l, "  "+x)
				}
			}
			l = append(l, "")
		}
	}
	return l
}

// bloqueArchivos: resumen de archivo, motivo y ruta.
func bloqueArchivos(r *Resultado, anchoPantalla int) []string {
	if len(r.Archivos) == 0 {
		return nil
	}
	l := []string{estNegrita.Render("ARCHIVOS · prioridad de revisión")}
	for _, x := range r.Archivos {
		tipo, nombre, motivo := x.camposArchivo()
		ancho := max(20, anchoPantalla-2)
		encabezado := fmt.Sprintf("  %s  %s · %s", color(x.Nivel).Render(pad(x.Nivel, 5)), estNegrita.Render(tipo), estNegrita.Render(nombre))
		l = append(l, partir(encabezado, ancho)...)
		if motivo != "" {
			l = append(l, partir(estTenue.Render("    Motivo: ")+motivo, ancho)...)
		}
		l = append(l, partir(estTenue.Render("    Ruta: ")+x.Ruta+estTenue.Render(x.Nota()), ancho)...)
		l = append(l, "")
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

// primeraFila: linea del cuerpo donde empieza la lista de hallazgos.
func (p *pantalla) primeraFila() int {
	filas := len(partir(estatusResultado(p.r).Render("RESULTADO · "+p.r.TituloVeredicto()), max(20, p.ancho))) + 1
	if len(p.r.Archivos) > 0 {
		filas++
	}
	return filas
}

func pad(s string, n int) string {
	if w := lipgloss.Width(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}
