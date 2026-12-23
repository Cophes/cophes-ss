package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxHistorial = 16 << 20
	maxOrden     = 64 << 10
	maxRastros   = 5000
)

const (
	ordenJuego     = "borrado de mods o JAR del juego"
	ordenHistorial = "borrado del historial de comandos"
	ordenJournal   = "limpieza del journal del sistema"
	ordenPtrace    = "cambio de ptrace_scope"
	ordenPrecarga  = "bibliotecas precargadas con LD_PRELOAD o LD_AUDIT"
	ordenOtroJar   = "borrado de otros JAR"
	ordenJava      = "ejecución de un JAR o agente"
)

var ordenesRelevantes = []string{ordenJuego, ordenHistorial, ordenJournal, ordenPtrace, ordenPrecarga}

// RastroOrden: categoría de comando vista en el historial, sin el comando.
type RastroOrden struct {
	Categoria string    `json:"categoria"`
	Fuente    string    `json:"fuente"`
	Hora      time.Time `json:"hora,omitzero"`
}

// ordenes separa una línea de shell en comandos y palabras.
func ordenes(linea string) [][]string {
	var todas [][]string
	var orden []string
	var b strings.Builder
	var comilla rune
	palabra, escape := false, false
	var previo rune
	cerrar := func() {
		if palabra {
			orden = append(orden, b.String())
		}
		b.Reset()
		palabra = false
	}
	for _, c := range linea {
		anterior := previo
		previo = c
		switch {
		case escape:
			b.WriteRune(c)
			escape = false
		case c == '\\' && comilla != '\'':
			escape, palabra = true, true
		case comilla != 0:
			if c == comilla {
				comilla = 0
			} else {
				b.WriteRune(c)
			}
		case c == '\'' || c == '"':
			comilla, palabra = c, true
		case c == '#' && !palabra:
			cerrar()
			return append(todas, orden)
		case strings.ContainsRune(";|&\n()", c):
			cerrar()
			todas, orden = append(todas, orden), nil
		case c == '>' || c == '<':
			cerrar()
			if n := len(orden); anterior == c && n > 0 && orden[n-1] == string(c) {
				orden[n-1] += string(c)
			} else {
				orden = append(orden, string(c))
			}
		case c == ' ' || c == '\t' || c == '\r':
			cerrar()
		default:
			b.WriteRune(c)
			palabra = true
		}
	}
	cerrar()
	return append(todas, orden)
}

var (
	reAsignacion = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	reHistorial  = regexp.MustCompile(`(^|/)(\.bash_history|\.zsh_history|\.zhistory|fish_history)$`)
	reCarpetaMod = regexp.MustCompile(`(^|/)(mods|\.minecraft|minecraft)(/|$)`)
	opcionesSudo = map[string]bool{"-u": true, "-g": true, "-h": true, "-p": true, "-C": true, "-D": true, "-R": true, "-T": true, "-r": true, "-t": true}
	prefijos     = map[string]bool{"sudo": true, "doas": true, "env": true, "command": true, "builtin": true, "exec": true, "nohup": true, "time": true}
)

// categoriasOrden clasifica una línea de shell sin conservarla.
func categoriasOrden(linea string) []string {
	var cats []string
	marcar := func(c string) {
		if !slices.Contains(cats, c) {
			cats = append(cats, c)
		}
	}
	precarga := func(a string) {
		n, v, ok := strings.Cut(a, "=")
		if ok && v != "" && (n == "LD_PRELOAD" || n == "LD_AUDIT") {
			marcar(ordenPrecarga)
		}
		if ok && n == "HISTFILE" && (v == "" || v == "/dev/null") {
			marcar(ordenHistorial)
		}
	}
	for _, orden := range ordenes(linea) {
		var palabras []string
		for i := 0; i < len(orden); i++ {
			a := orden[i]
			if a != ">" && a != ">>" && a != "<" && a != "<<" {
				palabras = append(palabras, a)
				continue
			}
			if i++; i < len(orden) {
				if a == ">" && reHistorial.MatchString(orden[i]) {
					marcar(ordenHistorial)
				}
				if a[0] == '>' && strings.HasSuffix(orden[i], "/yama/ptrace_scope") {
					marcar(ordenPtrace)
				}
			}
		}
		orden = palabras
		previo := ""
		for len(orden) > 0 {
			a := orden[0]
			switch {
			case prefijos[filepath.Base(a)]:
				previo = filepath.Base(a)
			case reAsignacion.MatchString(a):
				precarga(a)
			case previo != "" && strings.HasPrefix(a, "-"):
				if previo == "sudo" && opcionesSudo[a] && len(orden) > 1 {
					orden = orden[1:]
				}
			default:
				previo = "."
			}
			if previo == "." {
				break
			}
			orden = orden[1:]
		}
		if len(orden) == 0 {
			continue
		}
		args := orden[1:]
		tiene := func(f func(string) bool) bool { return slices.ContainsFunc(args, f) }
		switch filepath.Base(orden[0]) {
		case "rm", "unlink", "shred", "trash", "trash-put", "gio", "truncate":
			if filepath.Base(orden[0]) == "gio" && (len(args) == 0 || args[0] != "trash") {
				break
			}
			for _, a := range args {
				a = strings.TrimRight(a, "/")
				esJar := strings.HasSuffix(strings.ToLower(a), ".jar")
				switch {
				case reHistorial.MatchString(a):
					marcar(ordenHistorial)
				case strings.HasPrefix(a, "/var/log/journal"):
					marcar(ordenJournal)
				case reCarpetaMod.MatchString(a) && (esJar || strings.HasSuffix(a, "mods") || strings.HasSuffix(a, "minecraft") || strings.HasSuffix(a, "*")):
					marcar(ordenJuego)
				case esJar:
					marcar(ordenOtroJar)
				}
			}
		case "ln":
			if tiene(reHistorial.MatchString) && slices.Contains(args, "/dev/null") {
				marcar(ordenHistorial)
			}
		case "history":
			if len(args) > 0 && (args[0] == "-c" || args[0] == "clear" || args[0] == "delete" || args[0] == "-d") {
				marcar(ordenHistorial)
			}
		case "unset":
			if slices.Contains(args, "HISTFILE") {
				marcar(ordenHistorial)
			}
		case "export":
			for _, a := range args {
				precarga(a)
			}
		case "set":
			if n := len(args); n > 2 && strings.HasPrefix(args[0], "-") && strings.Contains(args[0], "x") {
				precarga(args[n-2] + "=" + args[n-1])
			}
		case "journalctl":
			if tiene(func(a string) bool { return strings.HasPrefix(a, "--vacuum-") }) {
				marcar(ordenJournal)
			}
		case "sysctl":
			if tiene(func(a string) bool { return strings.HasPrefix(a, "kernel.yama.ptrace_scope=") }) {
				marcar(ordenPtrace)
			}
		case "tee":
			if tiene(func(a string) bool { return strings.HasSuffix(a, "/yama/ptrace_scope") }) {
				marcar(ordenPtrace)
			}
		case "java", "javaw":
			if o := leerOpcionesJava(args); len(o.agentes) > 0 || slices.Contains(args, "-jar") {
				marcar(ordenJava)
			}
		}
	}
	return cats
}

var (
	reHoraBash = regexp.MustCompile(`^#([0-9]{9,11})$`)
	reHoraZsh  = regexp.MustCompile(`^: ([0-9]{9,11}):[0-9]+;(.*)$`)
)

func horaUnix(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 || n > 1<<33 {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// leerHistorial devuelve las categorías de un historial de bash, zsh o fish.
func leerHistorial(r io.Reader, shell string) ([]RastroOrden, error) {
	var lista []RastroOrden
	var orden strings.Builder
	var cuando time.Time
	hay, recortado := false, false
	emitir := func() {
		if hay {
			for _, c := range categoriasOrden(orden.String()) {
				lista = append(lista, RastroOrden{c, shell, cuando})
			}
			if len(lista) > 2*maxRastros {
				lista, recortado = append(lista[:0], lista[len(lista)-maxRastros:]...), true
			}
		}
		orden.Reset()
		cuando, hay = time.Time{}, false
	}
	sumar := func(l string) {
		if orden.Len()+len(l) <= maxOrden {
			orden.WriteString(l)
			orden.WriteByte('\n')
		} else {
			recortado = true
		}
		hay = true
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	continua := false
	for sc.Scan() {
		l := sc.Text()
		switch shell {
		case "bash":
			if m := reHoraBash.FindStringSubmatch(l); m != nil {
				emitir()
				cuando = horaUnix(m[1])
				continue
			}
			if hay && cuando.IsZero() {
				emitir()
			}
			sumar(l)
		case "zsh":
			if !continua {
				emitir()
				if m := reHoraZsh.FindStringSubmatch(l); m != nil {
					l, cuando = m[2], horaUnix(m[1])
				}
			}
			continua = strings.HasSuffix(l, `\`)
			sumar(strings.TrimSuffix(l, `\`))
		case "fish":
			if c, ok := strings.CutPrefix(l, "- cmd: "); ok {
				emitir()
				sumar(strings.NewReplacer(`\\`, `\`, `\n`, "\n").Replace(c))
			} else if h, ok := strings.CutPrefix(l, "  when: "); ok {
				cuando = horaUnix(h)
			}
		}
	}
	emitir()
	if len(lista) > maxRastros {
		lista, recortado = lista[len(lista)-maxRastros:], true
	}
	if recortado {
		return lista, errors.Join(sc.Err(), errors.New("historial recortado"))
	}
	return lista, sc.Err()
}

func historial(s *Seccion) error {
	home, err := carpetaPersonal()
	if err != nil {
		return err
	}
	datos := sinEnlaces(os.Getenv("XDG_DATA_HOME"))
	if !filepath.IsAbs(datos) {
		datos = filepath.Join(home, ".local/share")
	}
	lista := []RastroOrden{}
	for _, h := range []struct{ shell, ruta string }{
		{"bash", filepath.Join(home, ".bash_history")},
		{"zsh", filepath.Join(home, ".zsh_history")},
		{"zsh", filepath.Join(home, ".zhistory")},
		{"fish", filepath.Join(datos, "fish/fish_history")},
	} {
		if destino, _ := os.Readlink(h.ruta); destino == "/dev/null" {
			s.add("", "historial de %s enlazado a /dev/null", h.shell)
			continue
		}
		nuevos, err := archivoHistorial(h.ruta, h.shell)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			s.Estado = "parcial"
			s.add("NC", "historial de %s · lectura incompleta", h.shell)
		} else {
			s.add("ok", "historial de %s revisado", h.shell)
		}
		lista = append(lista, nuevos...)
	}
	previas := lista
	sudo, err := ordenesSudo()
	if err != nil {
		s.Estado = "parcial"
		s.add("NC", "órdenes con sudo en el journal: %v", err)
	}
	for _, r := range sudo {
		if !slices.ContainsFunc(previas, func(p RastroOrden) bool {
			return p.Categoria == r.Categoria && p.Hora.Sub(r.Hora).Abs() < 5*time.Second
		}) {
			lista = append(lista, r)
		}
	}
	s.Datos = lista
	inicio := inicioJuegoLinux()
	if err == nil && !inicio.IsZero() && programaSistema("journalctl") != "" {
		if primero := inicioJournal(); primero.IsZero() {
			s.Estado = "parcial"
			s.add("NC", "no se pudo comprobar desde qué hora hay journal del sistema")
		} else if primero.After(inicio) {
			s.Estado = "parcial"
			s.add("NC", "el journal del sistema empieza a las %s, después de abrir Minecraft", hora(primero))
		}
	}
	describirHistorial(s, lista, inicio)
	return nil
}

func archivoHistorial(ruta, shell string) ([]RastroOrden, error) {
	f, err := abrirLocal(ruta, false)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var parcial error
	if exceso := st.Size() - maxHistorial; exceso > 0 {
		if _, err := f.Seek(exceso, io.SeekStart); err != nil {
			return nil, err
		}
		parcial = errors.New("historial demasiado largo")
	}
	lista, err := leerHistorial(f, shell)
	return lista, errors.Join(err, parcial)
}

// inicioJuegoLinux: arranque de la instancia más antigua de Minecraft abierta.
func inicioJuegoLinux() time.Time {
	var t time.Time
	for _, p := range procesosLinux {
		if t.IsZero() || p.Inicio.Before(t) {
			t = p.Inicio
		}
	}
	return t
}

func describirHistorial(s *Seccion, lista []RastroOrden, inicio time.Time) {
	type grupo struct {
		RastroOrden
		n       int
		durante bool
	}
	var grupos []*grupo
	for _, r := range lista {
		durante := !inicio.IsZero() && !r.Hora.Before(inicio) && !r.Hora.After(inicioSS) && slices.Contains(ordenesRelevantes, r.Categoria)
		i := slices.IndexFunc(grupos, func(g *grupo) bool {
			return g.Categoria == r.Categoria && g.Fuente == r.Fuente && g.durante == durante
		})
		if i < 0 {
			grupos = append(grupos, &grupo{RastroOrden: r, durante: durante})
			i = len(grupos) - 1
		}
		grupos[i].n++
		if r.Hora.After(grupos[i].Hora) {
			grupos[i].Hora = r.Hora
		}
	}
	for _, g := range grupos {
		if g.durante {
			s.alerta("MEDIA", g.Hora, nil, "%s con Minecraft abierto · %s, veces: %d", g.Categoria, g.Fuente, g.n)
			continue
		}
		cuando := "sin hora"
		if !g.Hora.IsZero() {
			cuando = "última " + g.Hora.Local().Format("02/01/2006 15:04")
		}
		s.add("", "%s · %s, veces: %d, %s", g.Categoria, g.Fuente, g.n, cuando)
	}
	if len(grupos) == 0 {
		s.add("", "sin categorías coincidentes")
	}
}

// programaSistema localiza una utilidad en las carpetas del sistema.
func programaSistema(nombre string) string {
	for _, d := range []string{"/usr/bin", "/bin", "/run/current-system/sw/bin"} {
		if st, err := os.Stat(filepath.Join(d, nombre)); err == nil && st.Mode().IsRegular() {
			return filepath.Join(d, nombre)
		}
	}
	return ""
}

func journalLegible() bool {
	id, err := os.ReadFile("/etc/machine-id")
	if err != nil {
		return false
	}
	for _, d := range []string{"/var/log/journal", "/run/log/journal"} {
		if f, err := os.Open(filepath.Join(d, strings.TrimSpace(string(id)), "system.journal")); err == nil {
			f.Close()
			return true
		}
	}
	return false
}

// inicioJournal: hora de la primera entrada legible del arranque actual.
func inicioJournal() time.Time {
	ctx, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelar()
	cmd := exec.CommandContext(ctx, programaSistema("journalctl"), "-b", "-q", "--no-pager", "-o", "short-unix")
	salida, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return time.Time{}
	}
	linea, _ := bufio.NewReader(salida).ReadString(' ')
	cancelar()
	cmd.Wait()
	segundos, _, _ := strings.Cut(linea, ".")
	return horaUnix(segundos)
}

// ordenesSudo clasifica las órdenes de sudo del usuario en el arranque actual.
func ordenesSudo() ([]RastroOrden, error) {
	exe := programaSistema("journalctl")
	if exe == "" {
		return nil, nil
	}
	if !journalLegible() {
		return nil, errors.New("sin permiso de lectura")
	}
	ctx, cancelar := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelar()
	salida, err := exec.CommandContext(ctx, exe, "-b", "-q", "--no-pager", "-o", "json", "-n", strconv.Itoa(maxRastros), "--output-fields=MESSAGE",
		"_COMM=sudo", fmt.Sprintf("_AUDIT_LOGINUID=%d", os.Getuid())).Output()
	if err != nil {
		return nil, errors.New("consulta fallida")
	}
	return leerSudo(bytes.NewReader(salida))
}

func leerSudo(r io.Reader) ([]RastroOrden, error) {
	var lista []RastroOrden
	recortado := false
	dec := json.NewDecoder(r)
	for n := 1; ; n++ {
		var e struct {
			Mensaje json.RawMessage `json:"MESSAGE"`
			Hora    string          `json:"__REALTIME_TIMESTAMP"`
		}
		if err := dec.Decode(&e); err == io.EOF {
			break
		} else if err != nil {
			return lista, errors.New("formato no reconocido")
		}
		recortado = recortado || n == maxRastros
		var texto string
		if json.Unmarshal(e.Mensaje, &texto) != nil || texto == "" || len(texto) > maxOrden {
			recortado = true
			continue
		}
		_, orden, ok := strings.Cut(texto, " ; COMMAND=")
		if !ok || len(e.Hora) < 7 {
			continue
		}
		cuando := horaUnix(e.Hora[:len(e.Hora)-6])
		for _, c := range categoriasOrden(orden) {
			lista = append(lista, RastroOrden{c, "sudo", cuando})
		}
	}
	if len(lista) > maxRastros {
		lista, recortado = lista[len(lista)-maxRastros:], true
	}
	if recortado {
		return lista, errors.New("lectura recortada")
	}
	return lista, nil
}
