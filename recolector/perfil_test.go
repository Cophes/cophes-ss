package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mcss/recolector/informe"
	"mcss/recolector/jarinfo"
)

func paquetePerfil(t *testing.T, archivos map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for k, v := range archivos {
		w, err := z.Create(k)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func guardarPerfil(t *testing.T, home, ruta string, datos []byte) {
	t.Helper()
	p := filepath.Join(home, ruta)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, datos, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPerfilPrivacidad(t *testing.T) {
	home := t.TempDir()
	mod := paquetePerfil(t, map[string]string{"fabric.mod.json": `{"id":"mod_ejemplo","version":"1"}`, "demo/X.class": "demo"})
	neutro := paquetePerfil(t, map[string]string{"app/Privado.class": "demo"})
	agente := paquetePerfil(t, map[string]string{"fabric.mod.json": `{"id":"biblioteca_demo"}`, "META-INF/MANIFEST.MF": "Premain-Class: demo.App\r\n\r\n"})
	interno := paquetePerfil(t, map[string]string{"libs/demo.jar": string(mod)})
	for _, nombre := range []string{"Downloads/a/b/c/d/e/a.JAR", "Descargas/b.jar.disabled", "Escritorio/test.jar.bak", "Desktop/c.jar.old", "AppData/Local/Temp/d.jar", "temporal/.oculta/e.jar"} {
		guardarPerfil(t, home, nombre, mod)
	}
	guardarPerfil(t, home, "Downloads/sub/archivo.zip", interno)
	guardarPerfil(t, home, "Documents/privado.zip", interno)
	guardarPerfil(t, home, "Documentos/privado.zip", []byte("no leer"))
	guardarPerfil(t, home, "OneDrive/privado.zip", interno)
	for _, nombre := range []string{"privado.jpg", "privado.docx", "privado.txt", ".ssh/privado.jar", "User Data/privado.jar", "node_modules/privado.jar"} {
		guardarPerfil(t, home, nombre, mod)
	}
	guardarPerfil(t, home, "privado.jar", neutro)
	guardarPerfil(t, home, "privado-agente.jar", agente)
	guardarPerfil(t, home, "Descargas/privado.zip", paquetePerfil(t, map[string]string{"privado.txt": "privado"}))
	raiz, err := abrirPerfil(home)
	if err != nil {
		t.Fatal(err)
	}
	defer raiz.Close()
	firmas := &informe.Firmas{Clientes: []informe.Cliente{{Nombre: "Ejemplo", Mods: []string{"mod_ejemplo"}}}}
	r := revisionPerfil{raiz: raiz, firmas: firmas}
	r.recorrer(".", 0)
	if r.fallos+r.omitidos != 0 || len(r.alertas) != 7 || r.analizados != 9 {
		t.Fatalf("avisos %d, omitidos %d, resultados %d, analizados %d", r.fallos, r.omitidos, len(r.alertas), r.analizados)
	}
	s := Seccion{Nombre: "JARS", Estado: "ok", Datos: r.alertas}
	describirJars(&s, r.alertas)
	b, err := json.Marshal(map[string]any{"version": version, "plataforma": "linux", "secciones": []Seccion{s}})
	if err != nil || strings.Contains(strings.ToLower(string(b)), "privado") {
		t.Fatal("filtración en la captura", err)
	}
	res, err := informe.Analizar(b, firmas)
	if err != nil || len(res.Archivos) != 7 {
		t.Fatal("faltan archivos detectados", err)
	}
	reg, err := informe.Registro(b, firmas)
	if err != nil || bytes.Contains(reg, []byte("archivo.zip")) || bytes.Contains(reg, []byte("privado")) || bytes.Contains(reg, []byte("Downloads")) {
		t.Fatal("registro", err)
	}
}

func TestPerfilLecturaParcial(t *testing.T) {
	home := t.TempDir()
	guardarPerfil(t, home, "privado/dañado.jar", []byte("archivo incompleto"))
	guardarPerfil(t, home, "Descargas/juego.jar", []byte("ya revisado"))
	s := &Seccion{}
	visto := JarEncontrado{Info: &jarinfo.Info{Ruta: filepath.Join(home, "Descargas", "juego.jar")}}
	lista := revisarPerfil(s, home, []JarEncontrado{visto})
	b, _ := json.Marshal(s)
	if len(lista) != 1 || s.Estado != "parcial" || bytes.Contains(b, []byte("privado")) || !bytes.Contains(b, []byte("errores de lectura 1")) {
		t.Fatal(string(b))
	}
	root, err := abrirPerfil(home)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	r := revisionPerfil{raiz: root, bytes: maxBytesPerfil}
	r.recorrer(".", 0)
	if r.omitidos != 2 || r.fallos != 0 {
		t.Fatal("presupuesto de lectura")
	}
}

func TestPerfilIndicios(t *testing.T) {
	home := t.TempDir()
	datos := paquetePerfil(t, map[string]string{"fabric.mod.json": `{"id":"muestra_demo"}`, "mcmod.info": `[{"modid":"muestra_demo","version":"1"}]`, "META-INF/MANIFEST.MF": "Premain-Class: demo.Clase\r\n\r\n"})
	guardarPerfil(t, home, "carpeta/personalizada/extra.jar", datos)
	s := &Seccion{}
	hallados := revisarPerfil(s, home, nil)
	if len(hallados) != 1 || hallados[0].Origen != "perfil" {
		t.Fatalf("resultados %d", len(hallados))
	}
	describirJars(s, hallados)
	for _, h := range s.Hallazgos {
		if h.Nivel == "MEDIA" {
			return
		}
	}
	t.Fatal("sin aviso de agente con varios cargadores")
}

func TestAgenteEnDescargas(t *testing.T) {
	home := t.TempDir()
	datos := paquetePerfil(t, map[string]string{"META-INF/MANIFEST.MF": "Premain-Class: demo.Agente\r\n\r\n"})
	for _, d := range []string{"AppData/Local/Temp", "Downloads/profunda", "Escritorio", "Desktop", "Descargas"} {
		guardarPerfil(t, home, d+"/agente.jar", datos)
	}
	s := &Seccion{}
	lista := revisarPerfil(s, home, nil)
	describirJars(s, lista)
	n := 0
	for _, h := range s.Hallazgos {
		if h.Nivel == "MEDIA" {
			n++
		}
	}
	if n != 5 {
		t.Fatal("agentes no identificados", n)
	}
}
