package informe

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

const textoPrioridad = "ALTA · revisar primero    MEDIA · revisar con contexto\nLa prioridad por sí sola no demuestra uso en el servidor."

// Cabecera: las dos primeras lineas de la pantalla y del informe.
func (r *Resultado) Cabecera() []string {
	return []string{
		fmt.Sprintf("SS iniciada %s · %s · %s · arranque %s · v%s", hora(r.Inicio), r.Equipo, r.Sistema, horaDia(r.Arranque, r.Inicio), r.Version),
		"Minecraft: " + r.Juego,
	}
}

// TituloVeredicto: estado del análisis y coincidencias asociadas.
func (r *Resultado) TituloVeredicto() string {
	t := r.Veredicto
	if t == "SIN COINCIDENCIAS" {
		if r.memoriaClientes != "" {
			return t + " · memoria · " + r.memoriaClientes
		}
		return t + " · memoria · sin recuento de clientes"
	}
	if r.Cliente != "" {
		t += " · coincidencias: " + r.Cliente
	}
	return t
}

func resumenCobertura(r *Resultado) string {
	avisos := len(r.NoComprobado)
	completas := 0
	for _, b := range r.Datos {
		if b.Estado == "ok" {
			completas++
		}
	}
	etiqueta := "avisos"
	if avisos == 1 {
		etiqueta = "aviso"
	}
	resumen := fmt.Sprintf("COBERTURA · %d/%d secciones completas · %d %s", completas, len(r.Datos), avisos, etiqueta)
	if r.memoriaCobertura != "" {
		resumen += " · " + r.memoriaCobertura
	}
	if r.memoriaClientes != "" && r.Veredicto != "SIN COINCIDENCIAS" {
		if r.memoriaCobertura == "" {
			resumen += " · memoria"
		}
		resumen += " · " + r.memoriaClientes
	}
	return resumen
}

func estadoLectura(estado string) string {
	switch estado {
	case "ok":
		return "lectura ok"
	case "parcial":
		return "lectura parcial"
	case "sin_permiso":
		return "sin permiso"
	case "no_existe":
		return "no disponible"
	case "no_compatible":
		return "no compatible"
	case "error":
		return "error de lectura"
	default:
		return estado
	}
}

// reRutaEnTexto: la ruta de una frase como «mismo nombre en C:\x.jar (último 17:18)».
var reRutaEnTexto = regexp.MustCompile(` (?:desde|en|a) ((?:[A-Za-z]:\\|/).*?)(?: \([^()]*\))?$`)

// Detalle: etiqueta, valor y ruta (si es un archivo) de cada dato de un hallazgo.
func (r *Resultado) Detalle(h Hallazgo) [][3]string {
	var d [][3]string
	if h.Tipo != "" {
		d = append(d, [3]string{"Tipo", h.Tipo})
	}
	if h.Que != "" && h.Que != h.Titulo {
		d = append(d, [3]string{"Evidencia", h.Que})
	}
	if !h.Hora.IsZero() {
		d = append(d, [3]string{"Cuándo", fmt.Sprintf("%s · %s", horaDia(h.Hora, r.Inicio), AntesDe(h.Hora, r.Inicio))})
	}
	if h.Limite != "" {
		d = append(d, [3]string{"Límite", h.Limite})
	}
	otrasVistas := map[string]bool{}
	primeraOtra := true
	for i, x := range h.Rutas {
		et := map[bool]string{true: "Dónde"}[i == 0]
		ar := r.archivo(x)
		if ar == nil {
			d = append(d, [3]string{et, x, x})
			continue
		}
		d = append(d, [3]string{et, x + ar.Nota(), x})
		for _, otra := range ar.Otras {
			if otrasVistas[otra] {
				continue
			}
			otrasVistas[otra] = true
			etOtra := ""
			if primeraOtra {
				etOtra, primeraOtra = "Otras", false
			}
			var ruta string
			if m := reRutaEnTexto.FindStringSubmatch(otra); m != nil {
				ruta = m[1]
			}
			d = append(d, [3]string{etOtra, otra, ruta})
		}
	}
	for i, x := range h.Prueba {
		d = append(d, [3]string{map[bool]string{true: "Fuente"}[i == 0], x})
	}
	return d
}

func (r *Resultado) archivo(ruta string) *Archivo {
	for i := range r.Archivos {
		if r.Archivos[i].Ruta == ruta || r.Plataforma != "linux" && strings.EqualFold(r.Archivos[i].Ruta, ruta) {
			return &r.Archivos[i]
		}
	}
	return nil
}

// Nota: lo que acompana a la ruta en la lista de archivos.
func (x Archivo) Nota() string {
	if x.Estado != "" {
		return " · " + x.Estado
	}
	return ""
}

func (x Archivo) camposArchivo() (tipo, nombre, motivo string) {
	tipo = x.Tipo
	if tipo == "" {
		tipo = "Archivo"
	}
	nombre = base(x.Ruta)
	if nombre == "" {
		nombre = "sin nombre"
	}
	motivo = x.Motivo
	return tipo, nombre, motivo
}

// Texto: el informe completo en texto plano.
func Texto(r *Resultado) string { return texto(r, math.MaxInt) }

// texto limita las líneas de datos de cada sección.
func texto(r *Resultado, maxDatos int) string {
	var b strings.Builder
	p := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	for _, l := range r.Cabecera() {
		p("%s", l)
	}
	p("%s", resumenCobertura(r))
	p("RESULTADO: %s", r.TituloVeredicto())
	p("%s", textoPrioridad)
	for _, h := range r.Hallazgos {
		p("  %-5s  %s", h.Nivel, h.Titulo)
	}
	if len(r.Archivos) > 0 {
		p("\nARCHIVOS · prioridad de revisión")
		for _, x := range r.Archivos {
			tipo, nombre, motivo := x.camposArchivo()
			p("  %-5s  %s · %s", x.Nivel, tipo, nombre)
			if motivo != "" {
				p("    Motivo: %s", motivo)
			}
			p("    Ruta: %s%s", x.Ruta, x.Nota())
		}
	}
	if len(r.NoComprobado) > 0 {
		p("\nAVISOS")
		for _, n := range r.NoComprobado {
			p("  %s", n)
		}
	}
	if len(r.Hallazgos) > 0 {
		p("\nDETALLE · prioridad de revisión")
		for i, h := range r.Hallazgos {
			p("\n[%d] PRIORIDAD %s · %s", i+1, h.Nivel, h.Titulo)
			if maxDatos != math.MaxInt && h.esRegistroJuego() && len(h.Rutas) > 3 {
				p("  Se muestran 3 de %d registros. El TXT conserva la lista completa.", len(h.Rutas))
				h.Rutas = h.Rutas[:3]
				h.Prueba = h.Prueba[:min(3, len(h.Prueba))]
			}
			for _, d := range r.Detalle(h) {
				p("  %-8s %s", d[0], d[1])
			}
		}
	}
	p("\nLÍNEA DE TIEMPO")
	for _, e := range r.Linea {
		p("  %14s  %-5s  %s", horaDia(e.Hora, r.Inicio), e.Nivel, e.Texto)
	}
	p("\nDATOS")
	for _, s := range r.Datos {
		p("\n%s (%s, %.1f s)", s.Seccion, estadoLectura(s.Estado), float64(s.Ms)/1000)
		for i, l := range s.Lineas {
			if i == maxDatos {
				p("  … %d líneas más en el archivo", len(s.Lineas)-i)
				break
			}
			p("  %s", l)
		}
	}
	return b.String()
}
