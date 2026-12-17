package informe

import (
	"fmt"
	"strings"
)

// Coincidencia: recuentos de textos de memoria por cliente.
type Coincidencia struct {
	Cliente  string `json:"cliente"`
	Cantidad int    `json:"cantidad"`
	Total    int    `json:"total"`
}

func (f *Firmas) CompararMemoria(textos []string) []Coincidencia {
	res := []Coincidencia{}
	if f == nil || f.ejemplo || len(textos) == 0 {
		return res
	}
	bajos := make([]string, len(textos))
	for i, t := range textos {
		bajos[i] = strings.ToLower(t)
	}
	for _, cl := range f.Clientes {
		n := 0
		vistos := map[string]bool{}
		for _, m := range cl.Memoria {
			m = strings.ToLower(strings.TrimSpace(m))
			if m == "" || vistos[m] {
				continue
			}
			vistos[m] = true
			for _, t := range bajos {
				if strings.Contains(t, m) {
					n++
					break
				}
			}
		}
		if n > 0 {
			res = append(res, Coincidencia{cl.Nombre, n, len(vistos)})
		}
	}
	return res
}

func (a *analisis) memoria(f *Firmas) {
	var procs []struct {
		PID           uint32         `json:"pid"`
		Textos        []string       `json:"textos"`
		Coincidencias []Coincidencia `json:"coincidencias_memoria"`
	}
	a.datos("JAVAW", &procs)
	for _, p := range procs {
		if !a.juegos[p.PID] {
			continue
		}
		origen := "durante la SS"
		if p.Coincidencias == nil {
			origen = "al abrir el informe"
			p.Coincidencias = f.CompararMemoria(p.Textos)
		}
		for _, c := range p.Coincidencias {
			if c.Cliente == "" || c.Cantidad < 1 || c.Cantidad > c.Total {
				a.aviso("JAVAW: recuento de coincidencias inválido")
				continue
			}
			a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{Nivel: "ALTA", Seccion: "JAVAW", Cliente: c.Cliente, Tipo: "Memoria del juego",
				Titulo: fmt.Sprintf("Texto asociado a %s en la memoria del juego (PID %d)", c.Cliente, p.PID),
				Que:    fmt.Sprintf("Coincidencias con %s en el proceso %d, comprobadas %s.", c.Cliente, p.PID, origen),
				Limite: "Una coincidencia de texto no prueba que el cliente esté ejecutándose.",
				Prueba: []string{fmt.Sprintf("JAVAW PID %d · %d de %d indicadores de texto", p.PID, c.Cantidad, c.Total)}})
		}
	}
}
