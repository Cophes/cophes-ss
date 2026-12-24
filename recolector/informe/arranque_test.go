package informe

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestRespaldoDeNombres(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "Demo", Mods: []string{"demo"}}, {Nombre: "Otro", Mods: []string{"otro"}}}}
	for _, sistema := range []string{"windows", "linux"} {
		for _, caso := range []string{"mismo arranque", "otro cliente", "otro proceso", "archivo anterior", "otra hora", "lista parcial", "perfil contradictorio", "perfil compartido", "solo disco"} {
			t.Run(sistema+"/"+caso, func(t *testing.T) {
				a, b := "/A", "/B"
				if sistema == "windows" {
					a, b = "D:/A", "D:/B"
				}
				c := []Coincidencia{{Cliente: "Demo", Clases: minimoClases}}
				p := map[string]any{"minecraft": true, "pid": 7, "inicio": hace(10), "perfil": a, "bytes_leidos": 999, "coincidencias_memoria": c}
				procs := []any{p}
				entrada := map[string]any{"archivo": "latest.log", "hora_lista": hora(hace(9)), "modificado": hace(1), "mods": []mod{{ID: "demo"}}}
				perfil := a
				switch caso {
				case "otro cliente":
					entrada["mods"] = []mod{{ID: "otro"}}
				case "otro proceso", "perfil compartido":
					if caso == "otro proceso" {
						perfil = b
					}
					procs = append(procs, map[string]any{"minecraft": true, "pid": 8, "inicio": hace(10), "perfil": perfil})
				case "archivo anterior":
					entrada["archivo"] = "anterior.log.gz"
				case "otra hora":
					entrada["hora_lista"] = hora(hace(2))
				case "lista parcial":
					entrada["estado"] = "parcial"
				case "perfil contradictorio":
					perfil = b
					entrada["archivo"] = a + "/logs/latest.log"
				case "solo disco":
					entrada["mods"] = []mod{}
				}
				datos := []any{
					map[string]any{"nombre": "JAVAW", "estado": "ok", "datos": procs},
					map[string]any{"nombre": "JARS", "estado": "ok", "datos": []jarDisco{{Ruta: a + "/mods/demo.jar", Mods: []mod{{ID: "demo"}}}}},
					map[string]any{"nombre": "JUEGO", "estado": "ok", "datos": []any{map[string]any{"ruta": perfil, "logs": []any{entrada}}}},
				}
				fuente := "JAVAW"
				if sistema == "linux" {
					fuente = "MEMORIA"
					datos = append(datos, map[string]any{"nombre": fuente, "estado": "ok", "datos": []memoriaLinuxCruda{{PID: 7, Estado: "completa", Leidos: 999, Coincidencias: c}}})
				}
				raw, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "version": "0.9.7", "plataforma": sistema, "secciones": datos})
				r, err := Analizar(raw, f)
				if err != nil {
					t.Fatal(err)
				}
				i := slices.IndexFunc(r.Hallazgos, func(h Hallazgo) bool { return h.Seccion == fuente })
				if i < 0 {
					t.Fatal("falta la memoria")
				}
				h := r.Hallazgos[i]
				alta := caso == "mismo arranque"
				if (h.Nivel == "ALTA") != alta || strings.Contains(h.Titulo, "lista de arranque") != alta || !strings.Contains(h.Titulo, "carga sin confirmar") {
					t.Fatal(h)
				}
				reg, err := Registro(raw, f)
				var salida registroSalida
				if err != nil || json.Unmarshal(reg, &salida) != nil || !slices.ContainsFunc(salida.Senales, func(s registroSenal) bool { return s.Seccion == fuente && s.Nivel == h.Nivel }) {
					t.Fatal("prioridad distinta en el registro", err)
				}
			})
		}
	}
}

func TestPerfilYVersionDelMod(t *testing.T) {
	for _, c := range []struct {
		sistema, perfil, ruta, version string
		coincide                       bool
	}{
		{"windows", "D:/A", "d:/a/mods/fabric/x.jar", "1", true},
		{"windows", "D:/A", "D:/B/mods/x.jar", "1", false},
		{"windows", "D:/A", "D:/A/mods/x.jar", "2", false},
		{"linux", "/A", "/a/mods/x.jar", "1", false},
		{"linux", "/A", "/A/mods/x.jar", "1", true},
		{"linux", "/A", "/A/mods/x.jar.disabled", "1", false},
		{"linux", "/A", "/A/.fabric/processedMods/x.jar", "1", true},
		{"linux", "/A", "/A/mods/x.jar", "", false},
	} {
		jar := jarDisco{Ruta: c.ruta, Mods: []mod{{ID: "demo", Version: c.version, Cargador: "fabric"}}}
		raw, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "plataforma": c.sistema, "version": "0.9.7", "secciones": []any{
			map[string]any{"nombre": "JARS", "estado": "ok", "datos": []jarDisco{jar}},
			map[string]any{"nombre": "JUEGO", "estado": "ok", "datos": []any{map[string]any{"ruta": c.perfil, "logs": []any{map[string]any{"archivo": "latest.log", "mods": []mod{{ID: "demo", Version: "1"}}}}}}},
		}})
		r, err := Analizar(raw, &Firmas{Clientes: []Cliente{{Nombre: "Demo", Mods: []string{"demo"}}}})
		if err != nil || strings.Contains(Texto(r), "mismo ID y versión") != c.coincide {
			t.Fatalf("respaldo incorrecto %+v", c)
		}
		reg, err := Registro(raw, nil)
		var salida registroSalida
		if err != nil || json.Unmarshal(reg, &salida) != nil || (len(salida.Observaciones.ModsEnLogSinJar) == 0) != c.coincide {
			t.Fatalf("registro incorrecto %+v", c)
		}
	}
}

func TestPrioridadInterno(t *testing.T) {
	for _, borrado := range []bool{true, false} {
		jar := jarDisco{Ruta: "/A/mods/a.jar", Abierto: true, Borrado: borrado, Mods: []mod{{ID: "principal"}}, Internos: []jarInterno{{Ruta: "int.jar", Mods: []mod{{ID: "interno"}}}}}
		b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "plataforma": "linux", "secciones": []any{map[string]any{"nombre": "JARS", "estado": "ok", "datos": []jarDisco{jar}}}})
		r, err := Analizar(b, &Firmas{Clientes: []Cliente{{Nombre: "Demo", Mods: []string{"interno"}}, {Nombre: "Otro", Mods: []string{"principal"}}}})
		if err != nil || len(r.Hallazgos) != 2 || r.Hallazgos[0].Cliente != "Otro" || r.Hallazgos[0].Nivel != "ALTA" || r.Hallazgos[1].Tipo != "JAR interno" || r.Hallazgos[1].Nivel != "MEDIA" {
			t.Fatal(err, r.Hallazgos)
		}
	}
}
