package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
	"mcss/recolector/jarinfo"
)

const maxAbiertos = 1000

// Documentos con formato ZIP.
var reDocumento = regexp.MustCompile(`(?i)\.(do[ct][xm]|xl[st][xm]|xls[bx]|p[po][ts][xm]|vsd[xm]|o[dt][a-z]|epub|o?xps|pages|numbers|key)( \(deleted\))?$`)

// deProceso reúne los JAR que Minecraft tiene abiertos y los que pidió cargar.
func (b *busquedaJar) deProceso(s *Seccion, p procesoJavaLinux) {
	abiertos, err := b.descriptores(p)
	if err != nil {
		s.Estado = "parcial"
		s.add("NC", "Minecraft PID %d · no se pudieron revisar sus archivos abiertos: %v", p.PID, err)
	}
	for _, c := range abiertos {
		if b.agregar(c) {
			b.abiertos++
		} else {
			c.f.Close()
		}
	}
	o, _, _ := p.opciones()
	for _, ruta := range o.archivos {
		if !filepath.IsAbs(ruta) {
			continue
		}
		real, err := filepath.EvalSymlinks(ruta)
		if err != nil {
			continue
		}
		if reDocumento.MatchString(ruta) || reDocumento.MatchString(real) {
			s.alerta("MEDIA", p.Inicio, []string{real}, "Minecraft PID %d · opción de carga de Java hacia un archivo con extensión de documento", p.PID)
			continue
		}
		st, err := os.Stat(real)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		if _, visto := b.indice[real]; !visto {
			b.agregar(candidatoJar{ruta: real, origen: origenAbierto(real, p.Ruta), tam: st.Size(), fecha: st.ModTime()})
		}
	}
}

// descriptores abre los JAR y ZIP que el proceso mantiene abiertos.
func (b *busquedaJar) descriptores(p procesoJavaLinux) (lista []candidatoJar, err error) {
	if !p.vigente() {
		return nil, errors.New("el proceso ya no está abierto")
	}
	base := filepath.Join(p.dir, "fd")
	entradas, err := os.ReadDir(base)
	if err != nil {
		return nil, errors.New("sin acceso")
	}
	defer func() {
		if err != nil {
			for _, c := range lista {
				c.f.Close()
			}
			lista = nil
		}
	}()
	type inodo struct{ dev, ino uint64 }
	vistos := map[inodo]bool{}
	for _, e := range entradas {
		enlace := filepath.Join(base, e.Name())
		destino, errEnlace := os.Readlink(enlace)
		st, errStat := os.Stat(enlace)
		if errEnlace != nil || errStat != nil || !filepath.IsAbs(destino) || !st.Mode().IsRegular() || reDocumento.MatchString(destino) {
			continue
		}
		sys, ok := st.Sys().(*syscall.Stat_t)
		if !ok || vistos[inodo{uint64(sys.Dev), sys.Ino}] {
			continue
		}
		if b.abiertos+len(lista) >= maxAbiertos {
			b.omitidos++
			continue
		}
		f, errAbrir := os.OpenFile(enlace, os.O_RDONLY|unix.O_NONBLOCK, 0)
		if errAbrir != nil {
			if !errors.Is(errAbrir, os.ErrNotExist) && !errors.Is(errAbrir, unix.ENXIO) {
				b.omitidos++
			}
			continue
		}
		var h [4]byte
		actual, errStat := f.Stat()
		if n, _ := f.ReadAt(h[:], 0); errStat != nil || !os.SameFile(st, actual) || n != 4 || string(h[:]) != "PK\x03\x04" || !jarinfo.TieneJava(f, st.Size()) {
			f.Close()
			continue
		}
		vistos[inodo{uint64(sys.Dev), sys.Ino}] = true
		borrado := sys.Nlink == 0
		if borrado {
			destino = strings.TrimSuffix(destino, " (deleted)")
		}
		lista = append(lista, candidatoJar{ruta: destino, origen: origenAbierto(destino, p.Ruta), tam: st.Size(), fecha: st.ModTime(), f: f, borrado: borrado})
	}
	if !p.vigente() {
		return lista, errors.New("el proceso terminó durante la lectura")
	}
	return lista, nil
}

// origenAbierto separa las bibliotecas del juego y de Java del resto.
func origenAbierto(ruta, java string) string {
	if strings.Contains(ruta, "/libraries/") || strings.Contains(ruta, "/.fabric/") || dentroDe(ruta, filepath.Dir(filepath.Dir(java))) {
		return origenBiblioteca
	}
	for _, d := range []string{"/usr", "/app", "/opt", "/nix"} {
		if dentroDe(ruta, d) {
			return origenBiblioteca
		}
	}
	return "proceso java"
}

func dentroDe(ruta, dir string) bool {
	rel, err := filepath.Rel(dir, ruta)
	return err == nil && dir != "/" && rel != "." && filepath.IsLocal(rel)
}

// Paquetes que el juego extrae a JAR temporales.
var paquetesTemporales = []string{"com/llamalad7/mixinextras"}

// describirAbiertos resume los JAR abiertos y señala los borrados fuera del juego.
func describirAbiertos(s *Seccion, hallados []JarEncontrado) {
	abiertos := 0
	for _, j := range hallados {
		if j.Origen == origenBiblioteca && j.DeclaraAgente() {
			s.add("", "%s declara un agente Java · biblioteca del juego", filepath.Base(j.Ruta))
		}
		if !j.Abierto {
			continue
		}
		abiertos++
		if !j.Borrado {
			continue
		}
		if borradoRelevante(j) {
			s.alertaJar(j, "%s fue borrado y Minecraft lo mantiene abierto", filepath.Base(j.Ruta))
		} else {
			s.add("", "%s borrado y abierto por Minecraft · %s", filepath.Base(j.Ruta), j.Ruta)
		}
	}
	if len(procesosLinux) > 0 {
		s.add("ok", "%d JAR abiertos por Minecraft", abiertos)
	}
}

func borradoRelevante(j JarEncontrado) bool {
	if j.DeclaraAgente() {
		return j.Origen == origenBiblioteca
	}
	if _, err := os.Lstat(j.Ruta); j.Clases == 0 || err == nil || j.Origen == origenBiblioteca {
		return false
	}
	for _, p := range perfilesLinux {
		if dentroDe(j.Ruta, p.dir) {
			return false
		}
	}
	return len(j.Paquetes) == 0 || slices.ContainsFunc(j.Paquetes, func(p string) bool {
		return !slices.ContainsFunc(paquetesTemporales, func(b string) bool { return p == b || strings.HasPrefix(p, b+"/") })
	})
}
