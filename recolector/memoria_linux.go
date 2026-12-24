package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"mcss/recolector/informe"
)

const (
	bloqueMemoria = 256 << 10
	maxMemoriaSS  = 8 << 30
	maxMapas      = 65536
)

type memoriaJuego struct {
	PID           uint32                 `json:"pid"`
	Estado        string                 `json:"estado"`
	Leidos        int64                  `json:"leidos"`
	Regiones      int                    `json:"regiones"`
	Bibliotecas   int                    `json:"bibliotecas"`
	Borradas      int                    `json:"bibliotecas_borradas"`
	JarsBorrados  int                    `json:"jar_mapeados_borrados,omitempty"`
	Intercambio   int64                  `json:"intercambio,omitempty"`
	Fallos        int                    `json:"fallos,omitempty"`
	Limite        bool                   `json:"limite,omitempty"`
	Coincidencias []informe.Coincidencia `json:"coincidencias_memoria,omitempty"`
}

type regionJuego struct{ inicio, fin int64 }

// mapasJuego selecciona memoria privada de la JVM y cuenta bibliotecas ejecutables.
func mapasJuego(r io.Reader, m *memoriaJuego) ([]regionJuego, bool) {
	sc := bufio.NewScanner(r)
	var regiones []regionJuego
	bibliotecas := map[string]bool{}
	borrados := map[string]bool{}
	jvm := false
	var anterior int64
	for n := 0; sc.Scan(); n++ {
		c := strings.Fields(sc.Text())
		if n >= maxMapas || len(c) < 5 || len(c[1]) != 4 {
			return nil, false
		}
		ini, fin, _ := strings.Cut(c[0], "-")
		a, e1 := strconv.ParseUint(ini, 16, 64)
		b, e2 := strconv.ParseUint(fin, 16, 64)
		if e1 != nil || e2 != nil || a >= b {
			return nil, false
		}
		if b > 1<<63-1 {
			continue
		}
		if int64(a) < anterior || a%uint64(os.Getpagesize()) != 0 || b%uint64(os.Getpagesize()) != 0 {
			return nil, false
		}
		anterior = int64(b)
		if len(c) > 6 && c[1][0] == 'r' && c[4] != "0" && strings.HasPrefix(c[5], "/") && c[len(c)-1] == "(deleted)" && strings.HasSuffix(strings.ToLower(c[len(c)-2]), ".jar") {
			borrados[c[3]+":"+c[4]] = true
		}
		if len(c) > 5 && c[1][2] == 'x' && strings.HasPrefix(c[5], "/") {
			nombre := strings.Join(c[5:], " ")
			base := filepath.Base(strings.TrimSuffix(nombre, " (deleted)"))
			if base == "libjvm.so" {
				jvm = true
			}
			if (strings.HasSuffix(base, ".so") || strings.Contains(base, ".so.")) && !bibliotecas[nombre] {
				bibliotecas[nombre] = true
				m.Bibliotecas++
				if strings.HasSuffix(nombre, " (deleted)") {
					m.Borradas++
				}
			}
		}
		if c[1] != "rw-p" || c[4] != "0" {
			continue
		}
		if len(c) > 5 && c[5] != "[heap]" && !strings.HasPrefix(c[5], "[anon:") {
			continue
		}
		regiones = append(regiones, regionJuego{int64(a), int64(b)})
	}
	m.JarsBorrados = len(borrados)
	m.Regiones = len(regiones)
	return regiones, jvm && sc.Err() == nil
}

type marcaJuego struct {
	ascii, ancha []byte
	indice       int
	vista        bool
}

type detectorJuego struct {
	marcas  []marcaJuego
	cuentas []informe.Coincidencia
	solape  int
}

func nuevoDetectorJuego(f *informe.Firmas) detectorJuego {
	var d detectorJuego
	if !f.ListaReal() {
		return d
	}
	for _, cl := range f.Clientes {
		vistos := map[string]bool{}
		for _, original := range cl.Memoria {
			v := strings.ToLower(strings.TrimSpace(original))
			if len(v) < 6 || len(v) > 512 || vistos[v] || strings.IndexFunc(v, func(r rune) bool { return r < 32 || r > 126 }) >= 0 {
				continue
			}
			vistos[v] = true
			ancha := make([]byte, 2*len(v))
			for i := range v {
				ancha[i*2] = v[i]
			}
			d.solape = max(d.solape, len(ancha)-1)
			d.marcas = append(d.marcas, marcaJuego{ascii: []byte(v), ancha: ancha, indice: len(d.cuentas)})
		}
		d.cuentas = append(d.cuentas, informe.Coincidencia{Cliente: cl.Nombre, Total: len(vistos)})
	}
	return d
}

// comparar acumula indicadores distintos sin extraer cadenas del juego.
func (d *detectorJuego) comparar(b []byte) {
	for i, v := range b {
		if v >= 'A' && v <= 'Z' {
			b[i] = v + 32
		}
	}
	for i := range d.marcas {
		m := &d.marcas[i]
		if !m.vista && (bytes.Contains(b, m.ascii) || bytes.Contains(b, m.ancha)) {
			m.vista = true
			d.cuentas[m.indice].Cantidad++
		}
	}
}

type presupuestoMemoria struct {
	restante int64
	fin      time.Time
}

// leerResidentes compara bloques contiguos de páginas presentes en RAM.
func leerResidentes(m *memoriaJuego, regiones []regionJuego, paginas, mem io.ReaderAt, d detectorJuego, tope *presupuestoMemoria) {
	pag := int64(os.Getpagesize())
	indice := make([]byte, 8*4096)
	buf := make([]byte, bloqueMemoria+d.solape)
	defer clear(buf)
recorrido:
	for _, r := range regiones {
		cola := 0
		for pos := r.inicio; pos < r.fin; {
			if time.Now().After(tope.fin) || tope.restante <= 0 {
				m.Limite = true
				break recorrido
			}
			tam := min(int64(len(indice)), (r.fin-pos)/pag*8)
			if tam <= 0 {
				m.Fallos++
				break
			}
			if _, err := paginas.ReadAt(indice[:tam], pos/pag*8); err != nil {
				m.Fallos++
				break
			}
			for i := int64(0); i < tam; {
				v := binary.NativeEndian.Uint64(indice[i:])
				if v>>63 == 0 {
					if v&(1<<62) != 0 {
						m.Intercambio += pag
					}
					cola = 0
					pos += pag
					i += 8
					continue
				}
				if time.Now().After(tope.fin) || tope.restante < pag {
					m.Limite = true
					break recorrido
				}
				var cantidad int64
				for i < tam && cantidad+pag <= min(int64(bloqueMemoria), tope.restante) && binary.NativeEndian.Uint64(indice[i:])>>63 != 0 {
					cantidad += pag
					i += 8
				}
				if cantidad == 0 {
					m.Limite = true
					break recorrido
				}
				n, err := mem.ReadAt(buf[cola:cola+int(cantidad)], pos)
				m.Leidos += int64(n)
				tope.restante -= cantidad
				pos += cantidad
				b := buf[:cola+n]
				d.comparar(b)
				if err != nil || int64(n) != cantidad {
					cola = 0
					m.Fallos++
					if m.Fallos >= 32 {
						break recorrido
					}
				} else {
					cola = min(len(b), d.solape)
					copy(buf[:cola], b[len(b)-cola:])
				}
			}
		}
	}
	for _, c := range d.cuentas {
		if c.Cantidad > 0 {
			m.Coincidencias = append(m.Coincidencias, c)
		}
	}
	switch {
	case m.Leidos == 0 && m.Limite:
		m.Estado = "limite"
	case m.Leidos == 0 && m.Fallos > 0:
		m.Estado = "error"
	case m.Leidos == 0:
		m.Estado = "sin_regiones"
	case m.Fallos > 0 || m.Limite || m.Intercambio > 0:
		m.Estado = "parcial"
	default:
		m.Estado = "completa"
	}
}

// mismoJuego valida la identidad de la instancia observada en JAVAW.
func mismoJuego(p procesoJavaLinux) bool {
	if !p.Minecraft || !esJavaLinux(p.Ruta) || p.dir != "/proc/"+strconv.FormatUint(uint64(p.PID), 10) || !p.vigente() {
		return false
	}
	raw, err := leerArgvLinux(filepath.Join(p.dir, "cmdline"))
	if err != nil {
		return false
	}
	args, err := argumentosProcLinux(raw)
	return err == nil && slices.Equal(args, p.argv)
}

func estadoMemoria(err error) string {
	if errors.Is(err, os.ErrPermission) {
		return "sin_permiso"
	}
	if errors.Is(err, os.ErrNotExist) {
		return "cambio"
	}
	return "error"
}

func revisarMemoriaJuego(p procesoJavaLinux, f *informe.Firmas, tope *presupuestoMemoria) (m memoriaJuego) {
	m.PID = p.PID
	if os.Geteuid() == 0 || os.Getuid() != os.Geteuid() {
		m.Estado = "sin_permiso"
		return
	}
	if !mismoJuego(p) {
		m.Estado = "cambio"
		return
	}
	root, err := os.OpenRoot(p.dir)
	if err != nil {
		m.Estado = estadoMemoria(err)
		return
	}
	defer root.Close()
	defer func() {
		if !mismoJuego(p) {
			m = memoriaJuego{PID: p.PID, Estado: "cambio"}
		}
	}()
	mapas, err := root.Open("maps")
	if err != nil {
		m.Estado = estadoMemoria(err)
		return
	}
	regiones, ok := mapasJuego(mapas, &m)
	mapas.Close()
	if !ok {
		m = memoriaJuego{PID: p.PID, Estado: "error"}
		return
	}
	if len(regiones) == 0 {
		m.Estado = "sin_regiones"
		return
	}
	d := nuevoDetectorJuego(f)
	if len(d.marcas) == 0 {
		m.Estado = "sin_firmas"
		return
	}
	if tope.restante <= 0 || time.Now().After(tope.fin) {
		m.Estado = "limite"
		return
	}
	mem, err := root.Open("mem")
	if err != nil {
		m.Estado = estadoMemoria(err)
		return
	}
	defer mem.Close()
	paginas, err := root.Open("pagemap")
	if err != nil {
		m.Estado = estadoMemoria(err)
		return
	}
	defer paginas.Close()
	if !mismoJuego(p) {
		m.Estado = "cambio"
		return
	}
	leerResidentes(&m, regiones, paginas, mem, d, tope)
	return
}

func memoriaLinux(s *Seccion) error {
	lista := make([]memoriaJuego, 0, len(procesosLinux))
	if len(procesosLinux) == 0 {
		s.Estado = "no_existe"
		s.add("NC", "Sin instancia confirmada de Minecraft para comprobar memoria")
	}
	if len(procesosLinux) > 0 {
		var pids []uint32
		for _, p := range procesosLinux {
			pids = append(pids, p.PID)
		}
		if !pedirMemoria(pids) {
			s.Estado = "parcial"
			s.add("NC", "Lectura de memoria omitida por decisión del usuario")
			for _, pid := range pids {
				lista = append(lista, memoriaJuego{PID: pid, Estado: "omitida"})
			}
			s.Datos = lista
			return nil
		}
	}
	f := informe.FirmasIncluidas()
	tope := presupuestoMemoria{maxMemoriaSS, time.Now().Add(20 * time.Second)}
	for _, p := range procesosLinux {
		m := revisarMemoriaJuego(p, f, &tope)
		lista = append(lista, m)
		if m.Bibliotecas > 0 {
			s.add("", "PID %d · %d bibliotecas mapeadas, %d marcadas como borradas · %d regiones privadas elegibles", m.PID, m.Bibliotecas, m.Borradas, m.Regiones)
		}
		if m.JarsBorrados > 0 {
			s.alerta("MEDIA", time.Time{}, nil, "Minecraft PID %d · %d JAR mapeados con marca de borrado. Una actualización también puede causarlo.", m.PID, m.JarsBorrados)
		}
		if m.Leidos > 0 {
			s.add("ok", "PID %d · %.1f MiB de memoria privada residente revisados", m.PID, float64(m.Leidos)/(1<<20))
		}
		if m.Estado != "completa" {
			s.Estado = "parcial"
			switch m.Estado {
			case "sin_permiso":
				motivo := "Linux no permitió leer la memoria del juego"
				if b, err := os.ReadFile("/proc/sys/kernel/yama/ptrace_scope"); err == nil && strings.TrimSpace(string(b)) == "1" {
					motivo += ". Yama restringe el acceso a procesos iniciados por otro programa"
				}
				s.add("NC", "PID %d · %s", p.PID, motivo)
			case "cambio":
				s.add("NC", "PID %d · el proceso cambió o terminó, se descartó la lectura", p.PID)
			case "sin_firmas":
				s.add("NC", "PID %d · sin indicadores de memoria disponibles", p.PID)
			case "sin_regiones":
				s.add("NC", "PID %d · sin regiones privadas residentes para comparar", p.PID)
			case "parcial", "limite":
				if m.Limite || m.Estado == "limite" {
					s.add("NC", "PID %d · se alcanzó el límite de tiempo o de bytes de memoria", p.PID)
				}
				if m.Fallos > 0 {
					s.add("NC", "PID %d · fallos al leer páginas de memoria %d", p.PID, m.Fallos)
				}
				if m.Intercambio > 0 {
					s.add("NC", "PID %d · %d KiB en intercambio sin revisar", p.PID, m.Intercambio>>10)
				}
			default:
				s.add("NC", "PID %d · no se pudo verificar la memoria de la JVM", p.PID)
			}
		}
	}
	s.Datos = lista
	return nil
}
