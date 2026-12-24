package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"mcss/recolector/informe"
	"mcss/recolector/jarinfo"
)

const (
	maxEntradasPerfil    = 4_000_000
	maxArchivosPerfil    = 5000
	maxBytesPerfil       = 6 << 30
	maxProfundidadPerfil = 64
)

type revisionPerfil struct {
	raiz                                  *raizPerfil
	firmas                                *informe.Firmas
	vistos                                map[string]bool
	alertas                               []JarEncontrado
	entradas, carpetas, analizados        int
	intentos, omitidos, fallos, excluidos int
	grandes, indices, metadatos           int
	bytes                                 int64
}

func clavePerfil(ruta string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(ruta)
	}
	return ruta
}

func excluirDirectorio(nombre string) bool {
	switch strings.ToLower(nombre) {
	case ".git", "node_modules", ".ssh", ".gnupg", ".aws", ".mozilla", ".thunderbird", "thunderbird", "keyrings", "credentials", "wallets", "google-chrome", "chromium", "bravesoftware", "firefox", "microsoftedge", "user data":
		return true
	}
	return false
}

func zonaDescargas(rel string) bool {
	d := strings.ToLower(filepath.ToSlash(rel))
	dir, _, _ := strings.Cut(d, "/")
	switch dir {
	case "downloads", "descargas", "desktop", "escritorio", "tmp", "temp":
		return true
	case "appdata":
		return d == "appdata/local/temp" || strings.HasPrefix(d, "appdata/local/temp/")
	}
	return false
}

func candidatoPerfil(nombre string, zip bool) bool {
	n := strings.ToLower(nombre)
	return strings.HasSuffix(n, ".jar") || strings.HasSuffix(n, ".jar.disabled") || strings.HasSuffix(n, ".jar.old") || strings.HasSuffix(n, ".jar.bak") || strings.HasSuffix(n, ".jar.zip") || zip && strings.HasSuffix(n, ".zip")
}

// revisarPerfil conserva únicamente los archivos con indicios fuera del inventario del juego.
func revisarPerfil(s *Seccion, home string, hallados []JarEncontrado) []JarEncontrado {
	if !filepath.IsAbs(home) || filepath.Dir(filepath.Clean(home)) == filepath.Clean(home) {
		s.Estado = "parcial"
		s.add("NC", "No se identificó una carpeta personal válida")
		return hallados
	}
	root, err := abrirPerfil(home)
	if err != nil {
		s.Estado = "parcial"
		s.add("NC", "No se pudo abrir el perfil del usuario")
		return hallados
	}
	defer root.Close()
	r := revisionPerfil{raiz: root, firmas: informe.FirmasIncluidas(), vistos: make(map[string]bool)}
	for _, j := range hallados {
		if !j.Borrado {
			r.vistos[clavePerfil(j.Ruta)] = true
		}
	}
	r.recorrer(".", 0)
	s.add("ok", "Perfil · %d carpetas · %d archivos Java analizados · %d con indicios", r.carpetas, r.analizados, len(r.alertas))
	s.add("", "%d exclusiones por ubicación, enlaces o archivos no locales", r.excluidos)
	if r.fallos+r.omitidos > 0 {
		s.Estado = "parcial"
		s.add("NC", "Perfil · errores de lectura %d (índices ZIP %d, metadatos %d) · omisiones por límites %d (archivos mayores de 512 MiB %d)", r.fallos, r.indices, r.metadatos, r.omitidos, r.grandes)
	}
	return append(hallados, r.alertas...)
}

func prioridadPerfil(nombre string) int {
	switch strings.ToLower(nombre) {
	case "downloads", "descargas", "desktop", "escritorio", "temp", "tmp":
		return 0
	}
	if strings.HasPrefix(nombre, ".") {
		return 2
	}
	return 1
}

func (r *revisionPerfil) recorrer(rel string, prof int) {
	d, err := archivoPerfil(r.raiz, rel, true)
	if err != nil {
		r.fallos++
		return
	}
	r.carpetas++
	zip := zonaDescargas(rel)
	var dirs []string
	for {
		entradas, err := d.ReadDir(512)
		for _, e := range entradas {
			if r.entradas >= maxEntradasPerfil {
				r.omitidos++
				d.Close()
				return
			}
			r.entradas++
			if e.Type()&os.ModeSymlink != 0 {
				r.excluidos++
				continue
			}
			if !e.IsDir() && !candidatoPerfil(e.Name(), zip) {
				continue
			}
			if omitirEntrada(e) {
				r.excluidos++
				continue
			}
			if e.IsDir() {
				if excluirDirectorio(e.Name()) {
					r.excluidos++
					continue
				}
				if prof >= maxProfundidadPerfil {
					r.omitidos++
					continue
				}
				dirs = append(dirs, e.Name())
			} else if e.Type().IsRegular() {
				r.analizar(filepath.Join(rel, e.Name()))
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				r.fallos++
			}
			break
		}
	}
	d.Close()
	sort.SliceStable(dirs, func(i, j int) bool { return prioridadPerfil(dirs[i]) < prioridadPerfil(dirs[j]) })
	for _, nombre := range dirs {
		if r.entradas >= maxEntradasPerfil {
			r.omitidos++
			return
		}
		r.recorrer(filepath.Join(rel, nombre), prof+1)
	}
}

func (r *revisionPerfil) analizar(rel string) {
	ruta := filepath.Join(r.raiz.Name(), rel)
	if r.vistos[clavePerfil(ruta)] {
		return
	}
	if r.intentos >= maxArchivosPerfil {
		r.omitidos++
		return
	}
	r.intentos++
	f, err := archivoPerfil(r.raiz, rel, false)
	if err != nil {
		r.fallos++
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		r.fallos++
		return
	}
	if fi.Size() > 512<<20 {
		r.grandes++
		r.omitidos++
		return
	}
	if strings.EqualFold(filepath.Ext(rel), ".zip") {
		java, err := jarinfo.IndiceJava(f, fi.Size())
		if err != nil {
			r.indices++
			r.fallos++
		}
		if !java {
			return
		}
	}
	if fi.Size() > maxBytesPerfil-r.bytes {
		r.omitidos++
		return
	}
	r.bytes += fi.Size()
	info, err := jarinfo.AnalizarAbierto(f, ruta)
	if err != nil {
		r.fallos++
		return
	}
	r.analizados++
	if len(info.Errores) > 0 {
		r.metadatos++
		r.fallos++
	}
	if !r.firmas.ReconoceJar(info) && !indicioPerfil(info, zonaDescargas(filepath.Dir(rel))) {
		return
	}
	info.Errores = nil
	creado, accedido := tiemposPerfil(fi)
	r.alertas = append(r.alertas, JarEncontrado{Info: info, Origen: "perfil", Estado: "presente_en_disco", Creado: creado, Modificado: fi.ModTime(), Accedido: accedido})
}

func indicioPerfil(i *jarinfo.Info, descarga bool) bool {
	if descarga && i.DeclaraAgente() {
		return true
	}
	cargadores := map[string]bool{}
	for _, m := range i.Mods {
		cargadores[m.Cargador] = true
	}
	return len(cargadores) >= 2 && (i.DeclaraAgente() || mezclaInusual(cargadores)) ||
		len(cargadores) > 0 && i.ExtensionEnganosa && i.Clases > 0
}
