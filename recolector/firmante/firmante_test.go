package firmante

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// peMinimo: cabeceras de un PE32+ sin firma.
func peMinimo() []byte {
	b := make([]byte, 0x40+24+112+16*8)
	b[0], b[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(b[0x3C:], 0x40)
	copy(b[0x40:], "PE\x00\x00")
	opt := 0x40 + 24
	binary.LittleEndian.PutUint16(b[opt:], 0x20b)
	binary.LittleEndian.PutUint32(b[opt+108:], 16)
	return b
}

func TestSinFirma(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "a.exe")
	os.WriteFile(ruta, peMinimo(), 0o600)
	if f, err := De(ruta); f != "" || err != nil {
		t.Fatalf("%q %v", f, err)
	}
	os.WriteFile(ruta, []byte("no soy un exe"), 0o600)
	if f, err := De(ruta); f != "" || err == nil {
		t.Fatalf("texto como PE: %q %v", f, err)
	}
}

func TestTablaRota(t *testing.T) {
	b := peMinimo()
	opt := 0x40 + 24
	binary.LittleEndian.PutUint32(b[opt+112+32:], uint32(len(b)))
	binary.LittleEndian.PutUint32(b[opt+112+36:], 64)
	ruta := filepath.Join(t.TempDir(), "b.exe")
	os.WriteFile(ruta, b, 0o600)
	if f, err := De(ruta); f != "" || err == nil {
		t.Fatalf("%q %v", f, err)
	}
	if f, _ := Leer([]byte{1, 2, 3}); f != "" {
		t.Fatal(f)
	}
}

// FIRMANTE_MUESTRA=<exe firmado> go test -run TestMuestra -v ./firmante/
func TestMuestra(t *testing.T) {
	ruta := os.Getenv("FIRMANTE_MUESTRA")
	if ruta == "" {
		t.Skip("sin FIRMANTE_MUESTRA")
	}
	f, err := De(ruta)
	if f == "" || err != nil {
		t.Fatalf("%q %v", f, err)
	}
	t.Logf("%s: %s", filepath.Base(ruta), f)
}
