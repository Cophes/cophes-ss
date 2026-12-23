package main

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mcss/recolector/minecraftlogs"
)

// Carpetas de Minecraft y mods que figuran en sus logs.

const (
	diasLogs = 14
	maxLogs  = 40
)

type EntradaJuego struct {
	Nombre     string    `json:"nombre"`
	Carpeta    bool      `json:"carpeta"`
	Modificado time.Time `json:"modificado"`
}

type ModLog struct {
	ID           string `json:"id"`
	Version      string `json:"version"`
	EstadoEnJars string `json:"estado_en_jars"`
}

type LogJuego struct {
	Archivo    string    `json:"archivo"`
	Fuente     string    `json:"fuente"`
	Estado     string    `json:"estado"`
	Modificado time.Time `json:"modificado"`
	Mods       []ModLog  `json:"mods"`
	Error      string    `json:"error,omitempty"`
}

type Juego struct {
	Ruta     string         `json:"ruta"`
	Entradas []EntradaJuego `json:"entradas"`
	Logs     []LogJuego     `json:"logs"`
	Latest   time.Time      `json:"latest_log,omitzero"`
}

var modsPresentes = map[string]bool{}

func juego(s *Seccion) error {
	var lista []Juego
	limite := inicioSS.Add(-diasLogs * 24 * time.Hour)
	restantes := 160
	for _, dir := range carpetasParaRevisar(s) {
		ents, err := entradasJuego(dir, 2048)
		if err != nil {
			if !os.IsNotExist(err) || len(ents) > 0 {
				s.Estado = "parcial"
				s.add("NC", "no se pudo leer toda la carpeta del juego %s", dir)
			}
			if len(ents) == 0 {
				continue
			}
		}
		j := Juego{Ruta: dir}
		var carpetas []string
		errorEntrada := false
		for _, e := range ents {
			if !e.IsDir() && !conservarArchivosJuego {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				errorEntrada = true
				continue
			}
			j.Entradas = append(j.Entradas, EntradaJuego{e.Name(), e.IsDir(), fi.ModTime()})
			if e.IsDir() {
				carpetas = append(carpetas, e.Name())
			}
		}
		if errorEntrada {
			s.Estado = "parcial"
			s.add("NC", "no se pudieron leer algunos elementos de %s", dir)
		}
		logsDir := filepath.Join(dir, "logs")
		type logReciente struct {
			ruta  string
			fecha time.Time
		}
		var logs []logReciente
		archivosLog, err := entradasJuego(logsDir, 4096)
		if err != nil && !os.IsNotExist(err) {
			s.Estado = "parcial"
			s.add("NC", "no se pudo leer la carpeta de logs %s", logsDir)
		}
		for _, e := range archivosLog {
			nombre := strings.ToLower(e.Name())
			if e.IsDir() || !e.Type().IsRegular() || (!strings.HasSuffix(nombre, ".log") && !strings.HasSuffix(nombre, ".log.gz")) {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				s.Estado = "parcial"
				continue
			}
			if nombre == "latest.log" {
				j.Latest = fi.ModTime()
			}
			if !fi.ModTime().Before(limite) {
				logs = append(logs, logReciente{filepath.Join(logsDir, e.Name()), fi.ModTime()})
			}
		}
		sort.SliceStable(logs, func(a, b int) bool { return logs[a].fecha.After(logs[b].fecha) })
		listas, otros := 0, 0
		for i, log := range logs {
			l := log.ruta
			if restantes == 0 {
				s.Estado = "parcial"
				s.add("NC", "Se alcanzó el límite total de 160 registros del juego")
				break
			}
			if i >= maxLogs {
				s.Estado = "parcial"
				s.add("NC", "Solo se revisaron los %d registros más recientes de %s", maxLogs, dir)
				break
			}
			restantes--
			mods, err := modsDeLog(l)
			if errors.Is(err, minecraftlogs.ErrCargador) {
				otros++
				continue
			}
			if len(mods) == 0 && err == nil {
				continue
			}
			estado := "historico"
			if err != nil {
				estado = "parcial"
				s.Estado = "parcial"
				s.add("NC", "lectura de lista de mods incompleta en %s: %v", l, err)
			} else {
				listas++
			}
			j.Logs = append(j.Logs, LogJuego{
				Archivo: l, Fuente: "log", Estado: estado,
				Modificado: log.fecha, Mods: mods,
				Error: errorTexto(err),
			})
		}
		if otros > 0 {
			s.Estado = "parcial"
			s.add("NC", "%d registros de Quilt o Forge con otro formato de lista en %s", otros, dir)
		}
		lista = append(lista, j)
		s.add("", "%s · carpetas: %s · %d logs con lista histórica de mods", dir, strings.Join(carpetas, ", "), listas)
		vistos := map[string]bool{}
		for _, l := range j.Logs {
			for _, m := range l.Mods {
				clave := m.ID + " " + m.Version
				if vistos[clave] {
					continue
				}
				vistos[clave] = true
				estado := "sin ese ID entre los JAR analizados"
				if m.EstadoEnJars == "encontrado_en_jars_analizados" {
					estado = "mismo ID en disco"
				}
				switch m.ID {
				case "minecraft", "java", "fabricloader", "forge", "neoforge":
					estado = "entorno de juego"
				}
				s.add("", "%s · %s · último registro %s (%s)", clave, estado, filepath.Base(l.Archivo), l.Modificado.Format("02/01 15:04"))
			}
		}
	}
	s.Datos = lista
	return nil
}

func convertirModsLog(mods []minecraftlogs.Mod) []ModLog {
	out := make([]ModLog, 0, len(mods))
	for _, m := range mods {
		estado := "no_encontrado_en_jars_analizados"
		if modsPresentes[strings.ToLower(m.ID)] {
			estado = "encontrado_en_jars_analizados"
		}
		out = append(out, ModLog{ID: m.ID, Version: m.Version, EstadoEnJars: estado})
	}
	return out
}

func errorTexto(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// modsDeLog: mods de las listas de inicio del registro.
func modsDeLog(ruta string) ([]ModLog, error) {
	f, err := abrirLog(ruta)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	mods, err := minecraftlogs.Leer(f, strings.HasSuffix(strings.ToLower(ruta), ".gz"))
	return convertirModsLog(mods), err
}
