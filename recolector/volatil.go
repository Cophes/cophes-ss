//go:build windows

package main

import (
	"errors"
	"os"
	"sort"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Lo que desaparece al cerrar o reiniciar: procesos abiertos, cache DNS, ventanas ocultas a la captura y named pipes.

type ProcesoAbierto struct {
	PID      uint32    `json:"pid"`
	Padre    uint32    `json:"padre"`
	Nombre   string    `json:"nombre"`
	Ruta     string    `json:"ruta,omitempty"`
	Inicio   time.Time `json:"inicio,omitempty"`
	Sistema  bool      `json:"sistema"`            // dentro de %windir% o app de la Tienda
	Firmado  *bool     `json:"firmado,omitempty"`  // firma incrustada; solo fuera de %windir%
	Firmante string    `json:"firmante,omitempty"` // quien firmo el exe
}

func procesos(s *Seccion) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	windir := strings.ToLower(os.Getenv("WINDIR")) + `\`
	firmas := map[string]bool{}
	var lista []ProcesoAbierto
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		p := ProcesoAbierto{PID: pe.ProcessID, Padre: pe.ParentProcessID, Nombre: windows.UTF16ToString(pe.ExeFile[:])}
		if p.PID > 4 && !procesosSistema[strings.ToLower(p.Nombre)] {
			if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.PID); err == nil {
				buf := make([]uint16, windows.MAX_LONG_PATH)
				n := uint32(len(buf))
				if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
					p.Ruta = windows.UTF16ToString(buf[:n])
				}
				var c, e, k, u windows.Filetime
				if windows.GetProcessTimes(h, &c, &e, &k, &u) == nil {
					p.Inicio = time.Unix(0, c.Nanoseconds())
				}
				windows.CloseHandle(h)
			}
		}
		if p.Ruta != "" {
			r := strings.ToLower(p.Ruta)
			p.Sistema = strings.HasPrefix(r, windir) || strings.Contains(r, `\windowsapps\`)
			if !p.Sistema {
				f, ok := firmas[p.Ruta]
				if !ok {
					f = firmaValida(p.Ruta)
					firmas[p.Ruta] = f
				}
				p.Firmado = &f
				p.Firmante = firmanteDe(p.Ruta)
			}
		}
		lista = append(lista, p)
	}
	sort.Slice(lista, func(i, j int) bool { return lista[i].Inicio.After(lista[j].Inicio) })
	s.add("ok", "%d procesos abiertos", len(lista))
	n := 0
	for _, p := range lista {
		if p.Firmado == nil || *p.Firmado {
			continue
		}
		if n++; n > 25 {
			continue
		}
		s.add("", "firma sin validar: %s (PID %d) · %s · abierto %s", p.Nombre, p.PID, p.Ruta, antes(p.Inicio))
	}
	if n > 25 {
		s.add("", "y %d procesos más con firma sin validar (en el JSON)", n-25)
	}
	s.Datos = lista
	return nil
}

// Cache DNS: nombres consultados hace poco.

type dnsEntrada struct {
	siguiente *dnsEntrada
	nombre    *uint16
	tipo      uint16
	largo     uint16
	flags     uint32
}

type NombreDNS struct {
	Nombre string `json:"nombre"`
	Tipo   uint16 `json:"tipo"`
}

var (
	dnsapi                 = windows.NewLazySystemDLL("dnsapi.dll")
	pDnsGetCacheDataTable  = dnsapi.NewProc("DnsGetCacheDataTable")
	pDnsFree               = dnsapi.NewProc("DnsFree")
	user32                 = windows.NewLazySystemDLL("user32.dll")
	pGetWindowDispAffinity = user32.NewProc("GetWindowDisplayAffinity")
	pGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
)

func dns(s *Seccion) error {
	if err := pDnsGetCacheDataTable.Find(); err != nil {
		s.Estado = "no_compatible"
		return err
	}
	var primero *dnsEntrada
	if r, _, e := pDnsGetCacheDataTable.Call(uintptr(unsafe.Pointer(&primero))); r == 0 {
		if errors.Is(e, windows.ERROR_SUCCESS) {
			return errors.New("Windows no entregó la caché DNS (vacía o desactivada)")
		}
		return e
	}
	var lista []NombreDNS
	for e := primero; e != nil; {
		lista = append(lista, NombreDNS{windows.UTF16PtrToString(e.nombre), e.tipo})
		sig := e.siguiente
		pDnsFree.Call(uintptr(unsafe.Pointer(e.nombre)), 0) // DnsFreeFlat
		pDnsFree.Call(uintptr(unsafe.Pointer(e)), 0)
		e = sig
	}
	s.add("ok", "%d nombres en la caché DNS, comparación local", len(lista))
	s.Datos = lista
	return nil
}

// Ventanas visibles excluidas de la captura.

type VentanaOculta struct {
	PID      uint32 `json:"pid"`
	Proceso  string `json:"proceso"`
	Clase    string `json:"clase"`
	Afinidad uint32 `json:"afinidad"`
}

const (
	wdaMonitor            = 0x01
	wdaExcludeFromCapture = 0x11
	smCMonitors           = 80
)

func ventanas(s *Seccion) error {
	nombres, _ := nombresProcesos()
	var lista []VentanaOculta
	fallidas := 0
	cb := windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var af uint32
		if !windows.IsWindowVisible(hwnd) {
			return 1
		}
		if r, _, _ := pGetWindowDispAffinity.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&af))); r == 0 {
			fallidas++
			return 1
		}
		if af == 0 {
			return 1
		}
		var pid uint32
		windows.GetWindowThreadProcessId(hwnd, &pid)
		clase := make([]uint16, 256)
		n, _ := windows.GetClassName(hwnd, &clase[0], int32(len(clase)))
		lista = append(lista, VentanaOculta{pid, nombres[pid], windows.UTF16ToString(clase[:n]), af})
		return 1
	})
	if err := windows.EnumWindows(cb, nil); err != nil {
		return err
	}
	monitores, _, _ := pGetSystemMetrics.Call(smCMonitors)
	if monitores == 1 {
		s.add("", "1 monitor")
	} else {
		s.add("", "%d monitores", monitores)
	}
	for _, v := range lista {
		que := "excluida de la captura"
		if v.Afinidad == wdaMonitor {
			que = "visible solo en el monitor (negra en capturas)"
		}
		s.alerta("MEDIA",
			time.Time{}, nil,
			"ventana de %s (PID %d, clase %s) %s", v.Proceso, v.PID, v.Clase, que)

	}
	if fallidas > 0 {
		s.Estado = "parcial"
		s.add("NC", "%d ventanas visibles sin consultar", fallidas)
	} else if len(lista) == 0 {
		s.add("ok", "ninguna ventana visible esta oculta a la captura")
	}
	s.Datos = map[string]any{"monitores": monitores, "ocultas": lista}
	return nil
}

// canales: nombres de las named pipes abiertas.
func canales(s *Seccion) error {
	var d windows.Win32finddata
	h, err := windows.FindFirstFile(windows.StringToUTF16Ptr(`\\.\pipe\*`), &d)
	if err != nil {
		return err
	}
	defer windows.FindClose(h)
	var lista []string
	for {
		lista = append(lista, windows.UTF16ToString(d.FileName[:]))
		if windows.FindNextFile(h, &d) != nil {
			break
		}
	}
	sort.Strings(lista)
	s.add("ok", "%d canales abiertos (van al JSON)", len(lista))
	s.Datos = lista
	return nil
}
