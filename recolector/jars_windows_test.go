package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestPerfilWindows(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	procesos, mods := jarsDeProcesos, modsPresentes
	t.Cleanup(func() { jarsDeProcesos, modsPresentes = procesos, mods })
	jarsDeProcesos = nil
	juego := paquetePerfil(t, map[string]string{"fabric.mod.json": `{"id":"mod_instalado"}`})
	descarga := paquetePerfil(t, map[string]string{"META-INF/MANIFEST.MF": "Premain-Class: demo.Clase\r\n\r\n", "fabric.mod.json": `{"id":"mod_descargado"}`})
	for _, dir := range []string{"minecraft", ".minecraft"} {
		guardarPerfil(t, home, filepath.Join("AppData/Roaming/PrismLauncher/instances", dir, dir, "mods/mod.jar"), juego)
	}
	guardarPerfil(t, home, "Downloads/a/b/c/d/e/demo.jar", descarga)
	guardarPerfil(t, home, "Desktop/privado.jar", juego)
	guardarPerfil(t, home, "Downloads/privado.docx", descarga)
	s := &Seccion{}
	if err := jars(s); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(s)
	if s.Estado == "parcial" || len(s.Datos.([]JarEncontrado)) != 3 || !modsPresentes["mod_instalado"] || modsPresentes["mod_descargado"] || strings.Contains(string(b), "privado") {
		t.Fatal("cobertura de Prism, Descargas o privacidad del perfil incorrecta")
	}
}
