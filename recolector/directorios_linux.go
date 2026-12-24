package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

const maxPerfiles = 64

type perfilJuego struct{ dir, origen string }

var perfilesLinux []perfilJuego

// carpetaPersonal devuelve la carpeta del usuario sin enlaces.
func carpetaPersonal() (string, error) {
	home, err := os.UserHomeDir()
	if err == nil {
		home, err = filepath.EvalSymlinks(home)
	}
	if err == nil && (!filepath.IsAbs(home) || filepath.Clean(home) == "/") {
		err = errors.New("directorio personal no válido")
	}
	return home, err
}

// sinEnlaces resuelve una ruta existente.
func sinEnlaces(ruta string) string {
	if real, err := filepath.EvalSymlinks(ruta); err == nil && ruta != "" {
		return real
	}
	return ruta
}

// abrirLocal descarta enlaces y abre ficheros sin bloquearse en tuberías.
func abrirLocal(ruta string, directorio bool) (*os.File, error) {
	if !filepath.IsAbs(ruta) {
		return nil, os.ErrInvalid
	}
	flags := unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
	if directorio {
		flags |= unix.O_DIRECTORY
	}
	fd, err := unix.Openat2(unix.AT_FDCWD, ruta, &unix.OpenHow{Flags: uint64(flags), Resolve: unix.RESOLVE_NO_SYMLINKS})
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EPERM) {
		fd, err = abrirPorPartes(ruta, flags)
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), ruta)
	if !directorio {
		st, err := f.Stat()
		if err != nil || !st.Mode().IsRegular() {
			f.Close()
			return nil, os.ErrInvalid
		}
	}
	return f, nil
}

func abrirPorPartes(ruta string, flags int) (int, error) {
	const dir = unix.O_PATH | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Open("/", dir, 0)
	if err != nil {
		return -1, err
	}
	partes := strings.Split(strings.TrimPrefix(filepath.Clean(ruta), "/"), "/")
	for i, n := range partes {
		modo := dir
		if i == len(partes)-1 {
			modo = flags
		}
		next, err := unix.Openat(fd, n, modo, 0)
		unix.Close(fd)
		if err != nil {
			return -1, err
		}
		fd = next
	}
	return fd, nil
}

func entradasJuego(ruta string, tope int) ([]os.DirEntry, error) {
	f, err := abrirLocal(ruta, true)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	l, err := f.ReadDir(tope + 1)
	if err == io.EOF {
		err = nil
	}
	if len(l) > tope {
		l = l[:tope]
		err = fmt.Errorf("límite de %d entradas", tope)
	}
	slices.SortFunc(l, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return l, err
}

func descubrirPerfiles(s *Seccion, home, xdg string, activos []string) []perfilJuego {
	var lista []perfilJuego
	vistos := make(map[string]bool)
	omitidos := 0
	agregar := func(ruta, origen string, activo bool) {
		ruta = filepath.Clean(ruta)
		if vistos[ruta] {
			return
		}
		if len(lista) >= maxPerfiles {
			omitidos++
			return
		}
		rel, err := filepath.Rel(home, ruta)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			omitidos++
			return
		}
		f, err := abrirLocal(ruta, true)
		if err != nil {
			if activo || !errors.Is(err, os.ErrNotExist) {
				omitidos++
			}
			return
		}
		f.Close()
		if activo {
			valido := false
			for _, d := range []string{"mods", "logs", "versions"} {
				if sub, e := abrirLocal(filepath.Join(ruta, d), true); e == nil {
					sub.Close()
					valido = true
					break
				}
			}
			if !valido {
				omitidos++
				return
			}
		}
		vistos[ruta] = true
		lista = append(lista, perfilJuego{ruta, origen})
	}
	for _, d := range activos {
		agregar(d, "instancia activa", true)
	}
	for _, ruta := range []string{".minecraft", ".var/app/com.mojang.Minecraft/.minecraft", "snap/mc-installer/common/.minecraft"} {
		agregar(filepath.Join(home, ruta), "minecraft", false)
	}
	if !filepath.IsAbs(xdg) {
		xdg = filepath.Join(home, ".local/share")
	}
	for _, r := range []struct {
		base, origen string
		prism        bool
	}{
		{filepath.Join(xdg, "PrismLauncher/instances"), "prism", true},
		{filepath.Join(home, ".var/app/org.prismlauncher.PrismLauncher/data/PrismLauncher/instances"), "prism", true},
		{filepath.Join(xdg, "ModrinthApp/profiles"), "modrinth", false},
		{filepath.Join(home, ".var/app/com.modrinth.ModrinthApp/data/ModrinthApp/profiles"), "modrinth", false},
		{filepath.Join(home, ".lunarclient/profiles"), "lunar", false},
		{filepath.Join(home, "curseforge/minecraft/Instances"), "curseforge", false},
	} {
		if rel, err := filepath.Rel(home, r.base); err != nil || !filepath.IsLocal(rel) {
			omitidos++
			continue
		}
		entradas, err := entradasJuego(r.base, maxPerfiles*2)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			omitidos++
		}
		for _, e := range entradas {
			if e.Type()&os.ModeSymlink != 0 {
				omitidos++
				continue
			}
			if !e.IsDir() {
				continue
			}
			ruta := filepath.Join(r.base, e.Name())
			if r.prism {
				agregar(filepath.Join(ruta, ".minecraft"), r.origen, false)
				agregar(filepath.Join(ruta, "minecraft"), r.origen, false)
			} else {
				agregar(ruta, r.origen, false)
			}
		}
	}
	if omitidos > 0 {
		s.Estado = "parcial"
		s.add("NC", "%d rutas de juego omitidas por permisos, enlaces o límites de lectura", omitidos)
	}
	if len(lista) == 0 {
		s.Estado = "parcial"
		s.add("NC", "No se encontró una carpeta de juego accesible en tu perfil")
	}
	return lista
}

func carpetasParaRevisar(s *Seccion) []directorioJuego {
	dirs := make([]directorioJuego, 0, len(perfilesLinux))
	for _, p := range perfilesLinux {
		dirs = append(dirs, directorioJuego{ruta: p.dir})
	}
	if len(dirs) == 0 {
		s.Estado = "no_existe"
		s.add("NC", "Sin perfiles para consultar listas de mods")
	}
	return dirs
}

func abrirLog(ruta string) (*os.File, error) { return abrirLocal(ruta, false) }

const conservarArchivosJuego = false
