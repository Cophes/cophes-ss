//go:build windows

package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// Exe y jars sueltos (raices de las unidades, Escritorio, Descargas, AppData y Temp) con su firmante,
// y carpetas de programas de AppData y del perfil.

type ArchivoSuelto struct {
	Ruta       string    `json:"ruta"`
	Tam        int64     `json:"tam"`
	Creado     time.Time `json:"creado"`
	Modificado time.Time `json:"modificado"`
	Firmante   string    `json:"firmante,omitempty"`
}

type CarpetaPrograma struct {
	Ruta       string    `json:"ruta"`
	Creada     time.Time `json:"creada"`
	Modificada time.Time `json:"modificada"`
}

func ubicaciones(s *Seccion) error {
	const (
		maxArchivos = 5000
		maxPorRaiz  = 20000
		maxFirma    = 256 << 20
	)
	type raiz struct {
		ruta  string
		prof  int
		disco bool
	}
	var raices []raiz
	for _, u := range unidades() {
		raices = append(raices, raiz{ruta: u, prof: 1, disco: true})
	}
	for _, p := range perfiles() {
		raices = append(raices, raiz{ruta: filepath.Join(p, "Desktop"), prof: 3}, raiz{ruta: filepath.Join(p, "Downloads"), prof: 3},
			raiz{ruta: filepath.Join(p, "AppData", "Roaming"), prof: 2}, raiz{ruta: filepath.Join(p, "AppData", "Local", "Temp"), prof: 2})
	}

	var archivos []ArchivoSuelto
	for _, r := range raices {
		visitados := 0
		filepath.WalkDir(r.ruta, func(ruta string, d fs.DirEntry, err error) error {
			if err != nil || ruta == r.ruta {
				return nil
			}
			if omitirEntrada(d) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				rel, _ := filepath.Rel(r.ruta, ruta)
				if d.Type()&fs.ModeSymlink != 0 || strings.Count(rel, `\`) >= r.prof {
					return fs.SkipDir
				}
				return nil
			}
			if visitados++; visitados > maxPorRaiz || len(archivos) == maxArchivos {
				s.Estado = "parcial"
				return filepath.SkipAll
			}
			ext := strings.ToLower(filepath.Ext(ruta))
			if ext != ".exe" && !(ext == ".jar" && r.disco) {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			a := ArchivoSuelto{Ruta: ruta, Tam: fi.Size()}
			a.Creado, a.Modificado, _ = fechasJar(fi)
			if ext == ".exe" && fi.Size() <= maxFirma {
				a.Firmante = firmanteDe(ruta)
			}
			archivos = append(archivos, a)
			return nil
		})
	}

	var carpetas []CarpetaPrograma
	for _, p := range perfiles() {
		for _, base := range []string{p, filepath.Join(p, "AppData", "Roaming"), filepath.Join(p, "AppData", "Local"), filepath.Join(p, "AppData", "LocalLow")} {
			entradas, err := os.ReadDir(base)
			if err != nil {
				continue
			}
			for _, e := range entradas {
				if !e.IsDir() || (base == p && !strings.HasPrefix(e.Name(), ".")) {
					continue
				}
				fi, err := e.Info()
				if err != nil {
					continue
				}
				c, m, _ := fechasJar(fi)
				carpetas = append(carpetas, CarpetaPrograma{filepath.Join(base, e.Name()), c, m})
			}
		}
	}

	s.add("ok", "%d exe y jars sueltos · %d carpetas de programas", len(archivos), len(carpetas))
	if s.Estado == "parcial" {
		s.add("NC", "limite de archivos alcanzado; revision parcial")
	}
	sort.Slice(archivos, func(i, j int) bool { return archivos[i].Modificado.After(archivos[j].Modificado) })
	n := 0
	for _, a := range archivos {
		if n == 10 || inicioSS.Sub(a.Modificado) > 24*time.Hour {
			break
		}
		n++
		firma := "sin firmante identificado"
		if a.Firmante != "" {
			firma = "certificado a nombre de " + a.Firmante
		} else if strings.HasSuffix(strings.ToLower(a.Ruta), ".jar") {
			firma = "jar"
		}
		s.add("", "%s · %s · modificado %s", a.Ruta, firma, antes(a.Modificado))
	}
	s.Datos = map[string]any{"archivos": archivos, "carpetas": carpetas}
	return nil
}

// unidades: raices de los discos fijos y extraibles (C:\, E:\...). Ni red ni lectores de CD.
func unidades() []string {
	var r []string
	mapa, _ := windows.GetLogicalDrives()
	for i := 0; i < 26; i++ {
		if mapa&(1<<i) == 0 {
			continue
		}
		u := string(rune('A'+i)) + `:\`
		switch windows.GetDriveType(windows.StringToUTF16Ptr(u)) {
		case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE:
			r = append(r, u)
		}
	}
	return r
}
