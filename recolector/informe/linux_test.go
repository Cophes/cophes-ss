package informe

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestMemoriaInformeLinux(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "Demo", Memoria: []string{"regla-demo-uno", "regla-demo-dos"}}}}
	for _, c := range []struct {
		nombre, version, estado, lectura string
		pid                              uint32
		leidos                           int64
		cantidad                         int
		nivel, cobertura                 string
		incompleta                       bool
	}{
		{"anterior", "0.9.2", "", "", 0, 0, 0, "", "sin lectura de memoria", false},
		{"sin sección", "0.9.3", "", "", 0, 0, 0, "", "sin lectura de memoria", true},
		{"omitida", "0.9.4", "parcial", "omitida", 42, 0, 2, "", "memoria omitida por el usuario", true},
		{"sin permiso", "0.9.3", "parcial", "sin_permiso", 42, 0, 2, "", "memoria sin permiso", true},
		{"sin bytes", "0.9.3", "ok", "completa", 42, 0, 2, "", "sin lectura de memoria", true},
		{"cambio", "0.9.3", "parcial", "cambio", 42, 1234, 2, "", "sin lectura de memoria", true},
		{"ajeno", "0.9.3", "ok", "completa", 99, 1 << 20, 2, "", "sin lectura de memoria", true},
		{"parcial", "0.9.3", "parcial", "parcial", 42, 1 << 20, 2, "ALTA", "parcial · 1.0 MiB", true},
		{"una", "0.9.3", "ok", "completa", 42, 2 << 20, 1, "MEDIA", "2.0 MiB leídos", false},
		{"sin coincidencias", "0.9.3", "ok", "completa", 42, 3 << 20, 0, "", "3.0 MiB leídos", false},
		{"recuento inválido", "0.9.3", "ok", "completa", 42, 1 << 20, 3, "", "1.0 MiB leídos", true},
	} {
		t.Run(c.nombre, func(t *testing.T) {
			sss := []map[string]any{
				{"nombre": "ENTORNO", "estado": "ok"}, {"nombre": "HISTORIAL", "estado": "ok"},
				{"nombre": "JAVAW", "estado": "ok", "datos": []any{map[string]any{"pid": 42, "minecraft": true, "inicio": hace(10), "ruta": "/demo/java"}}},
				{"nombre": "JARS", "estado": "ok", "datos": []any{}},
				{"nombre": "JUEGO", "estado": "ok", "datos": []any{}},
			}
			if c.estado != "" {
				d := map[string]any{"pid": c.pid, "estado": c.lectura, "leidos": c.leidos, "textos": []string{"regla-demo-uno", "privado-ficticio"}}
				if c.cantidad > 0 {
					d["coincidencias_memoria"] = []Coincidencia{{Cliente: "Demo", Cantidad: c.cantidad, Total: 2}}
				}
				sss = append(sss, map[string]any{"nombre": "MEMORIA", "estado": c.estado, "datos": []any{d}})
			}
			raw, err := json.Marshal(map[string]any{"version": c.version, "plataforma": "linux", "ss_iniciada": ss, "secciones": sss})
			if err != nil {
				t.Fatal(err)
			}
			r, err := Analizar(raw, f)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(resumenCobertura(r), c.cobertura) || (len(r.NoComprobado) > 0) != c.incompleta {
				t.Fatal(resumenCobertura(r), r.NoComprobado)
			}
			if c.nivel == "" {
				if len(r.Hallazgos) > 0 || c.incompleta && r.Veredicto != "ANÁLISIS INCOMPLETO" {
					t.Fatal(r.Veredicto, r.Hallazgos)
				}
			} else if len(r.Hallazgos) != 1 || r.Hallazgos[0].Nivel != c.nivel || r.Hallazgos[0].Tipo != "Memoria del juego" || r.Hallazgos[0].Cliente != "Demo" {
				t.Fatal(r.Hallazgos)
			}
			b, err := Registro(raw, f)
			if err != nil {
				t.Fatal(err)
			}
			var reg registroSalida
			if err = json.Unmarshal(b, &reg); err != nil {
				t.Fatal(err)
			}
			if c.nivel != "" && (len(reg.Senales) != 1 || reg.Senales[0].Seccion != "MEMORIA") {
				t.Fatal(reg.Senales)
			}
			if slices.Contains(reg.Cobertura.FuentesParciales, "MEMORIA") != c.incompleta {
				t.Fatal(reg.Cobertura)
			}
			for _, v := range []string{"regla-demo", "privado-ficticio"} {
				if bytes.Contains(b, []byte(v)) || strings.Contains(Texto(r), v) {
					t.Fatal("se incluyó texto de memoria")
				}
			}
		})
	}
}
