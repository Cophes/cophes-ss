package informe

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type memoriaLinuxCruda struct {
	PID           uint32         `json:"pid"`
	Leidos        int64          `json:"leidos"`
	Estado        string         `json:"estado"`
	Coincidencias []Coincidencia `json:"coincidencias_memoria"`
}

func versionConMemoriaLinux(version string) bool {
	version, _, _ = strings.Cut(version, "-")
	version, _, _ = strings.Cut(version, "+")
	partes := strings.Split(version, ".")
	if len(partes) < 3 {
		return false
	}
	major, errMajor := strconv.Atoi(partes[0])
	minor, errMinor := strconv.Atoi(partes[1])
	patch, errPatch := strconv.Atoi(partes[2])
	if errMajor != nil || errMinor != nil || errPatch != nil {
		return false
	}
	return major > 0 || major == 0 && (minor > 9 || minor == 9 && patch >= 3)
}

func (a *analisis) memoriaLinux() {
	a.r.memoriaCobertura = "sin lectura de memoria"
	idx := slices.IndexFunc(a.r.Datos, func(b Bloque) bool { return b.Seccion == "MEMORIA" })
	if idx < 0 {
		return
	}
	bloque := &a.r.Datos[idx]
	var datos []memoriaLinuxCruda
	a.datos("MEMORIA", &datos)
	confirmados := make(map[uint32]bool)
	for _, p := range a.sesiones {
		if p.Minecraft != nil && *p.Minecraft {
			confirmados[p.PID] = true
		}
	}
	var leidos int64
	parcial := bloque.Estado != "ok"
	sinPermiso, omitidas := 0, 0
	vistos := map[uint32]bool{}
	for _, dato := range datos {
		if !confirmados[dato.PID] || vistos[dato.PID] {
			parcial = true
			a.aviso("MEMORIA: PID duplicado o sin instancia confirmada")
			continue
		}
		vistos[dato.PID] = true
		if dato.Leidos <= 0 || dato.Estado != "completa" && dato.Estado != "parcial" {
			switch dato.Estado {
			case "sin_permiso":
				sinPermiso++
			case "omitida":
				omitidas++
			}
			parcial = true
			continue
		}
		if dato.Leidos > (8<<30)-leidos {
			parcial = true
			a.aviso("MEMORIA: recuento de bytes inválido")
			continue
		}
		leidos += dato.Leidos
		parcial = parcial || dato.Estado == "parcial"
		avisos := len(a.r.NoComprobado)
		a.memoriaLinuxCoincidencias(dato)
		parcial = parcial || len(a.r.NoComprobado) > avisos
	}
	if len(vistos) != len(confirmados) || len(vistos) == 0 {
		parcial = true
	}
	if parcial && bloque.Estado == "ok" {
		bloque.Estado = "parcial"
		a.r.Revisado = slices.DeleteFunc(a.r.Revisado, func(n string) bool { return n == "MEMORIA" })
		a.aviso("MEMORIA: lectura incompleta o sin datos verificables")
	}
	switch {
	case leidos > 0:
		texto := fmt.Sprintf("%.1f MiB leídos", float64(leidos)/(1<<20))
		if parcial {
			texto = "parcial · " + texto
		}
		if sinPermiso > 0 {
			texto += fmt.Sprintf(" · %d sin permiso", sinPermiso)
		}
		a.r.memoriaCobertura = "memoria · " + texto
	case sinPermiso > 0:
		a.r.memoriaCobertura = "memoria sin permiso"
	case omitidas > 0 && omitidas == len(confirmados):
		a.r.memoriaCobertura = "memoria omitida por el usuario"
	}
}

func (a *analisis) memoriaLinuxCoincidencias(dato memoriaLinuxCruda) {
	clientes := map[string]bool{}
	for _, c := range dato.Coincidencias {
		clave := strings.ToLower(strings.TrimSpace(c.Cliente))
		if clave == "" || c.Cantidad < 1 || c.Total < c.Cantidad || clientes[clave] {
			a.aviso("MEMORIA: recuento de coincidencias inválido")
			continue
		}
		clientes[clave] = true
		nivel := "MEDIA"
		if c.Cantidad > 1 {
			nivel = "ALTA"
		}
		mib := float64(dato.Leidos) / (1 << 20)
		a.r.Hallazgos = append(a.r.Hallazgos, Hallazgo{
			Nivel: nivel, Seccion: "MEMORIA", Cliente: c.Cliente, Tipo: "Memoria del juego",
			Titulo: fmt.Sprintf("Texto asociado a %s en la memoria del juego (PID %d)", c.Cliente, dato.PID),
			Que:    fmt.Sprintf("Coincidencias con %s en el proceso %d, comprobadas durante la SS.", c.Cliente, dato.PID),
			Limite: "Una o varias coincidencias de texto no prueban que el cliente se haya usado.",
			Prueba: []string{fmt.Sprintf("MEMORIA PID %d · %d de %d indicadores de texto · %.1f MiB leídos", dato.PID, c.Cantidad, c.Total, mib)},
		})
	}
}
