//go:build windows

package main

import (
	"encoding/binary"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	fsctlQueryUSN = 0x000900F4
	fsctlReadUSN  = 0x000900BB

	razonBorrado  = 0x00000200
	razonRenViejo = 0x00001000
	razonRenNuevo = 0x00002000
	razonCierre   = 0x80000000
)

var extVigiladas = map[string]bool{".jar": true, ".exe": true, ".dll": true, ".zip": true, ".rar": true, ".bat": true, ".ps1": true}

// registroUSN es un registro crudo del diario.
type registroUSN struct {
	frn, padre uint64
	hora       time.Time
	razon      uint32
	nombre     string
}

// EventoUSN es lo que interesa: borrados y renombrados de ejecutables y archivos.
type EventoUSN struct {
	Hora         time.Time `json:"hora"`
	Tipo         string    `json:"tipo"` // eliminado, renombrado, movido
	Nombre       string    `json:"nombre"`
	NombreNuevo  string    `json:"nombre_nuevo,omitempty"`
	Carpeta      string    `json:"carpeta,omitempty"`
	CarpetaNueva string    `json:"carpeta_nueva,omitempty"` // si se movio a otra carpeta
	padre        uint64
	padrePrevio  uint64
	padreNuevo   uint64
}

func usn(s *Seccion) error {
	vol, err := windows.CreateFile(windows.StringToUTF16Ptr(`\\.\C:`), windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(vol)

	le := binary.LittleEndian
	var jd [80]byte
	var n uint32
	if err := windows.DeviceIoControl(vol, fsctlQueryUSN, nil, 0, &jd[0], uint32(len(jd)), &n, nil); err != nil {
		return err
	}
	id, primero, siguiente := le.Uint64(jd[0:]), max(le.Uint64(jd[8:]), le.Uint64(jd[24:])), le.Uint64(jd[16:])

	// READ_USN_JOURNAL_DATA_V0: StartUsn, ReasonMask, ReturnOnlyOnClose, Timeout, BytesToWaitFor, UsnJournalID.
	in := make([]byte, 40)
	le.PutUint64(in[0:], primero)
	le.PutUint32(in[8:], 0xFFFFFFFF)
	le.PutUint64(in[32:], id)
	buf := make([]byte, 1<<20)
	var regs []registroUSN
	total := 0
	noInterpretados := 0
	for {
		if err := windows.DeviceIoControl(vol, fsctlReadUSN, &in[0], uint32(len(in)), &buf[0], uint32(len(buf)), &n, nil); err != nil {
			return err
		}
		if n <= 8 {
			break
		}
		for off := uint32(8); off+60 <= n; {
			rl := le.Uint32(buf[off:])
			if rl == 0 || off+rl > n {
				break
			}
			total++
			if r, ok := parsearRegistro(buf[off : off+rl]); ok {
				regs = append(regs, r)
			} else {
				noInterpretados++
			}
			off += rl
		}
		prox := le.Uint64(buf[0:])
		le.PutUint64(in[0:], prox)
		if prox >= siguiente {
			break
		}
	}
	if noInterpretados > 0 {
		s.Estado = "parcial"
		s.add("NC", "%d registros USN no se pudieron interpretar", noInterpretados)
	}

	eventos := clasificar(regs)
	nombres := make(map[uint64]registroUSN, len(regs)) // primer nombre y carpeta de cada archivo segun el diario
	for _, r := range regs {
		if _, ok := nombres[r.frn]; !ok {
			nombres[r.frn] = r
		}
	}
	cache := map[uint64]string{}
	conteo := map[string]int{}
	recientes := map[string]int{} // eventos de la ultima hora en carpetas identificadas
	porZona := map[string]int{}   // ultima hora, resto
	for i := range eventos {
		e := &eventos[i]
		e.Carpeta = rutaCarpeta(vol, e.padre, nombres, cache)
		if strings.Contains(e.Carpeta, `\$Extend\$Deleted`) && e.padrePrevio != 0 {
			e.Carpeta = rutaCarpeta(vol, e.padrePrevio, nombres, cache)
		}
		if e.padreNuevo != 0 {
			if c := rutaCarpeta(vol, e.padreNuevo, nombres, cache); !strings.Contains(c, `\$Extend\$Deleted`) {
				e.CarpetaNueva = c
			}
		}
		marcarTrasladoPapelera(e)
		conteo[e.Tipo]++
		d := inicioSS.Sub(e.Hora)
		if d < 0 || d >= time.Hour {
			continue
		}
		if z := zona(e.Carpeta); z == "usuario" {
			recientes[e.Tipo]++
		} else {
			porZona[z]++
		}
	}

	desde := time.Time{}
	if len(regs) > 0 {
		desde = regs[0].hora
	}
	if len(regs) > 0 {
		s.add("ok", "%d registros · cubre desde %s (%s)", total, desde.Format("2006-01-02 15:04"), antes(desde))
	} else {
		s.add("ok", "el diario no devolvio registros en el rango consultado")
	}
	if c := recientes["eliminado"]; c > 0 {
		s.add("", "el diario registra %d eliminaciones de archivos vigilados en carpetas de usuario durante la ultima hora:", c)
		n := 0
		for _, e := range eventos {
			d := inicioSS.Sub(e.Hora)
			if e.Tipo == "eliminado" && d >= 0 && d < time.Hour && zona(e.Carpeta) == "usuario" {
				if n++; n <= 15 {
					s.add("", "  %s · eliminacion registrada %s", filepath.Join(e.Carpeta, e.Nombre), hora(e.Hora))
				}
			}
		}
		if n > 15 {
			s.add("", "  y %d mas (en el JSON)", n-15)
		}
	}
	if c := recientes["a_papelera"]; c > 0 {
		s.add("", "el diario registra %d renombres hacia la carpeta Papelera durante la ultima hora", c)
	}
	if len(porZona) > 0 {
		s.add("", "ultima hora, fuera de carpetas del usuario: %d en temporales, %d en sistema/programas, %d en carpetas que no se pudieron ubicar",
			porZona["temp"], porZona["sistema"], porZona["desconocida"])
	}
	s.add("", "total en el diario: %d eliminaciones, %d traslados a Papelera, %d renombrados, %d movimientos",
		conteo["eliminado"], conteo["a_papelera"], conteo["renombrado"], conteo["movido"])
	s.Datos = map[string]any{"diario_id": id, "diario_creado": nil, "primer_usn": primero, "siguiente_usn": siguiente,
		"registros": total, "eventos": eventos}
	return nil
}

func parsearRegistro(r []byte) (registroUSN, bool) {
	le := binary.LittleEndian
	var x registroUSN
	if len(r) < 8 {
		return x, false
	}
	o := 0
	switch le.Uint16(r[4:]) {
	case 2:
		if len(r) < 60 {
			return x, false
		}
		x.frn, x.padre, o = le.Uint64(r[8:]), le.Uint64(r[16:]), 24
	case 3:
		if len(r) < 76 {
			return x, false
		}
		x.frn, x.padre, o = le.Uint64(r[8:]), le.Uint64(r[24:]), 40
	default:
		return x, false
	}
	x.hora = filetime(le.Uint64(r[o+8:]))
	x.razon = le.Uint32(r[o+16:])
	nl, no := int(le.Uint16(r[o+32:])), int(le.Uint16(r[o+34:]))
	if nl%2 != 0 || no < o+36 || no+nl > len(r) {
		return x, false
	}
	u := make([]uint16, nl/2)
	for i := range u {
		u[i] = le.Uint16(r[no+2*i:])
	}
	x.nombre = string(utf16.Decode(u))
	return x, true
}

// clasificar: registra renombres, movimientos y eliminaciones de archivos vigilados.
func clasificar(regs []registroUSN) []EventoUSN {
	var ev []EventoUSN
	viejo := map[uint64]registroUSN{}
	actual, previo := map[uint64]uint64{}, map[uint64]uint64{} // carpeta actual y la anterior de cada archivo
	for _, r := range regs {
		if a, ok := actual[r.frn]; ok && a != r.padre {
			previo[r.frn] = a
		}
		actual[r.frn] = r.padre
		switch {
		case r.razon&razonRenViejo != 0:
			viejo[r.frn] = r
		case r.razon&razonRenNuevo != 0:
			v, ok := viejo[r.frn]
			if !ok {
				continue // registro repetido de la misma operacion
			}
			delete(viejo, r.frn)
			if !vigilado(v.nombre) && !vigilado(r.nombre) {
				continue
			}
			tipo := "renombrado"
			if r.nombre == v.nombre && r.padre != v.padre {
				tipo = "movido"
			}
			e := EventoUSN{Hora: r.hora, Tipo: tipo, Nombre: v.nombre, NombreNuevo: r.nombre, padre: v.padre}
			if r.padre != v.padre {
				e.padreNuevo = r.padre
			}
			ev = append(ev, e)
		case r.razon&razonBorrado != 0 && r.razon&razonCierre != 0 && vigilado(r.nombre):
			ev = append(ev, EventoUSN{Hora: r.hora, Tipo: "eliminado", Nombre: r.nombre, padre: r.padre, padrePrevio: previo[r.frn]})
		}
	}
	return ev
}

func vigilado(nombre string) bool { return extVigiladas[strings.ToLower(filepath.Ext(nombre))] }

func marcarTrasladoPapelera(e *EventoUSN) {
	destino := e.CarpetaNueva
	if destino == "" {
		destino = e.Carpeta
	}
	if (e.Tipo == "renombrado" || e.Tipo == "movido") && strings.Contains(strings.ToLower(destino), `\$recycle.bin\`) {
		e.Tipo = "a_papelera"
	}
}

// zona: "usuario", "temp", "sistema" o "desconocida".
func zona(carpeta string) string {
	c := strings.ToLower(carpeta) + `\`
	switch {
	case carpeta == "":
		return "desconocida"
	case strings.Contains(c, `\appdata\local\temp\`), strings.Contains(c, `\appdata\local\squirreltemp\`):
		return "temp"
	case strings.HasPrefix(c, `c:\windows\`), strings.HasPrefix(c, `c:\program files\`),
		strings.HasPrefix(c, `c:\program files (x86)\`), strings.HasPrefix(c, `c:\programdata\`):
		return "sistema"
	case strings.HasPrefix(c, `c:\users\`), strings.HasPrefix(c, `c:\documents and settings\`):
		return "usuario"
	}
	return "desconocida"
}

// rutaCarpeta da la ruta de una carpeta; si ya no existe, la rehace con los nombres del diario.
func rutaCarpeta(vol windows.Handle, frn uint64, nombres map[uint64]registroUSN, cache map[uint64]string) string {
	if p, ok := cache[frn]; ok {
		return p
	}
	cache[frn] = "" // corta ciclos
	p := rutaPorID(vol, frn)
	if strings.Contains(p, `\$Extend\$Deleted`) {
		p = ""
	}
	if r, ok := nombres[frn]; p == "" && ok {
		if base := rutaCarpeta(vol, r.padre, nombres, cache); base != "" {
			p = base + `\` + r.nombre
		}
	}
	cache[frn] = p
	return p
}

var pOpenFileById = windows.NewLazySystemDLL("kernel32.dll").NewProc("OpenFileById")

// rutaPorID devuelve la ruta actual de una carpeta por su numero de archivo NTFS ("" si ya no existe).
func rutaPorID(vol windows.Handle, frn uint64) string {
	var desc [24]byte // FILE_ID_DESCRIPTOR: dwSize, Type=FileIdType, FileId
	binary.LittleEndian.PutUint32(desc[0:], 24)
	binary.LittleEndian.PutUint64(desc[8:], frn)
	h, _, _ := pOpenFileById.Call(uintptr(vol), uintptr(unsafe.Pointer(&desc[0])), windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, 0, windows.FILE_FLAG_BACKUP_SEMANTICS)
	if windows.Handle(h) == windows.InvalidHandle {
		return ""
	}
	defer windows.CloseHandle(windows.Handle(h))
	buf := make([]uint16, 1024)
	n, err := windows.GetFinalPathNameByHandle(windows.Handle(h), &buf[0], uint32(len(buf)), 0)
	if err != nil || n == 0 || int(n) > len(buf) {
		return ""
	}
	return strings.TrimPrefix(windows.UTF16ToString(buf[:n]), `\\?\`)
}
