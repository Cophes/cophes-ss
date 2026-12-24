package informe

import (
	"bytes"
	"regexp"
	"strings"
)

const minimoClases = 12
const maxNombreClase = 256

type marcaMemoria struct {
	ascii, ancha  []byte
	indice        int
	previa, vista bool
}

type paqueteMemoria struct {
	prefijo []byte
	indice  int
}

// DetectorMemoria acumula indicadores distintos de una sola JVM.
type DetectorMemoria struct {
	marcas     []marcaMemoria
	paquetes   []paqueteMemoria
	cuentas    []Coincidencia
	clases     []map[string]bool
	minusculas []byte
	Solape     int
}

func (f *Firmas) NuevoDetector() *DetectorMemoria {
	d := &DetectorMemoria{}
	if !f.ListaReal() {
		return d
	}
	for _, cl := range f.Clientes {
		idx := len(d.cuentas)
		vistos := map[string]bool{}
		for i, original := range append([]string{cl.MemoriaPrevia}, cl.Memoria...) {
			v := strings.ToLower(strings.TrimSpace(original))
			if len(v) < 6 || len(v) > 512 || vistos[v] || strings.IndexFunc(v, func(r rune) bool { return r < 32 || r > 126 }) >= 0 {
				continue
			}
			vistos[v] = true
			ancha := make([]byte, 2*len(v))
			for j := range v {
				ancha[j*2] = v[j]
			}
			d.Solape = max(d.Solape, len(ancha)+2)
			d.marcas = append(d.marcas, marcaMemoria{ascii: []byte(v), ancha: ancha, indice: idx, previa: i == 0})
		}
		var clases map[string]bool
		for _, paquete := range cl.Paquetes {
			p := strings.TrimSpace(paquete)
			if !strings.Contains(p, "/") || len(p) >= maxNombreClase {
				continue
			}
			clases = make(map[string]bool)
			for _, prefijo := range []string{p + "/", strings.ReplaceAll(p, "/", ".") + "."} {
				d.paquetes = append(d.paquetes, paqueteMemoria{[]byte(prefijo), idx})
			}
			d.Solape = max(d.Solape, maxNombreClase+1)
		}
		if len(vistos) > 0 || clases != nil {
			d.cuentas = append(d.cuentas, Coincidencia{Cliente: cl.Nombre, Total: len(vistos)})
			d.clases = append(d.clases, clases)
		}
	}
	return d
}

var nombreClase = regexp.MustCompile(`^([a-zA-Z_][a-zA-Z_0-9]*/)+[A-Z][a-zA-Z_0-9]*$`)

func imprimible(b byte) bool { return b >= 32 && b < 127 }

func (d *DetectorMemoria) buscarClases(b []byte, p paqueteMemoria, solape int) {
	vistas := d.clases[p.indice]
	for desde := max(0, solape-maxNombreClase); len(vistas) < minimoClases; {
		i := bytes.Index(b[desde:], p.prefijo)
		if i < 0 {
			return
		}
		i += desde
		desde = i + len(p.prefijo)
		s := b[i:]
		if i > 0 && imprimible(b[i-1]) {
			continue
		}
		n := len(p.prefijo)
		for n < len(s) && n <= maxNombreClase && imprimible(s[n]) {
			n++
		}
		if n > maxNombreClase || n == len(s) {
			continue
		}
		nombre := strings.ReplaceAll(string(s[:n]), ".", "/")
		if nombreClase.MatchString(nombre) {
			vistas[nombre] = true
			d.cuentas[p.indice].Clases = len(vistas)
		}
	}
}

// Una marca de uso previo debe ocupar el texto completo.
func textoEntero(b, marca []byte, paso, solape int) bool {
	for desde := max(0, solape-len(marca)-paso+1); desde < len(b); {
		i := bytes.Index(b[desde:], marca)
		if i < 0 {
			return false
		}
		i += desde
		fin := i + len(marca)
		if (i < paso || !imprimible(b[i-paso]) || paso == 2 && b[i-1] != 0) &&
			fin < len(b) && (!imprimible(b[fin]) || paso == 2 && fin+1 < len(b) && b[fin+1] != 0) {
			return true
		}
		desde = i + len(marca)
	}
	return false
}

func (d *DetectorMemoria) Comparar(b []byte, solape int) {
	for _, p := range d.paquetes {
		d.buscarClases(b, p, solape)
	}
	if len(d.marcas) == 0 {
		return
	}
	if cap(d.minusculas) < len(b) {
		d.minusculas = make([]byte, len(b))
	}
	bajo := d.minusculas[:len(b)]
	for i, v := range b {
		if v >= 'A' && v <= 'Z' {
			v += 'a' - 'A'
		}
		bajo[i] = v
	}
	for i := range d.marcas {
		m := &d.marcas[i]
		if m.vista {
			continue
		}
		if m.previa {
			m.vista = textoEntero(bajo, m.ascii, 1, solape) || textoEntero(bajo, m.ancha, 2, solape)
		} else {
			m.vista = bytes.Contains(bajo, m.ascii) || bytes.Contains(bajo, m.ancha)
		}
		if m.vista {
			d.cuentas[m.indice].Cantidad++
			if m.previa {
				d.cuentas[m.indice].Previa = true
			}
		}
	}
	clear(bajo)
}

func (d *DetectorMemoria) Resultado() ([]Coincidencia, int) {
	res := []Coincidencia{}
	for _, c := range d.cuentas {
		if c.Cantidad > 0 || c.Clases > 0 {
			res = append(res, c)
		}
	}
	return res, len(d.cuentas)
}

func (f *Firmas) CompararMemoria(textos []string) ([]Coincidencia, int) {
	if len(textos) == 0 {
		return []Coincidencia{}, 0
	}
	d := f.NuevoDetector()
	buf := make([]byte, 0, 256<<10)
	for _, t := range textos {
		if len(buf)+len(t)+1 > cap(buf) {
			d.Comparar(buf, 0)
			buf = buf[:0]
		}
		buf = append(buf, t...)
		buf = append(buf, 0)
	}
	d.Comparar(buf, 0)
	clear(buf[:cap(buf)])
	return d.Resultado()
}
