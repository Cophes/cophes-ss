package informe

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	pOpenClipboard   = user32.NewProc("OpenClipboard")
	pCloseClipboard  = user32.NewProc("CloseClipboard")
	pEmptyClipboard  = user32.NewProc("EmptyClipboard")
	pSetClipboard    = user32.NewProc("SetClipboardData")
	pGlobalAlloc     = kernel32.NewProc("GlobalAlloc")
	pGlobalFree      = kernel32.NewProc("GlobalFree")
	pGlobalLock      = kernel32.NewProc("GlobalLock")
	pGlobalUnlock    = kernel32.NewProc("GlobalUnlock")
	pRtlMoveMemory   = kernel32.NewProc("RtlMoveMemory")
	reRutaDeUnidad   = regexp.MustCompile(`^[A-Za-z]:\\[^":*?<>|]*$`)
	errPortapapeles  = errors.New("otro programa tiene ocupado el portapapeles, prueba otra vez")
	errRutaNoAbrible = errors.New("esa ruta no se puede abrir desde aquí")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 2
)

// copiar deja el texto en el portapapeles de Windows.
func copiar(s string) error {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for i := 0; ; i++ {
		if r, _, _ := pOpenClipboard.Call(0); r != 0 {
			break
		}
		if i == 20 {
			return errPortapapeles
		}
		time.Sleep(25 * time.Millisecond)
	}
	defer pCloseClipboard.Call()
	n := uintptr(len(u)) * 2
	h, _, err := pGlobalAlloc.Call(gmemMoveable, n)
	if h == 0 {
		return err
	}
	destino, _, err := pGlobalLock.Call(h)
	if destino == 0 {
		pGlobalFree.Call(h)
		return err
	}
	pRtlMoveMemory.Call(destino, uintptr(unsafe.Pointer(&u[0])), n)
	pGlobalUnlock.Call(h)
	pEmptyClipboard.Call()
	if r, _, err := pSetClipboard.Call(cfUnicodeText, h); r == 0 {
		pGlobalFree.Call(h)
		return err
	}
	return nil
}

// abrirCarpeta muestra el archivo seleccionado en el Explorador, o su carpeta si ya no está.
func abrirCarpeta(ruta string) error {
	if !reRutaDeUnidad.MatchString(ruta) {
		return errRutaNoAbrible
	}
	raiz, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return err
	}
	arg := `/select,"` + ruta + `"`
	if _, err := os.Lstat(ruta); err != nil {
		carpeta := carpetaExistente(ruta)
		if carpeta == "" {
			return errRutaNoAbrible
		}
		arg = `"` + carpeta + `"`
	}
	exe := filepath.Join(raiz, "explorer.exe")
	cmd := exec.Command(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + exe + `" ` + arg}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
