package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mcss/recolector/minecraftlogs"
)

func TestPerfilWindows(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	procesos, mods := jarsDeProcesos, modsPresentes
	t.Cleanup(func() { jarsDeProcesos, modsPresentes = procesos, mods })
	jarsDeProcesos = nil
	juego := paquetePerfil(t, map[string]string{"fabric.mod.json": `{"id":"mod_instalado","version":"1.0"}`})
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
	if s.Estado == "parcial" || len(s.Datos.([]JarEncontrado)) != 3 || len(modsPresentes) != 2 || !modsPresentes.Contiene(minecraftlogs.Ruta(filepath.Join(home, "AppData/Roaming/PrismLauncher/instances/minecraft/minecraft"), "windows"), "mod_instalado", "1.0") || strings.Contains(string(b), "privado") {
		t.Fatal("cobertura de Prism, Descargas o privacidad del perfil incorrecta")
	}
}

func TestPerfilMinecraftActivoWindows(t *testing.T) {
	home, juegoDir := t.TempDir(), t.TempDir()
	t.Setenv("USERPROFILE", home)
	activos, sinRuta := carpetasMinecraftActivas, carpetasMinecraftSinRuta
	procesos, mods := jarsDeProcesos, modsPresentes
	antes := inicioSS
	t.Cleanup(func() {
		carpetasMinecraftActivas, carpetasMinecraftSinRuta = activos, sinRuta
		jarsDeProcesos, modsPresentes = procesos, mods
		inicioSS = antes
	})
	carpetasMinecraftActivas, carpetasMinecraftSinRuta = nil, 0
	jarsDeProcesos = nil
	registrarCarpetaMinecraft(juegoDir)
	registrarCarpetaMinecraft(juegoDir)
	inicioSS = time.Now()

	jar := paquetePerfil(t, map[string]string{"fabric.mod.json": `{"id":"mod_activo","version":"1.0"}`})
	guardarPerfil(t, juegoDir, "mods/mod.jar", jar)
	guardarPerfil(t, juegoDir, "logs/latest.log", []byte("[02:14:16] [main/INFO]: Loading 1 mods:\n\t- mod_activo 1.0\n[chat] jugador_privado\n"))
	guardarPerfil(t, juegoDir, "nota_personal.txt", []byte("contenido privado"))

	sJars := &Seccion{}
	if err := jars(sJars); err != nil {
		t.Fatal(err)
	}
	hallados := sJars.Datos.([]JarEncontrado)
	if len(hallados) != 1 || hallados[0].Ruta != filepath.Join(juegoDir, "mods", "mod.jar") || !modsPresentes.Contiene(minecraftlogs.Ruta(juegoDir, "windows"), "mod_activo", "1.0") {
		t.Fatalf("JAR activo no inventariado una sola vez: %#v", hallados)
	}

	sJuego := &Seccion{}
	if err := juego(sJuego); err != nil {
		t.Fatal(err)
	}
	juegos := sJuego.Datos.([]Juego)
	if len(juegos) != 1 || juegos[0].Ruta != juegoDir || len(juegos[0].Logs) != 1 || len(juegos[0].Logs[0].Mods) != 1 || juegos[0].Logs[0].Mods[0].ID != "mod_activo" {
		t.Fatalf("perfil activo o lista del log incorrectos: %#v", juegos)
	}
	if len(juegos[0].Entradas) != 0 {
		t.Fatalf("se enumeró la raíz personalizada del juego: %#v", juegos[0].Entradas)
	}
	b, err := json.Marshal(sJuego)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "nota_personal") || strings.Contains(string(b), "jugador_privado") || strings.Contains(string(b), "contenido privado") {
		t.Fatal("se incluyeron archivos o contenido personal")
	}
}

func TestPerfilMinecraftActivoSinRutaWindows(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	activos, sinRuta := carpetasMinecraftActivas, carpetasMinecraftSinRuta
	t.Cleanup(func() { carpetasMinecraftActivas, carpetasMinecraftSinRuta = activos, sinRuta })
	carpetasMinecraftActivas, carpetasMinecraftSinRuta = nil, 1

	s := &Seccion{}
	if err := jars(s); err != nil {
		t.Fatal(err)
	}
	if s.Estado != "parcial" || !contieneTextoHallazgos(s, "instancias sin carpeta identificada 1 · mods del juego sin verificar") {
		t.Fatalf("JARS no advirtió la ruta activa desconocida: estado=%q hallazgos=%#v", s.Estado, s.Hallazgos)
	}

	s = &Seccion{}
	if err := juego(s); err != nil {
		t.Fatal(err)
	}
	if s.Estado != "parcial" || !contieneTextoHallazgos(s, "instancias sin carpeta identificada 1 · registros del juego sin verificar") {
		t.Fatalf("JUEGO no advirtió la ruta activa desconocida: estado=%q hallazgos=%#v", s.Estado, s.Hallazgos)
	}
}

func TestMinecraftActivoRemotoWindows(t *testing.T) {
	activos, sinRuta := carpetasMinecraftActivas, carpetasMinecraftSinRuta
	t.Cleanup(func() { carpetasMinecraftActivas, carpetasMinecraftSinRuta = activos, sinRuta })
	carpetasMinecraftActivas, carpetasMinecraftSinRuta = nil, 0
	registrarCarpetaMinecraft(`\\servidor-prueba\recurso\juego`)

	s := &Seccion{}
	if rutas := perfilesMinecraftRevisables(s, "mods del juego"); len(rutas) != 0 || s.Estado != "parcial" || !contieneTextoHallazgos(s, "Minecraft · mods del juego sin revisar · la carpeta no es una carpeta local segura") {
		t.Fatalf("se aceptó una ruta remota o faltó el aviso: rutas=%#v estado=%q hallazgos=%#v", rutas, s.Estado, s.Hallazgos)
	}
}

func TestMinecraftActivoSinLogsWindows(t *testing.T) {
	home, juegoDir := t.TempDir(), t.TempDir()
	t.Setenv("USERPROFILE", home)
	activos, sinRuta := carpetasMinecraftActivas, carpetasMinecraftSinRuta
	antes := inicioSS
	t.Cleanup(func() {
		carpetasMinecraftActivas, carpetasMinecraftSinRuta = activos, sinRuta
		inicioSS = antes
	})
	carpetasMinecraftActivas, carpetasMinecraftSinRuta = nil, 0
	registrarCarpetaMinecraft(juegoDir)
	inicioSS = time.Now()

	s := &Seccion{}
	if err := juego(s); err != nil {
		t.Fatal(err)
	}
	if s.Estado != "parcial" || !contieneTextoHallazgos(s, "No se pudo revisar la carpeta de registros "+filepath.Join(juegoDir, "logs")) {
		t.Fatalf("JUEGO no advirtió la carpeta de registros ausente: estado=%q hallazgos=%#v", s.Estado, s.Hallazgos)
	}
}

func contieneTextoHallazgos(s *Seccion, texto string) bool {
	for _, h := range s.Hallazgos {
		if strings.Contains(h.Texto, texto) {
			return true
		}
	}
	return false
}
