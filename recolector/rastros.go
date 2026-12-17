//go:build windows

package main

import (
	"bufio"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

// Tarea programada creada en los ultimos 7 dias.
type TareaReciente struct {
	Nombre     string    `json:"nombre"`
	Creada     time.Time `json:"creada"`
	Comando    string    `json:"comando"`
	Argumentos string    `json:"argumentos,omitempty"`
}

// Historial de PowerShell de un usuario, solo con lineas de limpieza.
type HistorialPS struct {
	Usuario    string    `json:"usuario"`
	Ruta       string    `json:"ruta"`
	Tamano     int64     `json:"tamano"`
	Modificado time.Time `json:"modificado"`
	Lineas     []string  `json:"lineas_limpieza"`
}

// Clase de dispositivo de entrada y su filtro normal.
type claseEntrada struct {
	tipo   string
	clave  string
	normal string
}

var clasesEntrada = []claseEntrada{
	{"teclado", `SYSTEM\CurrentControlSet\Control\Class\{4d36e96b-e325-11ce-bfc1-08002be10318}`, "kbdclass"},
	{"raton", `SYSTEM\CurrentControlSet\Control\Class\{4d36e96f-e325-11ce-bfc1-08002be10318}`, "mouclass"},
}

type patronHistorial struct {
	categoria string
	re        *regexp.Regexp
}

var patronesLimpieza = []patronHistorial{
	{"diario USN", regexp.MustCompile(`(?i)fsutil\s+usn`)},
	{"registros de eventos", regexp.MustCompile(`(?i)wevtutil(\.exe)?\s+(cl|clear-log)`)},
	{"registros de eventos", regexp.MustCompile(`(?i)clear-eventlog`)},
	{"registros de eventos", regexp.MustCompile(`(?i)remove-eventlog`)},
	{"servicios", regexp.MustCompile(`(?i)\bsc(\.exe)?\s+(stop|config|delete)\b`)},
	{"servicios", regexp.MustCompile(`(?i)stop-service`)},
	{"servicios", regexp.MustCompile(`(?i)set-service`)},
	{"papelera", regexp.MustCompile(`(?i)clear-recyclebin`)},
	{"atributos de archivos", regexp.MustCompile(`(?i)attrib(\.exe)?\s.*\+h`)},
	{"espacio libre", regexp.MustCompile(`(?i)cipher(\.exe)?\s+/w`)},
	{"archivos vigilados", regexp.MustCompile(`(?i)(remove-item|\bdel\b|\berase\b|\brm\b|\bri\b).*\.(jar|exe|pf|dll)\b`)},
	{"Prefetch", regexp.MustCompile(`(?i)\\prefetch\\`)},
	{"copias sombra", regexp.MustCompile(`(?i)vssadmin(\.exe)?\s+delete`)},
	{"copias sombra", regexp.MustCompile(`(?i)shadowcopy\s+delete`)},
}

// rastros revisa filtros de entrada, tareas recientes e historial de PowerShell.
func rastros(s *Seccion) error {
	filtros, err := filtrosEntrada(s)
	if err != nil {
		s.Estado = "parcial"
		s.add("NC", "filtros de entrada: no se pudo leer: %v", err)
	}

	drivers, err := driversEntrada(s)
	if err != nil {
		s.Estado = "parcial"
		s.add("NC", "drivers de entrada: no se pudo leer: %v", err)
	}

	tareas, err := tareasRecientes()
	if err != nil {
		s.Estado = "parcial"
		s.add("NC", "tareas programadas: no se pudo leer: %v", err)
	}
	s.add("", "%d tareas programadas creadas en los ultimos 7 dias", len(tareas))
	mostradas := 0
	for _, t := range tareas {
		if mostradas == 10 || strings.HasPrefix(strings.ToLower(t.Nombre), `microsoft\`) {
			continue
		}
		mostradas++
		s.add("", "tarea %s · archivo creado %s", t.Nombre, antes(t.Creada))
	}

	hist, err := historialesPS()
	if err != nil {
		s.Estado = "parcial"
		s.add("NC", "historial de PowerShell: no se pudo leer: %v", err)
	}
	for _, h := range hist {
		if len(h.Lineas) > 0 {
			s.add("", "historial de PowerShell: %d categorias de patrones coinciden · archivo modificado %s", len(h.Lineas), antes(h.Modificado))
			for i, l := range h.Lineas {
				if i == 5 {
					break
				}
				s.add("", "  %s", l)
			}
		} else {
			s.add("", "historial de PowerShell: sin categorias coincidentes · archivo modificado %s", antes(h.Modificado))
		}
	}

	s.Datos = map[string]any{
		"filtros_entrada":      filtros,
		"drivers_entrada":      drivers,
		"tareas_recientes":     tareas,
		"historial_powershell": hist,
	}
	return nil
}

// filtrosEntrada lee UpperFilters de teclado y raton y marca los no estandar.
func filtrosEntrada(s *Seccion) (map[string][]string, error) {
	res := map[string][]string{}
	for _, c := range clasesEntrada {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, c.clave, registry.QUERY_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return res, err
		}
		entradas, _, err := k.GetStringsValue("UpperFilters")
		k.Close()
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return res, err
		}
		res[c.tipo] = entradas
		for _, e := range entradas {
			if !strings.EqualFold(e, c.normal) {
				s.add("", "filtro configurado para %s: %s (la lista incluye %s)", c.tipo, e, c.normal)
			}
		}
	}
	return res, nil
}

// driversEntrada avisa si hay drivers de teclado o raton instalados como servicio.
func driversEntrada(s *Seccion) ([]string, error) {
	res := []string{}
	for _, name := range []string{"keyboard", "mouse"} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+name, registry.QUERY_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return res, err
		}
		ruta, _, err := k.GetStringValue("ImagePath")
		k.Close()
		if err != nil && !errors.Is(err, registry.ErrNotExist) {
			return res, err
		}
		s.add("", "entrada del servicio %q: ImagePath %s", name, ruta)
		res = append(res, name+": "+ruta)
	}
	return res, nil
}

// tareasRecientes recorre Tasks y devuelve las creadas en los ultimos 7 dias, mas nuevas primero.
func tareasRecientes() ([]TareaReciente, error) {
	raiz := `C:\Windows\System32\Tasks`
	limite := inicioSS.Add(-7 * 24 * time.Hour)
	res := []TareaReciente{}
	err := filepath.WalkDir(raiz, func(p string, d fs.DirEntry, errW error) error {
		if errW != nil {
			if p == raiz {
				return errW
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		ft, ok := fi.Sys().(*syscall.Win32FileAttributeData)
		if !ok {
			return nil
		}
		creada := time.Unix(0, ft.CreationTime.Nanoseconds())
		if !creada.After(limite) {
			return nil
		}
		rel, _ := filepath.Rel(raiz, p)
		res = append(res, TareaReciente{
			Nombre: rel,
			Creada: creada,
		})
		return nil
	})
	sort.Slice(res, func(i, j int) bool { return res[i].Creada.After(res[j].Creada) })
	return res, err
}

// historialesPS lee el historial de cada perfil y conserva solo lineas de limpieza.
func historialesPS() ([]HistorialPS, error) {
	res := []HistorialPS{}
	var primerErr error
	for _, p := range perfiles() {
		ruta := filepath.Join(p, "AppData", "Roaming", "Microsoft", "Windows", "PowerShell", "PSReadLine", "ConsoleHost_history.txt")
		fi, err := os.Stat(ruta)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			if primerErr == nil {
				primerErr = err
			}
			continue
		}
		h := HistorialPS{Usuario: "perfil", Modificado: fi.ModTime()}
		if err := leerLimpieza(ruta, &h); err != nil && primerErr == nil {
			primerErr = err
		}
		res = append(res, h)
	}
	return res, primerErr
}

// leerLimpieza agrega a h solo las lineas que coinciden con patronesLimpieza, sin duplicados.
func leerLimpieza(ruta string, h *HistorialPS) error {
	f, err := os.Open(ruta)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	vistos := map[string]bool{}
	for sc.Scan() {
		for _, categoria := range categoriasHistorial(sc.Text()) {
			if vistos[categoria] {
				continue
			}
			vistos[categoria] = true
			h.Lineas = append(h.Lineas, categoria)
		}
	}
	return sc.Err()
}

// lineaDeLimpieza indica si la linea coincide con algun patron de limpieza.
func lineaDeLimpieza(l string) bool {
	return len(categoriasHistorial(l)) > 0
}

func categoriasHistorial(l string) []string {
	vistas := map[string]bool{}
	var categorias []string
	for _, re := range patronesLimpieza {
		if re.re.MatchString(l) && !vistas[re.categoria] {
			vistas[re.categoria] = true
			categorias = append(categorias, re.categoria)
		}
	}
	return categorias
}
