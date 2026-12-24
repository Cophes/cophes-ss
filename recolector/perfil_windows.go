package main

import (
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

type raizPerfil = os.Root

func abrirPerfil(ruta string) (*raizPerfil, error) {
	if _, err := estadoLocalWindows(ruta); err != nil {
		return nil, err
	}
	return os.OpenRoot(ruta)
}

func omitirEntrada(e os.DirEntry) bool {
	if e.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return true
	}
	st, err := e.Info()
	return err != nil || remoto(st)
}

func remoto(st os.FileInfo) bool {
	a, ok := st.Sys().(*syscall.Win32FileAttributeData)
	return !ok || a.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_OFFLINE|windows.FILE_ATTRIBUTE_RECALL_ON_OPEN|windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS) != 0
}

func archivoPerfil(root *os.Root, rel string, directorio bool) (*os.File, error) {
	st, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if remoto(st) || st.IsDir() != directorio || !directorio && !st.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	return root.Open(rel)
}

func tiemposPerfil(fi os.FileInfo) (time.Time, time.Time) {
	c, _, a := fechasJar(fi)
	return c, a
}
