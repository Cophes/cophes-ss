package informe

import (
	"fmt"
	"slices"
	"strings"
)

// Coincidencia: recuentos de textos de memoria por cliente.
type Coincidencia struct {
	Cliente  string `json:"cliente"`
	Cantidad int    `json:"cantidad"`
	Total    int    `json:"total"`
	Clases   int    `json:"clases,omitempty"`
	Previa   bool   `json:"previa,omitempty"`
}

func (r *Resultado) clientesComparados(n, total int) {
	if n <= 0 || n > total {
		return
	}
	texto := fmt.Sprintf("%d/%d clientes comparados", n, total)
	if r.memoriaClientes != "" && r.memoriaClientes != texto {
		texto = "cobertura distinta por instancia"
	}
	r.memoriaClientes = texto
}

func (a *analisis) memoria(f *Firmas) {
	var procs []struct {
		Minecraft     bool           `json:"minecraft"`
		PID           uint32         `json:"pid"`
		Leidos        *uint64        `json:"bytes_leidos"`
		Comparados    int            `json:"clientes_comparados"`
		Clientes      int            `json:"clientes_lista"`
		Textos        []string       `json:"textos"`
		Coincidencias []Coincidencia `json:"coincidencias_memoria"`
	}
	a.datos("JAVAW", &procs)
	for _, p := range procs {
		if !a.juegos[p.PID] {
			continue
		}
		if p.Leidos != nil && *p.Leidos == 0 {
			a.r.memoriaCobertura = "sin lectura de memoria"
			if len(a.sesiones) > 1 {
				a.r.memoriaCobertura = "memoria incompleta en una o más instancias"
			}
			a.memoriaIncompleta()
			continue
		}
		a.r.clientesComparados(p.Comparados, p.Clientes)
		origen := "durante la SS"
		if p.Coincidencias == nil {
			origen = "al abrir el informe"
			p.Coincidencias, p.Comparados = f.CompararMemoria(p.Textos)
			if p.Comparados > 0 && p.Clientes == 0 {
				a.r.clientesComparados(p.Comparados, len(f.Clientes))
			}
		}
		vistos := map[string]bool{}
		for _, c := range p.Coincidencias {
			nombre := strings.ToLower(strings.TrimSpace(c.Cliente))
			if !c.valida() || vistos[nombre] {
				a.memoriaIncompleta()
				continue
			}
			vistos[nombre] = true
			a.agregarMemoria(c, "JAVAW", p.PID, p.Minecraft, origen)
		}
	}
}

func (c Coincidencia) valida() bool {
	return strings.TrimSpace(c.Cliente) != "" && c.Cantidad >= 0 && c.Cantidad <= c.Total && c.Clases >= 0 && c.Clases <= minimoClases && (c.Cantidad > 0 || c.Clases > 0) && (!c.Previa || c.Cantidad > 0)
}

func (a *analisis) agregarMemoria(c Coincidencia, seccion string, pid uint32, confirmado bool, origen string) {
	nivel := "MEDIA"
	respaldo := a.arranques[clienteEnArranque{pid, c.Cliente}]
	conLista := c.Clases == minimoClases && respaldo != ""
	if confirmado && (c.Cantidad > 1 || c.Previa || conLista) {
		nivel = "ALTA"
	}
	tipo := "Memoria del juego"
	detalle := fmt.Sprintf("%d de %d indicadores de texto", c.Cantidad, c.Total)
	if c.Clases > 0 {
		tipo = "Nombres de clase en memoria · carga sin confirmar"
		clases := fmt.Sprintf("%d nombres de clase distintos", c.Clases)
		if c.Clases == 1 {
			clases = "1 nombre de clase"
		}
		if c.Clases == minimoClases {
			clases = "al menos " + clases
		}
		if c.Cantidad > 0 {
			clases += " · " + detalle
		}
		detalle = clases
	}
	titulo := fmt.Sprintf("%s · memoria de Minecraft · PID %d · %s", c.Cliente, pid, detalle)
	if c.Clases > 0 {
		titulo = fmt.Sprintf("%s · carga sin confirmar · %s en memoria · PID %d", c.Cliente, detalle, pid)
	}
	prueba := []string{fmt.Sprintf("%s PID %d · %s", seccion, pid, detalle)}
	if conLista {
		titulo += " · coincide con la lista de arranque"
		prueba = append(prueba, respaldo)
	}
	if c.Previa && c.Cantidad == 1 {
		tipo = "Rastro en memoria · posible uso previo, actividad actual sin confirmar"
		titulo = fmt.Sprintf("%s · posible uso previo, actividad actual sin confirmar · PID %d", c.Cliente, pid)
	}
	a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{Nivel: nivel, Seccion: seccion, Cliente: c.Cliente, Tipo: tipo, Titulo: titulo,
		Que:    fmt.Sprintf("Coincidencias con %s en la memoria de Minecraft (PID %d), comprobadas %s.", c.Cliente, pid, origen),
		Limite: "Puede haber nombres en memoria sin que Java cargue esas clases. Los textos por sí solos no demuestran uso en el servidor.",
		Prueba: prueba})
}

func (a *analisis) memoriaIncompleta() {
	for i, b := range a.r.Datos {
		if b.Seccion == "JAVAW" && b.Estado == "ok" {
			a.r.Datos[i].Estado = "parcial"
			a.r.Revisado = slices.DeleteFunc(a.r.Revisado, func(s string) bool { return s == "JAVAW" })
			a.aviso("JAVAW: lectura de memoria incompleta o sin datos verificables")
		}
	}
}
