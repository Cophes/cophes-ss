package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"mcss/recolector/jarinfo"
	"mcss/recolector/minecraftlogs"
)

const (
	maxJarsLinux     = 2000
	maxBytesLinux    = 4 << 30
	maxEntradasLinux = 20000
)

type candidatoJar struct {
	ruta, origen string
	tam          int64
	fecha        time.Time
	f            *os.File // descriptor heredado de Minecraft
	borrado      bool
}

type busquedaJar struct {
	candidatos         []candidatoJar
	bytes              int64
	entradas, omitidos int
	abiertos           int
	agotada            bool
	indice             map[string]int
}

func (b *busquedaJar) buscar(ruta, origen string, prof int) {
	if b.agotada {
		return
	}
	entradas, err := entradasJuego(ruta, maxEntradasLinux-b.entradas)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		b.omitidos++
	}
	b.entradas += len(entradas)
	for _, e := range entradas {
		if b.agotada {
			return
		}
		nombre := e.Name()
		archivo := filepath.Join(ruta, nombre)
		if e.Type()&os.ModeSymlink != 0 {
			if prof >= 0 || strings.HasSuffix(strings.ToLower(nombre), ".jar") {
				b.omitidos++
			}
			continue
		}
		if e.IsDir() {
			if prof > 0 {
				b.buscar(archivo, origen, prof-1)
			} else if prof == 0 {
				b.omitidos++
			}
			continue
		}
		if !e.Type().IsRegular() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(nombre))
		declarado := ext == ".jar" || ext == ".zip"
		if !declarado && (prof < 0 || (ext != "" && ext != ".disabled" && ext != ".old" && ext != ".bak" && ext != ".dat" && ext != ".bin")) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			b.omitidos++
			continue
		}
		if !declarado {
			f, err := abrirLocal(archivo, false)
			if err != nil {
				b.omitidos++
				continue
			}
			var h [4]byte
			n, _ := f.ReadAt(h[:], 0)
			f.Close()
			if n != 4 || string(h[:]) != "PK\x03\x04" {
				continue
			}
		}
		b.agregar(candidatoJar{ruta: archivo, origen: origen, tam: fi.Size(), fecha: fi.ModTime()})
	}
}

// agregar suma un candidato si es nuevo y cabe en los límites.
func (b *busquedaJar) agregar(c candidatoJar) bool {
	if i, ok := b.indice[c.ruta]; ok && !c.borrado {
		b.candidatos[i].origen = c.origen
		return false
	}
	if c.tam > 512<<20 || c.tam > maxBytesLinux-b.bytes || len(b.candidatos) >= maxJarsLinux {
		b.agotada = len(b.candidatos) >= maxJarsLinux
		b.omitidos++
		return false
	}
	if !c.borrado {
		if b.indice == nil {
			b.indice = map[string]int{}
		}
		b.indice[c.ruta] = len(b.candidatos)
	}
	b.bytes += c.tam
	b.candidatos = append(b.candidatos, c)
	return true
}

func leerJar(c candidatoJar) (j JarEncontrado, err error) {
	f := c.f
	if f == nil {
		if f, err = abrirLocal(c.ruta, false); err != nil {
			return j, err
		}
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() != c.tam || !st.ModTime().Equal(c.fecha) {
		return j, errors.New("el archivo cambió durante la lectura")
	}
	info, err := jarinfo.AnalizarAbierto(f, c.ruta)
	if err != nil {
		return j, err
	}
	j = JarEncontrado{Info: info, Origen: c.origen, Estado: "presente_en_disco", Modificado: c.fecha, Abierto: c.f != nil, Borrado: c.borrado}
	if c.borrado {
		j.Estado = "borrado_abierto"
	}
	return j, nil
}

func analizarJars(candidatos []candidatoJar, paralelos int) ([]JarEncontrado, int) {
	resultados := make([]JarEncontrado, len(candidatos))
	trabajos := make(chan int)
	var grupo sync.WaitGroup
	for range min(len(candidatos), max(1, paralelos)) {
		grupo.Go(func() {
			for i := range trabajos {
				j, err := leerJar(candidatos[i])
				if err == nil {
					resultados[i] = j
				}
			}
		})
	}
	for i := range candidatos {
		trabajos <- i
	}
	close(trabajos)
	grupo.Wait()
	hallados := resultados[:0]
	fallos := 0
	for _, j := range resultados {
		if j.Info == nil {
			fallos++
			continue
		}
		if len(j.Errores) > 0 {
			fallos++
		}
		hallados = append(hallados, j)
	}
	return hallados, fallos
}

func jarsLinux(s *Seccion) error {
	home, err := carpetaPersonal()
	if err != nil {
		return err
	}
	perfilesLinux = descubrirPerfiles(s, home, sinEnlaces(os.Getenv("XDG_DATA_HOME")), dirsActivosLinux)
	var b busquedaJar
	for _, p := range procesosLinux {
		b.deProceso(s, p)
	}
	for _, p := range perfilesLinux {
		b.buscar(filepath.Join(p.dir, "mods"), p.origen, 2)
		b.buscar(p.dir, p.origen, -1)
	}
	for _, p := range perfilesLinux {
		dir := filepath.Join(p.dir, "versions")
		versiones, err := entradasJuego(dir, 1024)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			b.omitidos++
		}
		for _, v := range versiones {
			if v.IsDir() {
				b.buscar(filepath.Join(dir, v.Name()), "versiones", -1)
			}
		}
	}
	hallados, fallos := analizarJars(b.candidatos, min(4, runtime.GOMAXPROCS(0)))
	modsPresentes = make(minecraftlogs.Indice)
	for _, j := range hallados {
		if !j.Borrado {
			anotarMods(j.Info)
		}
	}
	juego := len(hallados)
	hallados = revisarPerfil(s, home, hallados)
	sort.SliceStable(hallados, func(i, j int) bool { return hallados[i].Modificado.After(hallados[j].Modificado) })
	s.Datos = hallados
	s.add("ok", "%d JAR o ZIP · %d perfiles del juego · %.1f MiB", juego, len(perfilesLinux), float64(b.bytes)/(1<<20))
	if fallos+b.omitidos > 0 {
		s.Estado = "parcial"
		s.add("NC", "%d archivos con lectura incompleta y %d omisiones por límites, enlaces o permisos", fallos, b.omitidos)
	}
	describirJars(s, hallados)
	describirAbiertos(s, hallados)
	return nil
}
