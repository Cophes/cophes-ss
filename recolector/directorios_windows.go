package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var (
	carpetasMinecraftActivas []string
	carpetasMinecraftSinRuta int
)

func registrarCarpetaMinecraft(ruta string) {
	if !filepath.IsAbs(ruta) {
		carpetasMinecraftSinRuta++
		return
	}
	ruta = filepath.Clean(ruta)
	for _, actual := range carpetasMinecraftActivas {
		if strings.EqualFold(actual, ruta) {
			return
		}
	}
	carpetasMinecraftActivas = append(carpetasMinecraftActivas, ruta)
}

func perfilesMinecraftRevisables(s *Seccion, objetivo string) []string {
	if carpetasMinecraftSinRuta > 0 {
		s.Estado = "parcial"
		s.add("NC", "Minecraft · instancias sin carpeta identificada %d · %s sin verificar", carpetasMinecraftSinRuta, objetivo)
	}
	var rutas []string
	for _, ruta := range carpetasMinecraftActivas {
		if filepath.Dir(ruta) == ruta {
			s.Estado = "parcial"
			s.add("NC", "Minecraft · %s omitidos porque la carpeta es la raíz de una unidad", objetivo)
			continue
		}
		root, err := abrirPerfil(ruta)
		if err != nil {
			s.Estado = "parcial"
			s.add("NC", "Minecraft · %s sin revisar · la carpeta %s", objetivo, motivoRutaMinecraft(err))
			continue
		}
		root.Close()
		rutas = append(rutas, ruta)
	}
	return rutas
}

func motivoRutaMinecraft(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "no existe"
	case errors.Is(err, os.ErrPermission):
		return "no tiene permiso de lectura"
	case errors.Is(err, os.ErrInvalid):
		return "no es una carpeta local segura"
	default:
		return "no se pudo abrir"
	}
}

// carpetasJuego: .minecraft y las instancias de Prism, Modrinth y CurseForge de un perfil.
func carpetasJuego(p string) []string {
	res := []string{filepath.Join(p, "AppData", "Roaming", ".minecraft")}
	for _, patron := range []string{
		filepath.Join(p, ".lunarclient", "profiles", "*"),
		filepath.Join(p, "AppData", "Roaming", "PrismLauncher", "instances", "*", ".minecraft"),
		filepath.Join(p, "AppData", "Roaming", "PrismLauncher", "instances", "*", "minecraft"),
		filepath.Join(p, "AppData", "Roaming", "ModrinthApp", "profiles", "*"),
		filepath.Join(p, "curseforge", "minecraft", "Instances", "*"),
	} {
		m, _ := filepath.Glob(patron)
		res = append(res, m...)
	}
	return res
}

func carpetasParaRevisar(s *Seccion) []directorioJuego {
	var lista []directorioJuego
	indices := map[string]int{}
	for _, ruta := range perfilesMinecraftRevisables(s, "registros del juego") {
		indices[strings.ToLower(ruta)] = len(lista)
		lista = append(lista, directorioJuego{ruta: ruta, activa: true, personalizada: true})
	}
	for _, perfil := range perfiles() {
		for _, ruta := range carpetasJuego(perfil) {
			k := strings.ToLower(ruta)
			if i, ok := indices[k]; ok {
				lista[i].personalizada = false
				continue
			}
			indices[k] = len(lista)
			lista = append(lista, directorioJuego{ruta: ruta})
		}
	}
	return lista
}

func entradasJuego(ruta string, tope int) ([]os.DirEntry, error) {
	root, err := abrirPerfil(ruta)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	d, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer d.Close()
	entradas, err := d.ReadDir(tope + 1)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	if len(entradas) > tope {
		return entradas[:tope], errors.New("demasiadas entradas")
	}
	return entradas, err
}

func abrirLog(ruta string) (*os.File, error) {
	root, err := abrirPerfil(filepath.Dir(ruta))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return archivoPerfil(root, filepath.Base(ruta), false)
}

const conservarArchivosJuego = true
