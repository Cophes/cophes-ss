package jarinfo

import (
	"archive/zip"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func escribirZip(t *testing.T, nombre string, archivos map[string]string) string {
	t.Helper()
	ruta := filepath.Join(t.TempDir(), nombre)
	f, err := os.Create(ruta)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, contenido := range archivos {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(contenido)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return ruta
}

func analizarOK(t *testing.T, ruta string) *Info {
	t.Helper()
	info, err := Analizar(ruta)
	if err != nil {
		t.Fatalf("Analizar: %v", err)
	}
	return info
}

func TestFabric(t *testing.T) {
	ruta := escribirZip(t, "fab.jar", map[string]string{
		"fabric.mod.json":  `{"id":"testmod","name":"Test","version":"1.0","entrypoints":{"main":["a.B"],"preLaunch":["a.C"]},"mixins":["a.mixins.json",{"config":"b.mixins.json","environment":"client"}]}`,
		"com/x/Main.class": "",
		"a/b.class":        "",
		"a/c.class":        "",
	})
	info := analizarOK(t, ruta)
	if info.Clases != 3 || info.ClasesUnaLetra != 2 {
		t.Errorf("clases=%d unaLetra=%d", info.Clases, info.ClasesUnaLetra)
	}
	if !reflect.DeepEqual(info.Paquetes, []string{"a", "com/x"}) {
		t.Errorf("paquetes=%v", info.Paquetes)
	}
	if len(info.Mods) != 1 {
		t.Fatalf("mods=%+v", info.Mods)
	}
	m := info.Mods[0]
	if m.Cargador != "fabric" || m.ID != "testmod" {
		t.Errorf("mod=%+v", m)
	}
	if !reflect.DeepEqual(m.Entrypoints, []string{"main", "preLaunch"}) {
		t.Errorf("entrypoints=%v", m.Entrypoints)
	}
	if !reflect.DeepEqual(m.Mixins, []string{"a.mixins.json", "b.mixins.json"}) {
		t.Errorf("mixins=%v", m.Mixins)
	}
}

func TestForge(t *testing.T) {
	toml := "modLoader=\"javafml\"\nloaderVersion=\"[47,)\"\n[[mods]]\nmodId=\"uno\"\nversion=\"1.2\"\n[[mods]]\nmodId=\"dos\"\ndisplayName=\"Dos\"\n"
	ruta := escribirZip(t, "forge.jar", map[string]string{"META-INF/mods.toml": toml})
	info := analizarOK(t, ruta)
	want := []Mod{
		{Cargador: "forge", ID: "uno", Version: "1.2"},
		{Cargador: "forge", ID: "dos", Nombre: "Dos"},
	}
	if !reflect.DeepEqual(info.Mods, want) {
		t.Errorf("mods=%+v", info.Mods)
	}
}

func TestNeoForgeTomlMetadata(t *testing.T) {
	toml := "[[mods]]\n" +
		"modId = 'mod-prueba'\n" +
		"version = '${file.jarVersion}'\n" +
		"displayName = \"Mod # prueba\" # comentario\n" +
		"[[dependencies.mod-prueba]]\nmodId = \"dependencia\"\nversionRange = \"[1,)\"\n"
	ruta := escribirZip(t, "neoforge.jar", map[string]string{"META-INF/neoforge.mods.toml": toml})
	info := analizarOK(t, ruta)
	want := []Mod{{Cargador: "neoforge", ID: "mod-prueba", Nombre: "Mod # prueba", Version: "${file.jarVersion}"}}
	if !reflect.DeepEqual(info.Mods, want) {
		t.Fatalf("mods=%+v", info.Mods)
	}
}

func TestManifest(t *testing.T) {
	mf := "Manifest-Version: 1.0\r\nPremain-Class: x.Agent\r\nAgent-Class: x.\r\n Agent\r\nCreated-By: test\r\n"
	ruta := escribirZip(t, "agent.jar", map[string]string{"META-INF/MANIFEST.MF": mf})
	info := analizarOK(t, ruta)
	want := map[string]string{"Premain-Class": "x.Agent", "Agent-Class": "x.Agent"}
	if !reflect.DeepEqual(info.Manifiesto, want) {
		t.Errorf("manifiesto=%v", info.Manifiesto)
	}
}

func TestExtensionEnganosa(t *testing.T) {
	ruta := escribirZip(t, "pack.png", map[string]string{"a.txt": "hola"})
	if !EsZip(ruta) {
		t.Error("EsZip(pack.png) = false")
	}
	info := analizarOK(t, ruta)
	if !info.ExtensionEnganosa {
		t.Error("ExtensionEnganosa = false")
	}
	txt := filepath.Join(t.TempDir(), "x.txt")
	if err := os.WriteFile(txt, []byte("texto plano"), 0o644); err != nil {
		t.Fatal(err)
	}
	if EsZip(txt) {
		t.Error("EsZip(texto) = true")
	}
	if _, err := Analizar(txt); err == nil {
		t.Error("Analizar(texto) sin error")
	}
}

func TestNativosYAnidados(t *testing.T) {
	ruta := escribirZip(t, "x.jar", map[string]string{
		"META-INF/jars/lib.jar": "",
		"natives/X.DLL":         "",
	})
	info := analizarOK(t, ruta)
	if !reflect.DeepEqual(info.Anidados, []string{"META-INF/jars/lib.jar"}) {
		t.Errorf("anidados=%v", info.Anidados)
	}
	if !reflect.DeepEqual(info.Nativos, []string{"natives/X.DLL"}) {
		t.Errorf("nativos=%v", info.Nativos)
	}
}

func TestSHA1(t *testing.T) {
	ruta := escribirZip(t, "s.jar", map[string]string{"a.class": "abc"})
	data, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum(data)
	sum256 := sha256.Sum256(data)
	info := analizarOK(t, ruta)
	if want := hex.EncodeToString(sum[:]); info.SHA1 != want {
		t.Errorf("sha1=%s want=%s", info.SHA1, want)
	}
	if want := hex.EncodeToString(sum256[:]); info.SHA256 != want {
		t.Errorf("sha256=%s want=%s", info.SHA256, want)
	}
}

func TestMcmodInfo(t *testing.T) {
	casos := []struct{ contenido, id string }{
		{`[{"modid":"a","name":"A","version":"1"}]`, "a"},
		{`{"modList":[{"modid":"b","name":"B","version":"2"}]}`, "b"},
	}
	for _, c := range casos {
		ruta := escribirZip(t, "m.jar", map[string]string{"mcmod.info": c.contenido})
		info := analizarOK(t, ruta)
		if len(info.Mods) != 1 || info.Mods[0].Cargador != "forge-legacy" || info.Mods[0].ID != c.id {
			t.Errorf("mods=%+v", info.Mods)
		}
	}
}

func TestFabricRoto(t *testing.T) {
	ruta := escribirZip(t, "roto.jar", map[string]string{"fabric.mod.json": "{"})
	info := analizarOK(t, ruta)
	if len(info.Errores) == 0 {
		t.Error("Errores vacio")
	}
}

func TestCorpus(t *testing.T) {
	dir := os.Getenv("JARINFO_CORPUS")
	if dir == "" {
		t.Skip("JARINFO_CORPUS no definido")
	}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".jar" && ext != ".zip" {
			return nil
		}
		info, err := Analizar(p)
		if err != nil {
			t.Logf("%s err=%v", filepath.Base(p), err)
			return nil
		}
		t.Logf("%s clases=%d unaLetra=%d paquetes=%d mods=%+v manif=%v err=%v",
			filepath.Base(p), info.Clases, info.ClasesUnaLetra, len(info.Paquetes), info.Mods, info.Manifiesto, info.Errores)
		return nil
	})
	if err != nil {
		t.Logf("walk: %v", err)
	}
}

func TestFabricSaltoEnTexto(t *testing.T) {
	ruta := escribirZip(t, "m.jar", map[string]string{"fabric.mod.json": "{\"id\":\"emf\",\"description\":\"linea1\nlinea2\"}"})
	info, err := Analizar(ruta)
	if err != nil || len(info.Mods) != 1 || info.Mods[0].ID != "emf" || len(info.Errores) != 0 {
		t.Fatalf("info=%+v err=%v", info, err)
	}
}

func TestFabricSoloMetadatosDeIdentificacion(t *testing.T) {
	contenido := `{"id":"mod-prueba","name":"Mod de prueba","version":"1.2","description":"texto que no se conserva","authors":["dato omitido"],"contact":{"email":"dato omitido"}}`
	ruta := escribirZip(t, "m.jar", map[string]string{"fabric.mod.json": contenido})
	info := analizarOK(t, ruta)
	b, err := json.Marshal(info.Mods)
	if err != nil {
		t.Fatal(err)
	}
	for _, omitido := range []string{"description", "authors", "contact", "dato omitido", "texto que no se conserva"} {
		if strings.Contains(string(b), omitido) {
			t.Errorf("se exportó el campo ajeno a la identificación %q: %s", omitido, b)
		}
	}
}
