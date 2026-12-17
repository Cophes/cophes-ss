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

	"mcss/recolector/jarinfo"
)

type JarEncontrado struct {
	*jarinfo.Info
	Origen     string    `json:"origen"`
	Estado     string    `json:"estado"`
	Creado     time.Time `json:"creado"`
	Modificado time.Time `json:"modificado"`
	Accedido   time.Time `json:"accedido"`
}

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
		{"descargas", filepath.Join(p, "Downloads"), 3},
		{"escritorio", filepath.Join(p, "Desktop"), 3},
		{"temp", filepath.Join(p, "AppData", "Local", "Temp"), 1},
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

func jars(s *Seccion) error {
	const (
		maxVisitados  = 20000
		maxAnalizados = 2000
		maxArchivo    = 512 << 20
		maxCandidato  = 64 << 20
		maxBytes      = 1 << 30
	)
	modsPresentes = make(map[string]bool)
	saltar := map[string]bool{
		"libraries": true, "assets": true, "versions": true, "saves": true,
		"screenshots": true, "logs": true, "crash-reports": true, "natives": true,
		"runtime": true, "jre": true, "node_modules": true, ".git": true,
	}
	descartar := map[string]bool{
		".docx": true, ".xlsx": true, ".pptx": true, ".odt": true, ".ods": true, ".odp": true,
		".epub": true, ".apk": true, ".ipa": true, ".xpi": true, ".crx": true, ".msix": true,
		".appx": true, ".nupkg": true, ".whl": true, ".vsix": true,
	}

	var (
		hallados       []JarEncontrado
		motivos        []string
		erroresDetalle []string
		raices         int
		analizados     int
		errores        int
		bytesLeidos    int64
		tope           bool
	)
	agregarError := func(ruta string, err error) {
		errores++
		if len(erroresDetalle) < 10 {
			erroresDetalle = append(erroresDetalle, ruta+": "+err.Error())
		}
	}
	agregarErroresInfo := func(ruta string, lista []string) {
		for _, err := range lista {
			errores++
			if len(erroresDetalle) < 10 {
				erroresDetalle = append(erroresDetalle, ruta+": "+err)
			}
		}
	}

	for _, p := range perfiles() {
		for _, r := range raicesJars(p) {
			if tope {
				break
			}
			st, err := os.Stat(r.ruta)
			if err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					agregarError(r.ruta, err)
				}
				continue
			}
			if !st.IsDir() {
				continue
			}
			raices++
			visitados := 0
			_ = filepath.WalkDir(r.ruta, func(ruta string, d fs.DirEntry, err error) error {
				if err != nil {
					agregarError(ruta, err)
					return nil
				}
				if ruta == r.ruta {
					return nil
				}
				if d.IsDir() {
					if d.Type()&fs.ModeSymlink != 0 || d.Type()&os.ModeIrregular != 0 || saltar[strings.ToLower(d.Name())] {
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
				if descartar[ext] {
					return nil
				}
				fi, err := d.Info()
				if err != nil {
					agregarError(ruta, err)
					return nil
				}
				if fi.Size() > maxArchivo {
					return nil
				}
				if ext != ".jar" && ext != ".zip" {
					if fi.Size() < 1024 || fi.Size() > maxCandidato || !jarinfo.EsZip(ruta) {
						return nil
					}
				}
				if analizados >= maxAnalizados {
					tope = true
					motivos = append(motivos, "limite de 2000 jars analizados alcanzado; revision parcial")
					s.Estado = "parcial"
					return filepath.SkipAll
				}
				if fi.Size() > int64(maxBytes)-bytesLeidos {
					tope = true
					motivos = append(motivos, "limite de 1 GiB de archivos analizados alcanzado; revision parcial")
					s.Estado = "parcial"
					return filepath.SkipAll
				}
				bytesLeidos += fi.Size()
				analizados++
				info, err := jarinfo.Analizar(ruta)
				if err != nil {
					agregarError(ruta, err)
					return nil
				}
				if len(info.Errores) > 0 {
					agregarErroresInfo(ruta, info.Errores)
				}
				for _, mod := range info.Mods {
					if mod.ID != "" {
						modsPresentes[strings.ToLower(mod.ID)] = true
					}
				}
				privado := r.origen == "descargas" || r.origen == "escritorio" || r.origen == "temp"
				if privado && info.Clases == 0 && len(info.Mods) == 0 && len(info.Manifiesto) == 0 {
					return nil
				}
				creado, modificado, accedido := fechasJar(fi)
				hallados = append(hallados, JarEncontrado{
					Info:       info,
					Origen:     r.origen,
					Estado:     "presente_en_disco",
					Creado:     creado,
					Modificado: modificado,
					Accedido:   accedido,
				})
				return nil
			})
		}
	}

	// Jars que un proceso Java abierto usa con -jar o -javaagent.
	for _, r := range jarsDeProcesos {
		repetido := false
		for _, j := range hallados {
			repetido = repetido || strings.EqualFold(j.Ruta, r)
		}
		fi, err := os.Stat(r)
		if repetido || err != nil {
			if !repetido && err != nil && !errors.Is(err, fs.ErrNotExist) {
				agregarError(r, err)
			}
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
			agregarError(r, err)
			continue
		}
		if len(info.Errores) > 0 {
			agregarErroresInfo(r, info.Errores)
		}
		for _, mod := range info.Mods {
			if mod.ID != "" {
				modsPresentes[strings.ToLower(mod.ID)] = true
			}
		}
		analizados++
		creado, modificado, accedido := fechasJar(fi)
		hallados = append(hallados, JarEncontrado{Info: info, Origen: "proceso java", Estado: "presente_en_disco", Creado: creado, Modificado: modificado, Accedido: accedido})
	}

	sort.Slice(hallados, func(i, j int) bool {
		return hallados[i].Modificado.After(hallados[j].Modificado)
	})
	s.Datos = hallados

	s.add("ok", "%d jars/zips analizados · %d carpetas de launchers y usuario revisadas", analizados, raices)
	for _, m := range motivos {
		s.add("NC", "%s", m)
	}
	if errores > 0 {
		s.Estado = "parcial"
		s.add("NC", "%d archivos o metadatos no se pudieron analizar", errores)
		for _, detalle := range erroresDetalle {
			s.add("NC", "%s", detalle)
		}
	}

	agentes := []string{"Premain-Class", "Agent-Class", "Launcher-Agent-Class"}
	for _, j := range hallados {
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
			s.alerta("ALTA",
				j.Modificado, []string{j.Ruta}, "%s declara un agente Java (%s) y %d cargadores a la vez (%s)", filepath.Base(j.Ruta), strings.Join(claves, " "), len(nombres), strings.Join(nombres, ", "))

		} else if len(claves) > 0 {
			s.alerta("MEDIA",
				j.Modificado, []string{j.Ruta}, "%s declara un agente Java (%s)", filepath.Base(j.Ruta), strings.Join(claves, " "))

		}
		if j.ExtensionEnganosa && j.Clases > 0 {
			s.alerta("MEDIA", j.Modificado,
				[]string{j.Ruta}, "%s contiene clases de Java aunque su extensión es %s", filepath.Base(j.Ruta), filepath.Ext(j.Ruta))

		}
		if len(nombres) >= 2 && len(claves) == 0 {
			s.alerta("MEDIA",
				j.Modificado, []string{j.Ruta}, "%s declara %d cargadores a la vez (%s)", filepath.Base(j.Ruta), len(nombres), strings.Join(nombres, ", "))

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

	return nil
}
