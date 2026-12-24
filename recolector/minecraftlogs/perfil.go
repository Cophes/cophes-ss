package minecraftlogs

import (
	"path"
	"strings"
)

// Ruta compara las rutas según el sistema que generó el informe.
func Ruta(ruta, sistema string) string {
	if ruta == "" {
		return ""
	}
	if sistema == "windows" {
		ruta = strings.ToLower(strings.ReplaceAll(ruta, "\\", "/"))
	}
	return path.Clean(ruta)
}

// PerfilJar reconoce mods, sus subcarpetas y la caché de Fabric.
func PerfilJar(ruta, sistema string) string {
	ruta = Ruta(ruta, sistema)
	if ruta == "" || strings.HasSuffix(strings.ToLower(ruta), ".disabled") {
		return ""
	}
	dir := path.Dir(ruta)
	if strings.HasSuffix(dir, "/.fabric/processedMods") || sistema == "windows" && strings.HasSuffix(dir, "/.fabric/processedmods") {
		return path.Dir(path.Dir(dir))
	}
	for range 3 {
		if path.Base(dir) == "mods" {
			return path.Dir(dir)
		}
		dir = path.Dir(dir)
	}
	return ""
}

// PerfilLog descarta rutas de registro ajenas al perfil declarado.
func PerfilLog(perfil, archivo, sistema string) string {
	perfil = Ruta(perfil, sistema)
	archivo = Ruta(archivo, sistema)
	if archivo != "" && path.Base(archivo) != archivo {
		if path.Base(path.Dir(archivo)) != "logs" {
			return ""
		}
		dir := path.Dir(path.Dir(archivo))
		if perfil != "" && perfil != dir {
			return ""
		}
		return dir
	}
	return perfil
}

type referencia struct{ perfil, id, version string }
type Indice map[referencia]bool

func (i Indice) Anotar(perfil, id, version string) {
	if perfil != "" && id != "" && version != "" {
		i[referencia{perfil, strings.ToLower(id), version}] = true
	}
}

func (i Indice) Contiene(perfil, id, version string) bool {
	return i[referencia{perfil, strings.ToLower(id), version}]
}
