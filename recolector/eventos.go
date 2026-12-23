//go:build windows

package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	wevtapi       = windows.NewLazySystemDLL("wevtapi.dll")
	pEvtQuery     = wevtapi.NewProc("EvtQuery")
	pEvtNext      = wevtapi.NewProc("EvtNext")
	pEvtRender    = wevtapi.NewProc("EvtRender")
	pEvtClose     = wevtapi.NewProc("EvtClose")
	errCanalNoHay = errors.New("el registro no existe en este Windows")
)

const (
	evtQueryChannelPath      = 0x1
	evtQueryReverseDirection = 0x200
	evtRenderEventXml        = 1
	errorEvtChannelNotFound  = windows.Errno(15007)
	diasEventos              = 7
	maxEventos               = 500
)

type Evento struct {
	Canal string            `json:"canal"`
	ID    int               `json:"id"`
	Hora  time.Time         `json:"hora"`
	Datos map[string]string `json:"datos,omitempty"`
}

type xmlEvento struct {
	System struct {
		EventID     int `xml:"EventID"`
		TimeCreated struct {
			SystemTime string `xml:"SystemTime,attr"`
		} `xml:"TimeCreated"`
	} `xml:"System"`
	Data []struct {
		Name  string `xml:"Name,attr"`
		Value string `xml:",chardata"`
	} `xml:"EventData>Data"`
	UserData struct {
		Inner string `xml:",innerxml"`
	} `xml:"UserData"`
}

// consulta de eventos: canal, IDs y campos de EventData que se guardan.
type consultaEv struct {
	clave, canal string
	ids          []int
	campos       []string
}

var consultasEv = []consultaEv{
	{"seguridad_borrado", "Security", []int{1102}, nil},
	{"registro_borrado", "System", []int{104}, []string{"Channel"}},
	{"usn_borrado", "Application", []int{3079}, nil},
	{"hora_cambiada", "Security", []int{4616}, []string{"PreviousTime", "NewTime", "ProcessName", "SubjectUserName"}},
	{"servicio_inicio_cambiado", "System", []int{7040}, []string{"param1", "param2", "param3", "param4"}},
	{"servicio_nuevo", "System", []int{7045}, []string{"ServiceName", "ImagePath", "StartType", "AccountName"}},
	{"dispositivo", "Microsoft-Windows-Kernel-PnP/Configuration", []int{410}, []string{"DeviceInstanceId"}},
	{"defender", "Microsoft-Windows-Windows Defender/Operational", []int{1116, 1117, 5001, 5007},
		[]string{"Threat Name", "Path", "Action Name", "Old Value", "New Value"}},
}

var reCanal = regexp.MustCompile(`<Channel>([^<]+)</Channel>`)

// eventos: borrados de registros, cambios de hora, servicios y drivers nuevos, USB y Defender (ultimos 7 dias).
func eventos(s *Seccion) error {
	datos := map[string][]Evento{}
	fallos := 0
	for _, c := range consultasEv {
		evs, err := leerEventos(c)
		if err != nil {
			fallos++
			if len(evs) > 0 {
				datos[c.clave] = evs
			}
			s.add("NC", "%s (%s): %v", c.clave, c.canal, err)
			continue
		}
		datos[c.clave] = evs
	}
	if fallos > 0 {
		s.Estado = "parcial"
	}
	s.add("ok", "%d consultas sobre los ultimos %d dias", len(consultasEv)-fallos, diasEventos)

	for _, e := range datos["seguridad_borrado"] {
		s.alerta("ALTA", e.Hora, nil, "registro de Seguridad borrado %s (%s)", hora(e.Hora), antes(e.Hora))
	}
	for _, e := range datos["registro_borrado"] {
		s.alerta("ALTA", e.Hora, nil, "registro %q borrado %s (%s)", e.Datos["Channel"], hora(e.Hora), antes(e.Hora))
	}
	for _, e := range datos["usn_borrado"] {
		s.alerta("ALTA", e.Hora, nil,
			"diario USN borrado %s (%s)", hora(e.Hora), antes(e.Hora))

	}
	for _, e := range datos["hora_cambiada"] {
		p := strings.ToLower(e.Datos["ProcessName"])
		previa, _ := time.Parse(time.RFC3339Nano, e.Datos["PreviousTime"])
		nueva, _ := time.Parse(time.RFC3339Nano, e.Datos["NewTime"])
		salto := nueva.Sub(previa)
		if salto < 0 {
			salto = -salto
		}
		if salto > 2*time.Minute || !strings.HasSuffix(p, `\svchost.exe`) {
			s.alerta("MEDIA", e.Hora,
				[]string{e.Datos["ProcessName"]}, "hora del sistema cambiada %s por %s (salto %s)", antes(e.Hora), e.Datos["ProcessName"], salto.Round(time.Second))

		}
	}
	vigilados := map[string]bool{"pcasvc": true, "dps": true, "diagtrack": true, "sysmain": true, "eventlog": true, "bam": true}
	for _, e := range datos["servicio_inicio_cambiado"] {
		if vigilados[strings.ToLower(e.Datos["param4"])] {
			s.alerta("ALTA", e.Hora, nil,
				"inicio de %s cambiado de %s a %s %s", e.Datos["param4"], e.Datos["param2"], e.Datos["param3"], antes(e.Hora))

		}
	}
	for _, e := range datos["servicio_nuevo"] {
		nivel := ""
		if strings.HasSuffix(strings.ToLower(e.Datos["ImagePath"]), ".sys") {
			nivel = "MEDIA" // driver nuevo
		}
		s.alerta(nivel,
			e.Hora, []string{e.Datos["ImagePath"]}, "servicio nuevo %s · %s · %s", e.Datos["ServiceName"], e.Datos["ImagePath"], antes(e.Hora))

	}
	usb := 0
	for _, e := range datos["dispositivo"] {
		id := strings.ToUpper(e.Datos["DeviceInstanceId"])
		if !strings.HasPrefix(id, "USB") || e.Hora.Before(arranque.Add(5*time.Minute)) {
			continue
		}
		usb++
		nivel := ""
		if strings.HasPrefix(id, "USBSTOR") {
			nivel = "MEDIA"
		}
		if usb <= 10 {
			s.alerta(nivel,
				e.Hora, nil, "USB conectado %s: %s", antes(e.Hora), e.Datos["DeviceInstanceId"])

		}
	}
	for _, e := range datos["defender"] {
		switch e.ID {
		case 1116:
			s.alerta("MEDIA", e.Hora, []string{e.Datos["Path"]},
				"Defender detecto %s en %s %s", e.Datos["Threat Name"], e.Datos["Path"], antes(e.Hora))

		case 5001:
			s.alerta("ALTA", e.Hora, nil,
				"proteccion en tiempo real de Defender desactivada %s", antes(e.Hora))

		case 5007:
			if v := e.Datos["New Value"] + e.Datos["Old Value"]; strings.Contains(strings.ToLower(v), `\exclusions\`) {
				s.alerta("ALTA", e.Hora, nil,
					"exclusion de Defender cambiada %s: %s", antes(e.Hora), strings.TrimSpace(e.Datos["New Value"]+" "+e.Datos["Old Value"]))

			}
		}
	}
	s.Datos = datos
	return nil
}

func leerEventos(c consultaEv) ([]Evento, error) {
	var ids []string
	for _, id := range c.ids {
		ids = append(ids, fmt.Sprintf("EventID=%d", id))
	}
	q := fmt.Sprintf("*[System[(%s) and TimeCreated[timediff(@SystemTime) <= %d]]]", strings.Join(ids, " or "), int64(diasEventos)*24*3600*1000)
	r, _, e := pEvtQuery.Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(c.canal))),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(q))), evtQueryChannelPath|evtQueryReverseDirection)
	if r == 0 {
		if errors.Is(e, errorEvtChannelNotFound) {
			return nil, errCanalNoHay
		}
		return nil, e
	}
	defer pEvtClose.Call(r)
	var lista []Evento
	fallosRender := 0
	hs := make([]uintptr, 32)
	for len(lista) < maxEventos {
		var n uint32
		ok, _, e := pEvtNext.Call(r, uintptr(len(hs)), uintptr(unsafe.Pointer(&hs[0])), 2000, 0, uintptr(unsafe.Pointer(&n)))
		if ok == 0 {
			if errors.Is(e, windows.ERROR_NO_MORE_ITEMS) {
				break
			}
			return lista, e
		}
		for _, h := range hs[:n] {
			ev, err := renderizar(h, c)
			if err != nil {
				fallosRender++
			} else if len(lista) < maxEventos {
				lista = append(lista, ev)
			}
			pEvtClose.Call(h)
		}
	}
	sort.Slice(lista, func(i, j int) bool { return lista[i].Hora.After(lista[j].Hora) })
	if fallosRender > 0 {
		return lista, fmt.Errorf("%d eventos no se pudieron interpretar", fallosRender)
	}
	return lista, nil
}

func renderizar(h uintptr, c consultaEv) (Evento, error) {
	var usado, props uint32
	pEvtRender.Call(0, h, evtRenderEventXml, 0, 0, uintptr(unsafe.Pointer(&usado)), uintptr(unsafe.Pointer(&props)))
	if usado == 0 {
		return Evento{}, errors.New("evento vacio")
	}
	buf := make([]uint16, usado/2+1)
	if ok, _, e := pEvtRender.Call(0, h, evtRenderEventXml, uintptr(len(buf)*2), uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&usado)), uintptr(unsafe.Pointer(&props))); ok == 0 {
		return Evento{}, e
	}
	var x xmlEvento
	if err := xml.Unmarshal([]byte(windows.UTF16ToString(buf)), &x); err != nil {
		return Evento{}, err
	}
	ev := Evento{Canal: c.canal, ID: x.System.EventID}
	var err error
	ev.Hora, err = time.Parse(time.RFC3339Nano, x.System.TimeCreated.SystemTime)
	if err != nil {
		return Evento{}, fmt.Errorf("hora del evento no valida: %w", err)
	}
	guardar := map[string]bool{}
	for _, k := range c.campos {
		guardar[k] = true
	}
	for _, d := range x.Data {
		if guardar[d.Name] {
			if ev.Datos == nil {
				ev.Datos = map[string]string{}
			}
			valor := strings.TrimSpace(d.Value)
			if d.Name == "DeviceInstanceId" {
				valor = tipoDispositivo(valor)
			}
			ev.Datos[d.Name] = valor
		}
	}
	if m := reCanal.FindStringSubmatch(x.UserData.Inner); m != nil && guardar["Channel"] {
		ev.Datos = map[string]string{"Channel": m[1]}
	}
	return ev, nil
}

// tipoDispositivo omite el identificador individual.
func tipoDispositivo(id string) string {
	partes := strings.SplitN(id, `\`, 3)
	if len(partes) < 3 {
		return partes[0]
	}
	return partes[0] + `\` + partes[1]
}
