//go:build windows

package main

import (
	"encoding/binary"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type EntradaBAM struct {
	Usuario    string    `json:"usuario"`
	Ruta       string    `json:"ruta"`
	Ultima     time.Time `json:"ultima"`
	YaNoExiste bool      `json:"ya_no_existe,omitempty"`
}

// bam: ultima ejecucion de cada programa, por usuario (Windows 10 1709+).
func bam(s *Seccion) error {
	base := `SYSTEM\CurrentControlSet\Services\bam\State\UserSettings`
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, base, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		base = `SYSTEM\CurrentControlSet\Services\bam\UserSettings`
		if k, err = registry.OpenKey(registry.LOCAL_MACHINE, base, registry.ENUMERATE_SUB_KEYS); err != nil {
			return err
		}
	}
	defer k.Close()
	sids, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return err
	}
	disp := mapaDispositivos()
	var lista []EntradaBAM
	for _, sid := range sids {
		sk, err := registry.OpenKey(registry.LOCAL_MACHINE, base+`\`+sid, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		nombres, _ := sk.ReadValueNames(-1)
		usuario := nombreSID(sid)
		for _, n := range nombres {
			if n == "Version" || n == "SequenceNumber" {
				continue
			}
			v, _, err := sk.GetBinaryValue(n)
			if err != nil || len(v) < 8 {
				continue
			}
			lista = append(lista, EntradaBAM{Usuario: usuario, Ruta: traducirRuta(n, disp), Ultima: filetime(binary.LittleEndian.Uint64(v))})
		}
		sk.Close()
	}
	sort.Slice(lista, func(i, j int) bool { return lista[i].Ultima.After(lista[j].Ultima) })
	s.add("ok", "%d entradas de %d usuarios", len(lista), len(sids))
	for i, e := range lista {
		if i == 10 || inicioSS.Sub(e.Ultima) > time.Hour {
			break
		}
		s.add("", "%s · %s", e.Ruta, antes(e.Ultima))
	}
	n := 0
	for i := range lista {
		if lista[i].YaNoExiste = borradoTrasEjecutar(lista[i].Ruta); lista[i].YaNoExiste {
			n++
			avisarBorrado(s, n, lista[i].Ruta, lista[i].Ultima)
		}
	}
	s.Datos = lista
	return nil
}

// mapaDispositivos traduce \Device\HarddiskVolumeN a su letra de unidad.
func mapaDispositivos() map[string]string {
	m := map[string]string{}
	buf := make([]uint16, 1024)
	for l := 'A'; l <= 'Z'; l++ {
		letra := string(l) + ":"
		if n, err := windows.QueryDosDevice(windows.StringToUTF16Ptr(letra), &buf[0], uint32(len(buf))); err == nil && n > 0 {
			m[windows.UTF16ToString(buf)] = letra
		}
	}
	return m
}

func traducirRuta(ruta string, disp map[string]string) string {
	for d, letra := range disp {
		if strings.HasPrefix(strings.ToLower(ruta), strings.ToLower(d)+`\`) {
			return letra + ruta[len(d):]
		}
	}
	return ruta
}

func nombreSID(sid string) string {
	s, err := windows.StringToSid(sid)
	if err != nil {
		return sid
	}
	cuenta, dominio, _, err := s.LookupAccount("")
	if err != nil {
		return sid
	}
	return dominio + `\` + cuenta
}
