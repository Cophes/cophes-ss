package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"mcss/recolector/informe"
)

func perfilPrueba(t testing.TB) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	anterior, activos, perfiles, mods := inicioSS, dirsActivosLinux, perfilesLinux, modsPresentes
	t.Cleanup(func() { inicioSS, dirsActivosLinux, perfilesLinux, modsPresentes = anterior, activos, perfiles, mods })
	inicioSS = time.Now()
	dirsActivosLinux = nil
	return home
}

func contenidoJar(t testing.TB, id string, n int) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, f := range []struct{ nombre, texto string }{{"fabric.mod.json", fmt.Sprintf(`{"id":%q,"version":"1.0"}`, id)}, {"demo/mod/Mod.class", strings.Repeat("x", n)}} {
		w, err := z.CreateHeader(&zip.FileHeader{Name: f.nombre, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(w, f.texto); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func crearArchivo(t testing.TB, ruta string, bytes []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(ruta), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ruta, bytes, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPerfilesLinux(t *testing.T) {
	home := perfilPrueba(t)
	rutas := []string{".minecraft", ".local/share/PrismLauncher/instances/A B/.minecraft", ".var/app/org.prismlauncher.PrismLauncher/data/PrismLauncher/instances/Lab/minecraft", ".local/share/ModrinthApp/profiles/Mod", ".lunarclient/profiles/1.20", "personalizado"}
	jar := contenidoJar(t, "ejemplo", 512)
	for _, d := range rutas {
		crearArchivo(t, filepath.Join(home, d, "mods/fabric-1.2/demo.jar"), jar)
	}
	dirsActivosLinux = []string{filepath.Join(home, "personalizado"), filepath.Join(home, ".minecraft")}
	crearArchivo(t, filepath.Join(home, ".minecraft/saves/no.jar"), jar)
	crearArchivo(t, filepath.Join(home, ".minecraft/logs/latest.log"), []byte("[11:11:11] [main/INFO]: Loading 1 mods:\n\t- ejemplo 1.0\n[chat] privado\n"))
	crearArchivo(t, filepath.Join(home, ".minecraft/mods/respaldo.jar.disabled"), jar)
	crearArchivo(t, filepath.Join(home, ".minecraft/mods/notas.txt"), []byte("privado"))
	s := &Seccion{}
	if err := jarsLinux(s); err != nil || s.Estado != "" {
		t.Fatalf("lectura %v %+v", err, s.Hallazgos)
	}
	if len(perfilesLinux) != len(rutas) || len(s.Datos.([]JarEncontrado)) != len(rutas)+1 {
		t.Fatalf("faltan instancias: %+v", perfilesLinux)
	}
	j := &Seccion{}
	if err := juego(j); err != nil || j.Estado != "" {
		t.Fatalf("logs: %v %v", err, j)
	}
	b, _ := json.Marshal(j)
	if bytes.Contains(b, []byte("privado")) || !bytes.Contains(b, []byte(`"estado_en_jars":"encontrado_en_jars_analizados"`)) || !bytes.Contains(b, []byte(`"hora_lista":"11:11:11"`)) {
		t.Fatal("contenido del registro incorrecto")
	}
}

func TestRegistrosOmitidos(t *testing.T) {
	home := perfilPrueba(t)
	for i := range maxLogs + 3 {
		crearArchivo(t, filepath.Join(home, ".minecraft/logs", fmt.Sprintf("%d.log", i)), nil)
	}
	if err := jarsLinux(&Seccion{}); err != nil {
		t.Fatal(err)
	}
	s := &Seccion{}
	if err := juego(s); err != nil || s.Estado != "parcial" || len(s.Hallazgos) == 0 || !strings.Contains(s.Hallazgos[0].Texto, "3 omitidos de los últimos 14 días") {
		t.Fatal(err, s.Hallazgos)
	}
}

func TestLimitesLinux(t *testing.T) {
	home := perfilPrueba(t)
	base := filepath.Join(home, ".minecraft")
	jar := contenidoJar(t, "mod_ficticio", 500)
	crearArchivo(t, filepath.Join(home, "otro/nunca.jar"), jar)
	crearArchivo(t, filepath.Join(base, "mods/roto.jar"), []byte("roto"))
	crearArchivo(t, filepath.Join(base, "mods/leido.jar"), jar)
	for _, ln := range []string{"logs", "mods/enlace.jar"} {
		if err := os.Symlink(filepath.Join(home, "otro"), filepath.Join(base, ln)); err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.Mkfifo(filepath.Join(base, "mods/tubo.jar"), 0600); err != nil {
		t.Fatal(err)
	}
	dirsActivosLinux = []string{t.TempDir(), home}
	s := &Seccion{}
	if err := jarsLinux(s); err != nil || s.Estado != "parcial" || len(s.Datos.([]JarEncontrado)) != 1 {
		t.Fatalf("debe ser parcial: %v %+v", err, s)
	}
	j := &Seccion{}
	if err := juego(j); err != nil || j.Estado != "parcial" {
		t.Fatal("enlace en logs sin aviso")
	}
	var b busquedaJar
	b.bytes = maxBytesLinux
	b.buscar(filepath.Join(base, "mods"), "prueba", 2)
	if len(b.candidatos) != 0 || b.omitidos == 0 {
		t.Fatal("tope de bytes ignorado")
	}
}

func TestSinPerfilLinux(t *testing.T) {
	perfilPrueba(t)
	s := &Seccion{}
	if err := jarsLinux(s); err != nil || s.Estado != "parcial" {
		t.Fatal("falta aviso por perfil ausente")
	}
}

func TestCoberturaYRutasLinux(t *testing.T) {
	now := time.Now().UTC()
	f := &informe.Firmas{Clientes: []informe.Cliente{{Nombre: "Ejemplo", Mods: []string{"prueba"}, Carpetas: []string{"carpeta-demo"}}}}
	secciones := []map[string]any{
		{"nombre": "JAVAW", "estado": "ok", "datos": []any{map[string]any{"minecraft": true, "pid": 123, "inicio": now.Add(-time.Minute), "ruta": "/usr/bin/java"}}},
		{"nombre": "JARS", "estado": "ok", "datos": []any{}},
		{"nombre": "JUEGO", "estado": "ok", "datos": []any{}},
		{"nombre": "HISTORIAL", "estado": "ok"}, {"nombre": "ENTORNO", "estado": "ok"},
	}
	analizar := func() *informe.Resultado {
		b, _ := json.Marshal(map[string]any{"plataforma": "linux", "sistema": "Linux amd64", "ss_iniciada": now, "secciones": secciones})
		r, err := informe.Analizar(b, f)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := analizar(); r.Veredicto != "SIN COINCIDENCIAS" || len(r.NoComprobado) != 0 || !strings.Contains(informe.Texto(r), "sin lectura de memoria") {
		t.Fatal("cobertura incorrecta", r)
	}
	secciones[1]["datos"] = []any{
		map[string]any{"ruta": "/perfil/mods/X.jar", "mods": []any{map[string]any{"id": "prueba"}}, "sha256": strings.Repeat("1", 64)},
		map[string]any{"ruta": "/perfil/mods/x.jar", "mods": []any{map[string]any{"id": "prueba"}}, "sha256": strings.Repeat("2", 64)},
	}
	secciones[2]["datos"] = []any{map[string]any{"ruta": "/perfil", "entradas": []any{map[string]any{"nombre": "carpeta-demo", "carpeta": true}}}}
	r := analizar()
	if len(r.Archivos) != 3 || !strings.Contains(informe.Texto(r), "/perfil/carpeta-demo") || strings.Contains(informe.Texto(r), "mismo SHA-256 en") {
		t.Fatal("se confundieron rutas", r.Archivos)
	}
	secciones = secciones[:1]
	if analizar().Veredicto != "ANÁLISIS INCOMPLETO" {
		t.Fatal("se ignoraron fuentes ausentes")
	}
}

func BenchmarkJarsLinux(b *testing.B) {
	home := perfilPrueba(b)
	jar := contenidoJar(b, "mod_de_prueba", 256<<10)
	for i := range 256 {
		crearArchivo(b, filepath.Join(home, fmt.Sprintf(".minecraft/mods/%04d.jar", i)), jar)
	}
	var lista busquedaJar
	lista.buscar(filepath.Join(home, ".minecraft/mods"), "minecraft", 2)
	for _, n := range []int{1, 2, 4} {
		b.Run(fmt.Sprintf("lectores_%d", n), func(b *testing.B) {
			b.SetBytes(lista.bytes)
			b.ReportAllocs()
			for b.Loop() {
				j, err := analizarJars(lista.candidatos, n)
				if err != 0 || len(j) != 256 {
					b.Fatal("faltan archivos")
				}
			}
		})
	}
}

func TestPersonalEnlazada(t *testing.T) {
	home := perfilPrueba(t)
	enlace := filepath.Join(t.TempDir(), "casa")
	if err := os.Symlink(home, enlace); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", enlace)
	crearArchivo(t, filepath.Join(home, ".minecraft/mods/demo.jar"), contenidoJar(t, "demo", 64))
	s := &Seccion{}
	if err := jarsLinux(s); err != nil || s.Estado != "" || len(s.Datos.([]JarEncontrado)) != 1 {
		t.Fatalf("%v %+v", err, s)
	}
}

func TestPerfilLinuxAislado(t *testing.T) {
	home := perfilPrueba(t)
	jar := paquetePerfil(t, map[string]string{"fabric.mod.json": `{"id":"mod_prueba"}`, "mcmod.info": `[{"modid":"mod_prueba","version":"1"}]`, "META-INF/MANIFEST.MF": "Premain-Class: demo.Clase\r\n\r\n"})
	crearArchivo(t, filepath.Join(home, "Descargas/prueba.jar"), jar)
	fuera := t.TempDir()
	crearArchivo(t, filepath.Join(fuera, "privado.jar"), jar)
	for _, ruta := range []string{"enlace", "enlace.jar"} {
		destino := fuera
		if strings.HasSuffix(ruta, ".jar") {
			destino = filepath.Join(fuera, "privado.jar")
		}
		if err := os.Symlink(destino, filepath.Join(home, ruta)); err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.Mkfifo(filepath.Join(home, "tubo.jar"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &Seccion{}
	if err := jarsLinux(s); err != nil {
		t.Fatal(err)
	}
	j := s.Datos.([]JarEncontrado)
	if len(j) != 1 || filepath.Base(j[0].Ruta) != "prueba.jar" || len(modsPresentes) != 0 {
		t.Fatal("un archivo del perfil se trató como instalado o se siguió un enlace")
	}
}

func TestLogsPorPerfilLinux(t *testing.T) {
	home := perfilPrueba(t)
	a, b := filepath.Join(home, "A"), filepath.Join(home, "B")
	dirsActivosLinux = []string{a, b}
	crearArchivo(t, filepath.Join(a, "mods", "demo.jar"), contenidoJar(t, "demo", 512))
	crearArchivo(t, filepath.Join(a, "logs", "latest.log"), []byte("[10:00:00] [main/INFO] [FML]: Forge Mod Loader version 14.23.5.2860 for Minecraft 1.12.2 loading\n"))
	crearArchivo(t, filepath.Join(b, "logs", "latest.log"), []byte("[10:00:00] [main/INFO]: Loading 1 mods:\n\t- demo 1.0\n"))
	if err := jarsLinux(&Seccion{}); err != nil {
		t.Fatal(err)
	}
	s := &Seccion{}
	if err := juego(s); err != nil || s.Estado != "parcial" {
		t.Fatalf("falta el aviso de Forge %v %s", err, s.Estado)
	}
	datos, _ := json.Marshal(s)
	if !bytes.Contains(datos, []byte("otro formato de lista")) || !bytes.Contains(datos, []byte("no_encontrado_en_jars_analizados")) {
		t.Fatal("no se distinguieron las dos instancias")
	}
}
