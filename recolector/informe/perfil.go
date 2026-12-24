package informe

import "mcss/recolector/jarinfo"

// ReconoceJar aplica las reglas de contenido antes de guardar una ruta del perfil.
func (f *Firmas) ReconoceJar(info *jarinfo.Info) bool {
	if f == nil || f.ejemplo {
		return false
	}
	coincide := func(sha string, paquetes []string, mods []jarinfo.Mod) bool {
		j := jarInterno{SHA256: sha, Paquetes: paquetes}
		for _, m := range mods {
			j.Mods = append(j.Mods, mod{ID: m.ID, Clases: m.Clases, Mixins: m.Mixins})
		}
		for _, c := range f.Clientes {
			if len(c.contenido(j)) != 0 {
				return true
			}
		}
		return false
	}
	if coincide(info.SHA256, info.Paquetes, info.Mods) {
		return true
	}
	for _, i := range info.Internos {
		if coincide(i.SHA256, i.Paquetes, i.Mods) {
			return true
		}
	}
	return false
}
