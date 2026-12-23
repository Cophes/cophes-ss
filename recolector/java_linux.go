//go:build linux

package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"mcss/recolector/minecraftid"
)

const (
	maxArgvLinux         = 1 << 20
	ticksPorSegundoLinux = 100
)

// Directorios de juego explícitos de Minecraft activo.
var dirsActivosLinux []string

type procesoJavaLinux struct {
	PID        uint32    `json:"pid"`
	Inicio     time.Time `json:"inicio"`
	Minecraft  bool      `json:"minecraft"`
	Ruta       string    `json:"ruta"`
	JavaAgents int       `json:"agentes_java,omitempty"`
	Perfil     string    `json:"perfil"`
	dir        string
	ticks      uint64
	argv       []string
}

var procesosLinux []procesoJavaLinux

// propio indica si un proceso pertenece al usuario.
func propio(dir string) bool {
	var st syscall.Stat_t
	return syscall.Stat(dir, &st) == nil && st.Uid == uint32(os.Getuid())
}

// vigente comprueba que el PID siga siendo el mismo proceso del usuario.
func (p procesoJavaLinux) vigente() bool {
	if !propio(p.dir) {
		return false
	}
	ruta, err := os.Readlink(filepath.Join(p.dir, "exe"))
	stat, err2 := os.ReadFile(filepath.Join(p.dir, "stat"))
	ticks, ok := ticksInicioLinux(stat, p.PID)
	return err == nil && err2 == nil && ok && ruta == p.Ruta && ticks == p.ticks
}

func javaLinux(s *Seccion) error {
	dirsActivosLinux, procesosLinux = nil, nil
	observado := time.Now()
	if inicioSS.IsZero() || arranque.IsZero() || arranque.After(inicioSS) || inicioSS.After(observado.Add(time.Second)) {
		return errors.New("no se pudo validar el arranque y el inicio de la SS")
	}

	procesos, dirs, ambiguos, incompletos, err := buscarProcesosJavaLinux("/proc", uint32(os.Getuid()), arranque, observado)
	if err != nil {
		return err
	}
	lista := procesos
	if lista == nil {
		lista = []procesoJavaLinux{}
	}
	s.Datos = lista
	for _, pid := range ambiguos {
		s.Estado = "parcial"
		s.add("NC", "Java PID %d: hay indicios, pero no se pudo confirmar que sea Minecraft", pid)
	}
	for _, pid := range incompletos {
		s.Estado = "parcial"
		s.add("NC", "Java PID %d: no se pudo completar su identificación", pid)
	}
	if len(lista) == 0 {
		if len(ambiguos) == 0 && len(incompletos) == 0 {
			s.add("NC", "Minecraft no confirmado: no hay un proceso Java con argumentos reconocidos")
		}
		s.Estado = "parcial"
		return nil
	}

	for i := range lista {
		lista[i].Perfil = sinEnlaces(lista[i].Perfil)
	}
	for i := range dirs {
		dirs[i] = sinEnlaces(dirs[i])
	}
	for _, p := range lista {
		s.add("", "Minecraft PID %d · abierto %s · Java %s", p.PID, hora(p.Inicio), p.Ruta)
		describirOpciones(s, p)
	}
	dirsActivosLinux, procesosLinux = dirs, lista
	return nil
}

func buscarProcesosJavaLinux(procRoot string, uid uint32, boot, observado time.Time) ([]procesoJavaLinux, []string, []uint32, []uint32, error) {
	entradas, err := os.ReadDir(procRoot)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	var confirmados []procesoJavaLinux
	var dirs []string
	var ambiguos, incompletos []uint32
	for _, entrada := range entradas {
		pid64, err := strconv.ParseUint(entrada.Name(), 10, 32)
		if err != nil || pid64 == 0 || !entrada.IsDir() {
			continue
		}
		pid := uint32(pid64)
		dir := filepath.Join(procRoot, entrada.Name())
		info, err := os.Stat(dir)
		if err != nil {
			continue
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			continue
		}
		if st.Uid != uid {
			continue
		}

		ruta, err := os.Readlink(filepath.Join(dir, "exe"))
		if err != nil {
			continue
		}
		if !esJavaLinux(ruta) {
			continue
		}

		statAntes, err := os.ReadFile(filepath.Join(dir, "stat"))
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				incompletos = append(incompletos, pid)
			}
			continue
		}
		inicioTicks, ok := ticksInicioLinux(statAntes, pid)
		if !ok {
			incompletos = append(incompletos, pid)
			continue
		}

		argvBytes, err := leerArgvLinux(filepath.Join(dir, "cmdline"))
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				incompletos = append(incompletos, pid)
			}
			continue
		}
		argv, err := argumentosProcLinux(argvBytes)
		if err != nil {
			incompletos = append(incompletos, pid)
			continue
		}

		rutaFinal, err := os.Readlink(filepath.Join(dir, "exe"))
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				incompletos = append(incompletos, pid)
			}
			continue
		}
		statDespues, err := os.ReadFile(filepath.Join(dir, "stat"))
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				incompletos = append(incompletos, pid)
			}
			continue
		}
		finTicks, ok := ticksInicioLinux(statDespues, pid)
		if rutaFinal != ruta || !ok || inicioTicks != finTicks {
			incompletos = append(incompletos, pid)
			continue
		}
		argvFinal, err := leerArgvLinux(filepath.Join(dir, "cmdline"))
		if err != nil || !bytes.Equal(argvBytes, argvFinal) {
			incompletos = append(incompletos, pid)
			continue
		}

		identidad := minecraftid.IdentificarArgv(minecraftid.Proceso{Ruta: ruta}, argv)
		perfil := dirJuegoLinux(argv)
		if identidad.Estado == minecraftid.Ambiguo && perfil == "" && slices.Contains(argv, "org.prismlauncher.EntryPoint") {
			cwd, err := os.Readlink(filepath.Join(dir, "cwd"))
			if err == nil && instanciaPrism(cwd) {
				identidad.Estado = minecraftid.Confirmado
				perfil = cwd
			}
		}
		switch identidad.Estado {
		case minecraftid.Confirmado:
			inicio, ok := tiempoInicioLinux(inicioTicks, boot, observado)
			if !ok {
				incompletos = append(incompletos, pid)
				continue
			}
			confirmados = append(confirmados, procesoJavaLinux{
				PID: pid, Inicio: inicio, Minecraft: true, Ruta: ruta,
				JavaAgents: len(leerOpcionesJava(argv[1:]).agentes), Perfil: perfil,
				dir: dir, ticks: inicioTicks, argv: argv,
			})
			if perfil != "" {
				dirs = append(dirs, perfil)
			}
		case minecraftid.Ambiguo:
			ambiguos = append(ambiguos, pid)
		}
	}

	sort.Slice(confirmados, func(i, j int) bool { return confirmados[i].PID < confirmados[j].PID })
	dirs = normalizarDirectoriosLinux(dirs)
	sort.Strings(dirs)
	sort.Slice(ambiguos, func(i, j int) bool { return ambiguos[i] < ambiguos[j] })
	sort.Slice(incompletos, func(i, j int) bool { return incompletos[i] < incompletos[j] })
	return confirmados, dirs, ambiguos, incompletos, nil
}

func esJavaLinux(ruta string) bool {
	base := strings.TrimSuffix(filepath.Base(ruta), " (deleted)")
	return strings.EqualFold(base, "java") || strings.EqualFold(base, "javaw")
}

func leerArgvLinux(ruta string) ([]byte, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	b, err := io.ReadAll(io.LimitReader(f, maxArgvLinux+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxArgvLinux {
		return nil, errors.New("argumentos del proceso demasiado largos")
	}
	return b, nil
}

func argumentosProcLinux(b []byte) ([]string, error) {
	if len(b) == 0 || b[len(b)-1] != 0 {
		return nil, errors.New("argumentos del proceso incompletos")
	}
	partes := bytes.Split(b[:len(b)-1], []byte{0})
	if len(partes) == 0 {
		return nil, errors.New("argumentos del proceso vacíos")
	}
	args := make([]string, len(partes))
	for i := range partes {
		args[i] = string(partes[i])
	}
	return args, nil
}

func ticksInicioLinux(stat []byte, pid uint32) (uint64, bool) {
	abre := bytes.IndexByte(stat, '(')
	cierra := bytes.LastIndexByte(stat, ')')
	if abre <= 0 || cierra <= abre || cierra+1 >= len(stat) {
		return 0, false
	}
	pidStat, err := strconv.ParseUint(strings.TrimSpace(string(stat[:abre])), 10, 32)
	if err != nil || pidStat != uint64(pid) {
		return 0, false
	}
	campos := strings.Fields(string(stat[cierra+1:]))
	if len(campos) <= 19 || len(campos[0]) != 1 {
		return 0, false
	}
	ticks, err := strconv.ParseUint(campos[19], 10, 64)
	return ticks, err == nil && ticks > 0
}

func tiempoInicioLinux(ticks uint64, boot, observado time.Time) (time.Time, bool) {
	unidad := int64(time.Second / ticksPorSegundoLinux)
	if boot.IsZero() || observado.IsZero() || ticks == 0 || ticks > uint64(int64(^uint64(0)>>1)/unidad) {
		return time.Time{}, false
	}
	inicio := boot.Add(time.Duration(ticks) * time.Duration(unidad))
	if inicio.Before(boot) || inicio.After(observado.Add(time.Second)) {
		return time.Time{}, false
	}
	return inicio, true
}

func gameDirLinux(argv []string) string {
	for i, arg := range argv {
		if n := strings.IndexByte(arg, '='); n >= 0 && strings.EqualFold(arg[:n], "--gamedir") {
			return arg[n+1:]
		}
		if strings.EqualFold(arg, "--gamedir") && i+1 < len(argv) {
			return argv[i+1]
		}
	}
	return ""
}

func dirJuegoLinux(argv []string) string {
	ruta := gameDirLinux(argv)
	if ruta == "" || !filepath.IsAbs(ruta) {
		return ""
	}
	return filepath.Clean(ruta)
}

func normalizarDirectoriosLinux(dirs []string) []string {
	vistos := make(map[string]bool)
	r := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if dir == "" || vistos[dir] {
			continue
		}
		vistos[dir] = true
		r = append(r, dir)
	}
	return r
}

// instanciaPrism reconoce el directorio de trabajo de Java.
func instanciaPrism(ruta string) bool {
	if !filepath.IsAbs(ruta) || filepath.Clean(ruta) != ruta {
		return false
	}
	if base := filepath.Base(ruta); base != ".minecraft" && base != "minecraft" {
		return false
	}
	instancias := filepath.Dir(filepath.Dir(ruta))
	return filepath.Base(instancias) == "instances" && filepath.Base(filepath.Dir(instancias)) == "PrismLauncher"
}
