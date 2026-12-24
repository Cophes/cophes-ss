package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"mcss/recolector/jarinfo"
	"mcss/recolector/minecraftlogs"
)

type JarEncontrado struct {
	*jarinfo.Info
	Origen     string    `json:"origen"`
	Estado     string    `json:"estado"`
	Creado     time.Time `json:"creado,omitzero"`
	Modificado time.Time `json:"modificado"`
	Accedido   time.Time `json:"accedido,omitzero"`
	Abierto    bool      `json:"abierto,omitempty"`
	Borrado    bool      `json:"borrado,omitempty"`
}

const origenBiblioteca = "biblioteca"

// anotarMods registra los ID de un JAR y de sus JAR internos.
func anotarMods(info *jarinfo.Info) {
	perfil := minecraftlogs.PerfilJar(info.Ruta, runtime.GOOS)
	listas := [][]jarinfo.Mod{info.Mods}
	for _, i := range info.Internos {
		listas = append(listas, i.Mods)
	}
	for _, l := range listas {
		for _, m := range l {
			modsPresentes.Anotar(perfil, m.ID, m.Version)
		}
	}
}

// mezclaInusual: metadatos de Forge antiguo junto a los de otro cargador distinto de Forge.
func mezclaInusual(c map[string]bool) bool {
	return c["forge-legacy"] && (c["fabric"] || c["quilt"] || c["neoforge"])
}

// alertaJar: hallazgo sobre un JAR concreto.
func (s *Seccion) alertaJar(j JarEncontrado, formato string, a ...any) {
	s.Hallazgos = append(s.Hallazgos, Hallazgo{"MEDIA", fmt.Sprintf(formato, a...), j.Modificado, []string{j.Ruta}, j.SHA256})
}

func describirJars(s *Seccion, hallados []JarEncontrado) {
	agentes := []string{"Premain-Class", "Agent-Class", "Launcher-Agent-Class"}
	for _, j := range hallados {
		if j.Origen == origenBiblioteca {
			continue
		}
		var claves []string
		for _, k := range agentes {
			if _, ok := j.Manifiesto[k]; ok {
				claves = append(claves, k)
			}
		}
		cargadores := map[string]bool{}
		for _, mod := range j.Mods {
			cargadores[mod.Cargador] = true
		}
		var nombres []string
		for c := range cargadores {
			nombres = append(nombres, c)
		}
		sort.Strings(nombres)
		if len(claves) > 0 && len(nombres) >= 2 {
			s.alertaJar(j, "%s declara un agente Java (%s) y %d cargadores a la vez (%s)", filepath.Base(j.Ruta), strings.Join(claves, " "), len(nombres), strings.Join(nombres, ", "))

		} else if len(claves) > 0 {
			s.alertaJar(j, "%s declara un agente Java (%s)", filepath.Base(j.Ruta), strings.Join(claves, " "))

		}
		if j.ExtensionEnganosa && j.Clases > 0 {
			s.alertaJar(j, "%s contiene clases de Java aunque su extensión es %s", filepath.Base(j.Ruta), filepath.Ext(j.Ruta))

		}
		if len(nombres) >= 2 && len(claves) == 0 && mezclaInusual(cargadores) {
			s.alertaJar(j, "%s declara %d cargadores a la vez (%s)", filepath.Base(j.Ruta), len(nombres), strings.Join(nombres, ", "))

		}
	}

	corte := inicioSS.Add(-time.Hour)
	recientes := 0
	for _, j := range hallados {
		if recientes == 10 {
			break
		}
		ultimo := j.Creado
		if j.Modificado.After(ultimo) {
			ultimo = j.Modificado
		}
		if !ultimo.After(corte) {
			continue
		}
		recientes++
		s.add("", "%s · %s · %s", j.Origen, j.Ruta, antes(ultimo))
	}

}
