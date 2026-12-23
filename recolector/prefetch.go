//go:build windows

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type Prefetch struct {
	Archivo     string      `json:"archivo"`
	Programa    string      `json:"programa"`
	Hash        string      `json:"hash"`
	Version     uint32      `json:"version"`
	Ejecuciones uint32      `json:"ejecuciones"`
	Ultimas     []time.Time `json:"ultimas"` // hasta 8, la primera es la mas reciente
	Cargados    []string    `json:"cargados"`
	Ruta        string      `json:"ruta,omitempty"`     // el exe con la letra de su unidad
	Existe      *bool       `json:"existe,omitempty"`   // sigue en esa ruta
	Firmante    string      `json:"firmante,omitempty"` // quien firmo el exe, si sigue ahi
}

var (
	ntdll              = windows.NewLazySystemDLL("ntdll.dll")
	pWorkSpaceSize     = ntdll.NewProc("RtlGetCompressionWorkSpaceSize")
	pDecompressBuffEx  = ntdll.NewProc("RtlDecompressBufferEx")
	errPrefetchFormato = errors.New("no es un Prefetch SCCA v30+")
)

func prefetch(s *Seccion) error {
	var valor uint64
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management\PrefetchParameters`, registry.QUERY_VALUE)
	if err == nil {
		valor, _, err = k.GetIntegerValue("EnablePrefetcher")
		k.Close()
	}
	var habilitado *uint64
	if err == nil {
		habilitado = &valor
	}
	if err != nil {
		s.Estado = "parcial"
		s.add("NC", "No se pudo consultar la configuración de Prefetch: %v", err)
	} else if prefetcherDesactivado(valor, err == nil) {
		s.Estado = "parcial"
		s.add("NC", "Windows tiene desactivado el registro de programas en Prefetch (valor %d)", valor)
	}

	archivos, err := filepath.Glob(`C:\Windows\Prefetch\*.pf`)
	if err != nil {
		return err
	}
	if len(archivos) == 0 {
		if _, err := os.ReadDir(`C:\Windows\Prefetch`); err != nil {
			return err
		}
	}
	var lista []*Prefetch
	var ocultos []string
	fallos := 0
	for _, f := range archivos {
		if st, err := os.Stat(f); err == nil {
			if a, ok := st.Sys().(*syscall.Win32FileAttributeData); ok && a.FileAttributes&(windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_ATTRIBUTE_READONLY|windows.FILE_ATTRIBUTE_SYSTEM) != 0 {
				ocultos = append(ocultos, filepath.Base(f))
			}
		}
		p, err := leerPF(f)
		if err != nil {
			fallos++
			continue
		}
		lista = append(lista, p)
	}
	s.add("ok", "%d archivos leidos", len(lista))
	if fallos > 0 {
		s.Estado = "parcial"
		s.add("NC", "%d archivos de Prefetch no se pudieron leer", fallos)
	}

	if len(ocultos) > 0 {
		s.add("", "%d archivos de Prefetch tienen atributo oculto, de solo lectura o de sistema: %s", len(ocultos), strings.Join(ocultos, " "))
	}

	sort.Slice(lista, func(i, j int) bool { return ultima(lista[i]).After(ultima(lista[j])) })
	jarsJava := jarsEnPrefetchJava(lista)
	for i, j := range jarsJava {
		if i == 10 {
			break
		}
		s.add("", "Java abrio %s (%s, ultima ejecucion %s)", j.Ruta, j.Programa, antes(j.Ultima))
	}
	for i, p := range lista {
		if i == 10 || inicioSS.Sub(ultima(p)) > time.Hour {
			break
		}
		if p.Ejecuciones == 1 {
			s.add("", "%s · %s · 1 ejecución", p.Programa, antes(ultima(p)))
		} else {
			s.add("", "%s · %s · %d ejecuciones", p.Programa, antes(ultima(p)), p.Ejecuciones)
		}
	}
	vol := volumenes()
	var borrados []string
	windir := strings.ToLower(os.Getenv("WINDIR")) + `\`
	for _, p := range lista {
		for _, c := range p.Cargados {
			if !strings.EqualFold(filepath.Base(c), p.Programa) {
				continue
			}
			p.Ruta = traducirVolumen(c, vol)
			p.Existe = existe(p.Ruta)
			if p.Existe != nil && *p.Existe && !strings.HasPrefix(strings.ToLower(p.Ruta), windir) {
				p.Firmante = firmanteDe(p.Ruta)
			}
			if borradoTrasEjecutar(p.Ruta) {
				borrados = append(borrados, p.Ruta)
				avisarBorrado(s, len(borrados), p.Ruta, ultima(p))
			}
			break
		}
	}
	s.Datos = map[string]any{"EnablePrefetcher": habilitado, "archivos": lista, "ocultos": ocultos, "jars_java": jarsJava,
		"ejecutados_ya_no_existen": borrados, "volumenes": vol}
	return nil
}

func prefetcherDesactivado(valor uint64, consultado bool) bool {
	return consultado && (valor == 0 || valor == 2)
}

type JarPrefetch struct {
	Programa string    `json:"programa"`
	Ruta     string    `json:"ruta"`
	Ultima   time.Time `json:"ultima"`
	Existe   *bool     `json:"existe,omitempty"`
}

// jarsEnPrefetchJava: los .jar que java.exe/javaw.exe tocaron al arrancar (lista ya ordenada por fecha).
func jarsEnPrefetchJava(lista []*Prefetch) []JarPrefetch {
	vol := volumenes()
	var r []JarPrefetch
	visto := map[string]bool{}
	for _, p := range lista {
		if !strings.HasPrefix(p.Programa, "JAVA") {
			continue
		}
		for _, c := range p.Cargados {
			ruta := traducirVolumen(c, vol)
			if strings.HasSuffix(strings.ToUpper(c), ".JAR") && !visto[ruta] {
				visto[ruta] = true
				r = append(r, JarPrefetch{Programa: p.Programa, Ruta: ruta, Ultima: ultima(p), Existe: existe(ruta)})
			}
		}
	}
	return r
}

var reVolumen = regexp.MustCompile(`^\\VOLUME\{[0-9a-fA-F]+-([0-9a-fA-F]{8})\}`)

// traducirVolumen cambia \VOLUME{<fecha>-<serie>} por la letra de la unidad con ese numero de serie.
func traducirVolumen(ruta string, vol map[string]string) string {
	m := reVolumen.FindStringSubmatchIndex(ruta)
	if m == nil {
		return ruta
	}
	if letra, ok := vol[strings.ToUpper(ruta[m[2]:m[3]])]; ok {
		return letra + ruta[m[1]:]
	}
	return ruta
}

// volumenes: numero de serie (8 hex en mayusculas) -> "C:".
func volumenes() map[string]string {
	m := map[string]string{}
	for l := 'A'; l <= 'Z'; l++ {
		raiz := string(l) + `:\`
		var serie uint32
		if windows.GetVolumeInformation(windows.StringToUTF16Ptr(raiz), nil, 0, &serie, nil, nil, nil, 0) == nil {
			m[fmt.Sprintf("%08X", serie)] = string(l) + ":"
		}
	}
	return m
}

// existe: nil si la ruta no tiene letra de unidad (volumen desconocido o desconectado).
func existe(ruta string) *bool {
	if len(ruta) < 3 || ruta[1] != ':' {
		return nil
	}
	_, err := os.Stat(ruta)
	if err == nil {
		e := true
		return &e
	}
	if errors.Is(err, fs.ErrNotExist) {
		e := false
		return &e
	}
	return nil
}

func ultima(p *Prefetch) time.Time {
	if len(p.Ultimas) == 0 {
		return time.Time{}
	}
	return p.Ultimas[0]
}

// leerPF lee un .pf de Windows 10/11 (version 30/31, comprimido MAM).
func leerPF(ruta string) (*Prefetch, error) {
	raw, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	b, err := descomprimirMAM(raw)
	if err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	if len(b) < 0xD4 || string(b[4:8]) != "SCCA" || le.Uint32(b) < 30 {
		return nil, errPrefetchFormato
	}
	p := &Prefetch{Archivo: filepath.Base(ruta), Version: le.Uint32(b), Programa: utf16z(b[16:76]), Hash: fmt.Sprintf("%08X", le.Uint32(b[76:]))}
	metricas := le.Uint32(b[84:])
	cadIni, cadTam := le.Uint32(b[100:]), le.Uint32(b[104:])
	for i := 0; i < 8; i++ {
		if ft := le.Uint64(b[128+8*i:]); ft != 0 {
			p.Ultimas = append(p.Ultimas, filetime(ft))
		}
	}
	// Dos variantes de la v30: la informacion del archivo mide 212 o 220 bytes.
	cuenta := 0xD0
	if metricas == 0x128 {
		cuenta = 0xC8
	}
	p.Ejecuciones = le.Uint32(b[cuenta:])
	if fin := uint64(cadIni) + uint64(cadTam); cadIni > 0 && fin <= uint64(len(b)) {
		for _, c := range strings.Split(utf16z0(b[cadIni:fin]), "\x00") {
			if c != "" {
				p.Cargados = append(p.Cargados, c)
			}
		}
	}
	return p, nil
}

// utf16z0 decodifica UTF-16LE conservando los ceros separadores.
func utf16z0(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

// descomprimirMAM: cabecera "MAM" + formato (4 = Xpress Huffman) + tamano; con el bit alto, 4 bytes de CRC32.
func descomprimirMAM(b []byte) ([]byte, error) {
	if len(b) < 8 || string(b[:3]) != "MAM" {
		return b, nil
	}
	formato := uintptr(b[3] & 0x0F)
	tam := binary.LittleEndian.Uint32(b[4:8])
	datos := b[8:]
	if b[3]&0xF0 != 0 {
		datos = b[12:]
	}
	if tam == 0 || len(datos) == 0 {
		return nil, errPrefetchFormato
	}
	var ws, frag uint32
	if r, _, _ := pWorkSpaceSize.Call(formato, uintptr(unsafe.Pointer(&ws)), uintptr(unsafe.Pointer(&frag))); r != 0 {
		return nil, fmt.Errorf("RtlGetCompressionWorkSpaceSize 0x%X", r)
	}
	trabajo := make([]byte, max(ws, frag, 1))
	out := make([]byte, tam)
	var final uint32
	r, _, _ := pDecompressBuffEx.Call(formato, uintptr(unsafe.Pointer(&out[0])), uintptr(tam),
		uintptr(unsafe.Pointer(&datos[0])), uintptr(len(datos)), uintptr(unsafe.Pointer(&final)), uintptr(unsafe.Pointer(&trabajo[0])))
	if r != 0 {
		return nil, fmt.Errorf("RtlDecompressBufferEx 0x%X", r)
	}
	return out[:final], nil
}

// borradoTrasEjecutar: programa de una carpeta del usuario que ya no esta en el disco.
func borradoTrasEjecutar(ruta string) bool {
	if len(ruta) < 3 || ruta[1] != ':' || zona(filepath.Dir(ruta)) != "usuario" ||
		strings.Contains(strings.ToLower(ruta), `\appdata\local\microsoft\`) {
		return false
	}
	if _, err := os.Stat(ruta); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	arriba := filepath.Dir(filepath.Dir(ruta))
	otra, _ := filepath.Glob(filepath.Join(arriba, "*", filepath.Base(ruta)))
	otra2, _ := filepath.Glob(filepath.Join(filepath.Dir(arriba), "*", "*", filepath.Base(ruta)))
	return len(otra)+len(otra2) == 0
}

// avisarBorrado: MEDIA si se ejecuto en las ultimas 24 h; si no, dato.
func avisarBorrado(s *Seccion, n int, ruta string, cuando time.Time) {
	if n > 15 {
		return
	}
	nivel := ""
	if d := inicioSS.Sub(cuando); d >= 0 && d < 24*time.Hour {
		nivel = "MEDIA"
	}
	s.alerta(nivel,
		cuando, []string{ruta}, "%s · ejecución registrada %s, archivo ausente en esa ruta", filepath.Base(ruta), antes(cuando))

}
