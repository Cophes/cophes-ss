package main

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

type raizPerfil = os.File

func abrirPerfil(ruta string) (*raizPerfil, error) { return abrirLocal(ruta, true) }

func omitirEntrada(e os.DirEntry) bool {
	return e.Type()&os.ModeSymlink != 0
}

// archivoPerfil limita la lectura al mismo montaje, sin seguir enlaces.
func archivoPerfil(root *raizPerfil, rel string, directorio bool) (*os.File, error) {
	flags := unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
	if directorio {
		flags |= unix.O_DIRECTORY
	}
	var fd int
	var err error
	raw, err := root.SyscallConn()
	if err != nil {
		return nil, err
	}
	if e := raw.Control(func(base uintptr) {
		fd, err = unix.Openat2(int(base), rel, &unix.OpenHow{Flags: uint64(flags), Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
	}); e != nil {
		return nil, e
	}
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EPERM) {
		f, e := abrirLocal(filepath.Join(root.Name(), rel), directorio)
		if e != nil {
			return nil, e
		}
		var base, actual unix.Stat_t
		if unix.Fstat(int(root.Fd()), &base) != nil || unix.Fstat(int(f.Fd()), &actual) != nil || base.Dev != actual.Dev {
			f.Close()
			return nil, unix.EXDEV
		}
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), filepath.Join(root.Name(), rel)), nil
}

func tiemposPerfil(_ os.FileInfo) (time.Time, time.Time) { return time.Time{}, time.Time{} }
