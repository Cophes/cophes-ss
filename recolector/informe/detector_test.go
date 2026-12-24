package informe

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestIndicadoresMemoria(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{
		{Nombre: "Demo", Paquetes: []string{"org/demo"}},
		{Nombre: "Otro", MemoriaPrevia: "Host: demo.example", Memoria: []string{"texto secundario"}},
		{Nombre: "Disco"},
	}}
	clases := []string{}
	for i := 0; i < minimoClases; i++ {
		clases = append(clases, fmt.Sprintf("org/demo/Clase%d", i))
	}
	for _, tt := range []struct {
		caso           string
		textos         []string
		nivel, detalle string
	}{
		{"sin rastro", []string{"org/demo/Clase.class", "otro/org/demo/Clase", "org/demo2/Clase", "org/demo/Clase$1", "org/demo/org/demo/Clase.class", "Host: demo.example.com", "mensaje Host: demo.example", "org/demo/leeme.txt"}, "", ""},
		{"repetida", strings.Fields(strings.Repeat("org.demo.Una org/demo/Una ", 20)), "MEDIA", "1 nombre de clase"},
		{"pocas", clases[:minimoClases-1], "MEDIA", "11 nombres de clase"},
		{"varias", clases, "MEDIA", "al menos 12 nombres de clase"},
		{"secundario", []string{"texto secundario"}, "MEDIA", "1 de 2 indicadores"},
		{"previo", []string{"HOST: demo.example"}, "ALTA", "posible uso previo, actividad actual sin confirmar"},
		{"ambos", []string{"Host: demo.example", "texto secundario"}, "ALTA", "2 de 2 indicadores"},
	} {
		t.Run(tt.caso, func(t *testing.T) {
			c, n := f.CompararMemoria(tt.textos)
			if n != 2 {
				t.Fatal(n)
			}
			for _, confirmado := range []bool{true, false} {
				datos := map[string]any{"minecraft": confirmado, "pid": 7, "inicio": hace(10), "ruta": lunarJW, "bytes_leidos": 9999, "coincidencias_memoria": c, "clientes_comparados": n, "clientes_lista": len(f.Clientes)}
				var secs []map[string]any
				for _, nom := range seccionesEsperadas {
					s := map[string]any{"nombre": nom, "estado": "ok"}
					if nom == "JARS" || nom == "JUEGO" {
						s["datos"] = []any{}
					}
					if nom == "JAVAW" {
						s["datos"] = []any{datos}
					}
					secs = append(secs, s)
				}
				raw, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "version": "0.9.6", "secciones": secs})
				r, err := Analizar(raw, f)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(raw)+Texto(r), "demo.example") || strings.Contains(string(raw)+Texto(r), "org/demo") {
					t.Fatal("texto de memoria expuesto")
				}
				if confirmado && tt.caso == "varias" {
					p := pantalla{r: r, ancho: 49, alto: 23}
					reg, err := Registro(raw, f)
					if err != nil || !strings.Contains(p.View(), "carga sin confirmar") || !strings.Contains(string(reg), "carga sin confirmar") {
						t.Fatal("falta el límite de los nombres en memoria", err, p.View())
					}
				}
				if confirmado && tt.caso == "previo" {
					p := pantalla{r: r, ancho: 49, alto: 23}
					if !strings.Contains(p.View(), "sin confirmar") {
						t.Fatal("aviso de actividad recortado", p.View())
					}
					reg, err := Registro(raw, f)
					if err != nil || !strings.Contains(string(reg), tt.detalle) || strings.Contains(string(reg), "demo.example") {
						t.Fatal("registro de uso previo", err)
					}
				}
				if !confirmado || tt.nivel == "" {
					if len(r.Hallazgos) > 0 {
						t.Fatal(r.Hallazgos)
					}
					if confirmado && !strings.Contains(r.TituloVeredicto(), "SIN COINCIDENCIAS · memoria · 2/3 clientes comparados") {
						t.Fatal(r.TituloVeredicto())
					}
					continue
				}
				if len(r.Hallazgos) != 1 || r.Hallazgos[0].Nivel != tt.nivel || !strings.Contains(r.Hallazgos[0].Titulo, tt.detalle) {
					t.Fatal(r.Hallazgos)
				}
			}
		})
	}
}

func TestInformeSinTipoDeIndicador(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "Demo", MemoriaPrevia: "Host: demo.example", Memoria: []string{"texto secundario"}}}}
	raw, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "secciones": []any{map[string]any{"nombre": "JAVAW", "estado": "ok", "datos": []any{map[string]any{"minecraft": true, "pid": 8, "coincidencias_memoria": []Coincidencia{{Cliente: "Demo", Cantidad: 1, Total: 2}}}}}}})
	r, err := Analizar(raw, f)
	if err != nil || len(r.Hallazgos) != 1 || r.Hallazgos[0].Nivel != "MEDIA" {
		t.Fatal(err, r)
	}
}

func TestMarcaEnSolape(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "Demo", MemoriaPrevia: "Host: demo.example", Paquetes: []string{"org/demo"}}}}
	for _, s := range []string{"Host: demo.example", "org/demo/Clase"} {
		d := f.NuevoDetector()
		b := make([]byte, d.Solape+1)
		copy(b, "x"+s)
		d.Comparar(b, 0)
		d.Comparar(append(b[1:], 0), d.Solape)
		if c, _ := d.Resultado(); len(c) > 0 {
			t.Fatal("coincidencia dentro de otro texto", c)
		}
	}
}

func TestMemoriaPorInstancia(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "Demo", Memoria: []string{"primer indicador", "segundo indicador"}}}}
	var datos []any
	for i, textos := range [][]string{{"primer indicador"}, {"segundo indicador"}, {"primer indicador", "segundo indicador"}} {
		c, n := f.CompararMemoria(textos)
		datos = append(datos, map[string]any{"minecraft": true, "pid": i + 1, "bytes_leidos": 777, "clientes_comparados": n, "clientes_lista": 1, "coincidencias_memoria": c})
	}
	raw, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "secciones": []any{map[string]any{"nombre": "JAVAW", "estado": "ok", "datos": datos}}})
	r, err := Analizar(raw, f)
	if err != nil || len(niveles(r, "MEDIA")) != 2 || len(niveles(r, "ALTA")) != 1 || !strings.Contains(r.Hallazgos[0].Titulo, "PID 3") || !strings.Contains(resumenCobertura(r), "1/1 clientes") {
		t.Fatal(err, r)
	}
}
