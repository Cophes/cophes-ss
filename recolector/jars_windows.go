package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"mcss/recolector/jarinfo"
	"mcss/recolector/minecraftlogs"
)

type raizJar struct {
	origen string
	ruta   string
	prof   int
}

func raicesJars(p string) []raizJar {
	return []raizJar{
		{"minecraft", filepath.Join(p, "AppData", "Roaming", ".minecraft"), 2},
		{"lunar", filepath.Join(p, ".lunarclient", "profiles"), 3},
		{"prism", filepath.Join(p, "AppData", "Roaming", "PrismLauncher", "instances"), 3},
		{"modrinth", filepath.Join(p, "AppData", "Roaming", "ModrinthApp", "profiles"), 2},
		{"curseforge", filepath.Join(p, "curseforge", "minecraft", "Instances"), 2},
		{"versiones", filepath.Join(p, "AppData", "Roaming", ".minecraft", "versions"), 1},
	}
}

// fechas de creacion, escritura y acceso desde los atributos de Windows
func fechasJar(fi fs.FileInfo) (creado, modificado, accedido time.Time) {
	modificado = fi.ModTime()
	creado, accedido = modificado, modificado
	if x, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		creado = time.Unix(0, x.CreationTime.Nanoseconds())
		modificado = time.Unix(0, x.LastWriteTime.Nanoseconds())
		accedido = time.Unix(0, x.LastAccessTime.Nanoseconds())
	}
	return creado, modificado, accedido
}

// estadoLocalWindows descarta rutas de red y redirecciones.
func estadoLocalWindows(ruta string) (os.FileInfo, error) {
	ruta = filepath.Clean(ruta)
	vol := filepath.VolumeName(ruta)
	if !filepath.IsAbs(ruta) || len(vol) != 2 || vol[1] != ':' {
		return nil, os.ErrInvalid
	}
	base := vol + string(filepath.Separator)
	p, err := windows.UTF16PtrFromString(base)
	if err != nil || windows.GetDriveType(p) == windows.DRIVE_REMOTE {
		return nil, os.ErrInvalid
	}
	var fi os.FileInfo
	for _, parte := range strings.Split(strings.TrimPrefix(ruta, base), string(filepath.Separator)) {
		base = filepath.Join(base, parte)
		st, err := os.Lstat(base)
		if err != nil {
			return nil, err
		}
		if remoto(st) {
			return nil, os.ErrInvalid
		}
		fi = st
	}
	return fi, nil
}

func jars(s *Seccion) error {
	const (
		maxVisitados  = 20000
		maxAnalizados = 2000
		maxArchivo    = 512 << 20
		maxCandidato  = 64 << 20
		maxBytes      = 1 << 30
	)
	modsPresentes = make(minecraftlogs.Indice)
	saltar := map[string]bool{
		"libraries": true, "assets": true, "versions": true, "saves": true,
		"screenshots": true, "logs": true, "crash-reports": true, "natives": true,
		"runtime": true, "jre": true, "node_modules": true, ".git": true,
		"documents": true, "documentos": true, "my documents": true, "mis documentos": true,
	}

	var (
		hallados    = []JarEncontrado{}
		motivos     []string
		revisadas   int
		analizados  int
		errores     int
		bytesLeidos int64
		tope        bool
	)
	rutasVistas := make(map[string]bool)
	homes := perfiles()
	if len(homes) == 0 {
		s.Estado = "parcial"
		s.add("NC", "Sin perfil local disponible para revisar JAR")
	}
	var raices []raizJar
	for _, dir := range perfilesMinecraftRevisables(s, "mods del juego") {
		raices = append(raices, raizJar{"minecraft", filepath.Join(dir, "mods"), 2})
	}
	for _, p := range homes {
		raices = append(raices, raicesJars(p)...)
	}
	for _, r := range raices {
		if tope {
			break
		}
		modsActivos := strings.EqualFold(filepath.Base(r.ruta), "mods")
		root, err := abrirPerfil(r.ruta)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				if modsActivos {
					s.Estado = "parcial"
					s.add("NC", "Minecraft · mods sin revisar · la carpeta %s", motivoRutaMinecraft(err))
				} else {
					errores++
				}
			}
			continue
		}
		revisadas++
		visitados := 0
		_ = filepath.WalkDir(r.ruta, func(ruta string, d fs.DirEntry, err error) error {
			if err != nil {
				errores++
				return nil
			}
			if ruta == r.ruta {
				return nil
			}
			if omitirEntrada(d) {
				if modsActivos {
					errores++
				}
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if saltar[strings.ToLower(d.Name())] {
					return fs.SkipDir
				}
				rel, err := filepath.Rel(r.ruta, ruta)
				if err != nil {
					errores++
					return nil
				}
				if strings.Count(rel, string(filepath.Separator)) >= r.prof {
					return fs.SkipDir
				}
				dir, err := archivoPerfil(root, rel, true)
				if err != nil {
					errores++
					return fs.SkipDir
				}
				dir.Close()
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			visitados++
			if visitados > maxVisitados {
				motivos = append(motivos, r.origen+": limite de 20000 archivos por carpeta alcanzado")
				s.Estado = "parcial"
				return filepath.SkipAll
			}
			ext := strings.ToLower(filepath.Ext(ruta))
			rel, err := filepath.Rel(r.ruta, ruta)
			if err != nil {
				errores++
				return nil
			}
			dentroMods := modsActivos
			for _, parte := range strings.Split(rel, string(filepath.Separator)) {
				if strings.EqualFold(parte, "mods") {
					dentroMods = true
					break
				}
			}
			declarado := candidatoPerfil(d.Name(), true)
			if !declarado && (!dentroMods || ext != "" && ext != ".disabled" && ext != ".old" && ext != ".bak" && ext != ".dat" && ext != ".bin") {
				return nil
			}
			clave := strings.ToLower(filepath.Clean(ruta))
			if rutasVistas[clave] {
				return nil
			}
			f, err := archivoPerfil(root, rel, false)
			if err != nil {
				errores++
				return nil
			}
			fi, err := f.Stat()
			if err != nil {
				f.Close()
				errores++
				return nil
			}
			if fi.Size() > maxArchivo {
				errores++
				f.Close()
				return nil
			}
			if !declarado {
				if fi.Size() < 1024 || fi.Size() > maxCandidato {
					f.Close()
					return nil
				}
				var firma [4]byte
				n, _ := f.ReadAt(firma[:], 0)
				if n != len(firma) || string(firma[:]) != "PK\x03\x04" {
					f.Close()
					return nil
				}
			}
			if analizados >= maxAnalizados {
				f.Close()
				tope = true
				motivos = append(motivos, "limite de 2000 jars analizados alcanzado; revision parcial")
				s.Estado = "parcial"
				return filepath.SkipAll
			}
			if fi.Size() > int64(maxBytes)-bytesLeidos {
				f.Close()
				tope = true
				motivos = append(motivos, "limite de 1 GiB de archivos analizados alcanzado; revision parcial")
				s.Estado = "parcial"
				return filepath.SkipAll
			}
			bytesLeidos += fi.Size()
			analizados++
			info, err := jarinfo.AnalizarAbierto(f, ruta)
			f.Close()
			if err != nil {
				errores++
				return nil
			}
			errores += len(info.Errores)
			anotarMods(info)
			creado, modificado, accedido := fechasJar(fi)
			hallados = append(hallados, JarEncontrado{
				Info:       info,
				Origen:     r.origen,
				Estado:     "presente_en_disco",
				Creado:     creado,
				Modificado: modificado,
				Accedido:   accedido,
			})
			rutasVistas[clave] = true
			return nil
		})
		root.Close()
	}

	// Jars que un proceso Java abierto usa con -jar o -javaagent.
	for _, r := range jarsDeProcesos {
		repetido := false
		for _, j := range hallados {
			repetido = repetido || strings.EqualFold(j.Ruta, r)
		}
		fi, err := estadoLocalWindows(r)
		if repetido || err != nil {
			if !repetido && err != nil && !errors.Is(err, fs.ErrNotExist) {
				errores++
			}
			continue
		}
		if !fi.Mode().IsRegular() || fi.Size() > maxArchivo {
			errores++
			continue
		}
		if fi.Size() > int64(maxBytes)-bytesLeidos {
			motivos = append(motivos, "limite de 1 GiB de archivos analizados alcanzado; revision parcial")
			s.Estado = "parcial"
			break
		}
		bytesLeidos += fi.Size()
		info, err := jarinfo.Analizar(r)
		if err != nil {
			errores++
			continue
		}
		errores += len(info.Errores)
		anotarMods(info)
		analizados++
		creado, modificado, accedido := fechasJar(fi)
		hallados = append(hallados, JarEncontrado{Info: info, Origen: "proceso java", Estado: "presente_en_disco", Creado: creado, Modificado: modificado, Accedido: accedido})
	}

	if len(homes) > 0 {
		hallados = revisarPerfil(s, homes[0], hallados)
	}

	sort.Slice(hallados, func(i, j int) bool {
		return hallados[i].Modificado.After(hallados[j].Modificado)
	})
	s.Datos = hallados

	s.add("ok", "%d JAR o ZIP del juego · %d carpetas revisadas", analizados, revisadas)
	for _, m := range motivos {
		s.add("NC", "%s", m)
	}
	if errores > 0 {
		s.Estado = "parcial"
		s.add("NC", "%d archivos o metadatos no se pudieron analizar", errores)
	}

	describirJars(s, hallados)
	return nil
}
