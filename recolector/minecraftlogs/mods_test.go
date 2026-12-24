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

func TestLeerModsOtroCargador(t *testing.T) {
	for texto, falla := range map[string]bool{
		"[10:00:00] [main/INFO]: Loading Minecraft 1.21 with Quilt Loader 0.27\n":                                                       true,
		"[10:00:00] [main/INFO]: Loading 2 mods:\n| Index | Mod | ID |\n":                                                               true,
		"[10:00:00] [main/INFO] [cpw.mods.modlauncher.Launcher/MODLAUNCHER]: ModLauncher running: args [--launchTarget, forgeclient]\n": true,
		"[10:00:00] [main/INFO] [FML]: Forge Mod Loader version 14.23.5.2860 for Minecraft 1.12.2 loading\n":                            true,
		"[10:00:00] [main/INFO]: Loading Minecraft 1.21 with Fabric Loader 0.16\n":                                                      false,
		"[10:00:00] [Render thread/INFO]: Setting user: demo\n":                                                                         false,
		"[10:00:00] [Render thread/INFO]: [CHAT] Forge Mod Loader version 14.23.5.2860 for Minecraft 1.12.2 loading\n":                  false,
	} {
		if mods, err := Leer(strings.NewReader(texto), false); len(mods) != 0 || (err != nil) != falla {
			t.Errorf("%q: %v", texto, err)
		}
	}
}

func TestHoraDeLista(t *testing.T) {
	for hilo, esperado := range map[string]string{"main": "23:59:58", "Render thread": ""} {
		log := "[23:59:58] [" + hilo + "/INFO]: Loading 1 mods:\n\t- demo 1.0\n[00:02:15] [main/INFO]: texto posterior\n"
		mods, hora, err := LeerLista(strings.NewReader(log), false)
		if err != nil || len(mods) != 1 || hora != esperado {
			t.Fatalf("hilo %s: %v %q %v", hilo, mods, hora, err)
		}
	}
}

func TestListaCortada(t *testing.T) {
	for _, fin := range []string{"", "[01:02:04] [main/INFO]: otro evento\n"} {
		linea := "[01:02:03] [main/INFO]: Loading 3 mods:\n\t- demo 1.0\n"
		mods, _, err := LeerLista(strings.NewReader(linea+fin), false)
		if err == nil || len(mods) != 1 {
			t.Fatal("lista incompleta", mods, err)
		}
	}
}
