package main

import (
	"os"
	"path/filepath"
)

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

func carpetasParaRevisar(s *Seccion) []string {
	var lista []string
	for _, p := range perfiles() {
		lista = append(lista, carpetasJuego(p)...)
	}
	return lista
}

func entradasJuego(ruta string, _ int) ([]os.DirEntry, error) { return os.ReadDir(ruta) }
func abrirLog(ruta string) (*os.File, error)                  { return os.Open(ruta) }

const conservarArchivosJuego = true
