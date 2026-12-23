//go:build windows

package main

import (
	"errors"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

type Servicio struct {
	Nombre        string     `json:"nombre"`
	Estado        string     `json:"estado"`
	Inicio        string     `json:"inicio"`
	PID           uint32     `json:"pid,omitempty"`
	ProcesoInicio *time.Time `json:"proceso_inicio,omitempty"`
}

var (
	tiposInicio = map[uint32]string{0: "boot", 1: "system", 2: "auto", 3: "manual", 4: "deshabilitado"}
	estados     = map[svc.State]string{svc.Stopped: "detenido", svc.StartPending: "iniciando", svc.StopPending: "deteniendose",
		svc.Running: "en marcha", svc.ContinuePending: "reanudando", svc.PausePending: "pausando", svc.Paused: "pausado"}
)

// servicios: los que guardan rastros en memoria y se reiniciaron despues del arranque.
func servicios(s *Seccion) error {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(m)

	var lista []Servicio
	for _, n := range []string{"PcaSvc", "DPS", "DiagTrack", "SysMain", "EventLog", "bam"} {
		h, err := windows.OpenService(m, windows.StringToUTF16Ptr(n), windows.SERVICE_QUERY_STATUS|windows.SERVICE_QUERY_CONFIG)
		if err != nil {
			if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
				s.add("", "%s no aparece instalado", n)
				continue
			}
			s.Estado = "parcial"
			s.add("NC", "%s no se pudo consultar: %v", n, err)
			continue
		}
		sv := &mgr.Service{Name: n, Handle: h}
		st, err1 := sv.Query()
		cfg, err2 := sv.Config()
		sv.Close()
		if err1 != nil || err2 != nil {
			s.Estado = "parcial"
			s.add("NC", "%s no se pudo consultar: %v %v", n, err1, err2)
			continue
		}
		x := Servicio{Nombre: n, Estado: estados[st.State], Inicio: tiposInicio[cfg.StartType], PID: st.ProcessId}
		if cfg.DelayedAutoStart {
			x.Inicio += " (retrasado)"
		}
		if t, ok := inicioProceso(st.ProcessId); ok {
			x.ProcesoInicio = &t
		}
		lista = append(lista, x)
		s.add("", "%s · estado %s · inicio %s", n, x.Estado, x.Inicio)
		if x.ProcesoInicio != nil {
			s.add("", "%s: proceso actual (PID %d) iniciado %s", n, x.PID, hora(*x.ProcesoInicio))
		}
	}
	s.Datos = lista
	return nil
}

func inicioProceso(pid uint32) (time.Time, bool) {
	if pid == 0 {
		return time.Time{}, false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return time.Time{}, false
	}
	defer windows.CloseHandle(h)
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &u) != nil {
		return time.Time{}, false
	}
	return time.Unix(0, c.Nanoseconds()), true
}
