package minecraftlogs

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func escribirLog(t *testing.T, ruta string, contenido []byte) {
	t.Helper()
	if err := os.WriteFile(ruta, contenido, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLeerModsSoloListaDeInicio(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "latest.log")
	contenido := "[02:14:16] [main/INFO]: Loading 3 mods:\n" +
		"\t- fabricloader 0.20.1\n\t   \\-- dependency 1.0\n" +
		"\t- java 21\n\t- mod-prueba 1.2.3\n" +
		"[02:14:17] [Render thread/INFO]: <usuario-prueba> texto privado\n" +
		"\t- no-es-mod 99\n"
	escribirLog(t, ruta, []byte(contenido))

	mods, err := LeerMods(ruta)
	want := []Mod{{ID: "fabricloader", Version: "0.20.1"}, {ID: "java", Version: "21"}, {ID: "mod-prueba", Version: "1.2.3"}}
	if err != nil || !reflect.DeepEqual(mods, want) {
		t.Fatalf("mods=%+v, error=%v", mods, err)
	}
	if strings.Contains(strings.Join([]string{mods[0].ID, mods[1].ID, mods[2].ID}, " "), "texto privado") {
		t.Fatal("se conservó contenido ajeno a la lista de mods")
	}
}

func TestLeerModsGzip(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "latest.log.gz")
	var comprimido bytes.Buffer
	gz := gzip.NewWriter(&comprimido)
	_, _ = gz.Write([]byte("[02:14:16] [main/INFO]: Loading 1 mods:\n\t- mod-prueba 1.0\n"))
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	escribirLog(t, ruta, comprimido.Bytes())
	mods, err := LeerMods(ruta)
	if err != nil || !reflect.DeepEqual(mods, []Mod{{ID: "mod-prueba", Version: "1.0"}}) {
		t.Fatalf("mods=%+v, error=%v", mods, err)
	}
}

func TestLeerModsIncompleta(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "latest.log")
	contenido := "[02:14:16] [main/INFO]: Loading 2 mods:\n\t- mod-prueba 1.0\n" + strings.Repeat("\t   nested\n", maxLineas)
	escribirLog(t, ruta, []byte(contenido))
	if mods, err := LeerMods(ruta); err == nil || !reflect.DeepEqual(mods, []Mod{{ID: "mod-prueba", Version: "1.0"}}) {
		t.Fatalf("mods=%+v, error=%v", mods, err)
	}
}
