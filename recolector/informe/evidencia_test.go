package informe

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

func clientesDetectados(r *Resultado) []string {
	var nombres []string
	for _, h := range r.Hallazgos {
		if h.Cliente != "" && !slices.Contains(nombres, h.Cliente) {
			nombres = append(nombres, h.Cliente)
		}
	}
	slices.Sort(nombres)
	return nombres
}

// Cada .esperado: un cliente por línea.
func clientesEsperados(t *testing.T, ruta string) ([]string, bool) {
	t.Helper()
	b, err := os.ReadFile(ruta + ".esperado")
	if errors.Is(err, os.ErrNotExist) {
		return nil, false
	}
	if err != nil {
		t.Fatal(err)
	}
	var nombres []string
	for _, s := range strings.Split(string(b), "\n") {
		if s = strings.TrimSpace(s); s != "" {
			nombres = append(nombres, s)
		}
	}
	slices.Sort(nombres)
	return nombres, true
}

func TestSinSentencias(t *testing.T) {
	for _, b := range [][]byte{caso(false, nil, nil), caso(true, nil, nil), casoCargador(), []byte("{}")} {
		r, err := Analizar(b, firmasX)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"CHEAT DETECTADO", "SOSPECHOSO", "LIMPIO", "VEREDICTO:"} {
			if strings.Contains(Texto(r), s) {
				t.Errorf("sentencia en el informe: %s", s)
			}
		}
		if len(r.NoComprobado) == 0 || r.Veredicto == "SIN COINCIDENCIAS" {
			t.Fatal("falta advertencia de cobertura")
		}
		for _, h := range r.Hallazgos {
			if h.Tipo == "" || h.Limite == "" {
				t.Errorf("hallazgo sin contexto: %s", h.Titulo)
			}
		}
	}
}

func TestRutasDistintas(t *testing.T) {
	const carpeta = `C:\Users\Jugador\AppData\Local\Temp`
	for _, e := range []map[string]any{
		{"nombre": "sample.dll", "carpeta": carpeta + `\otra`, "tipo": "borrado_directo", "hora": hace(1.9)},
		{"nombre": "sample.dll", "carpeta": carpeta, "tipo": "borrado_directo", "hora": hace(2.01)},
	} {
		r, _ := Analizar(caso(false, []map[string]any{pf("JAVA.pf", "JAVA.EXE", hace(2), carpeta+`\sample.dll`)}, []map[string]any{e}), firmasX)
		if len(r.Hallazgos) != 0 {
			t.Fatal("se mezclaron rutas u horas distintas")
		}
	}
}

func TestInstancias(t *testing.T) {
	for _, n := range []int{0, 1, 2} {
		procs := []map[string]any{{"pid": 1, "ruta": `C:\Java\java.exe`, "textos": []string{"prueba"}}}
		for i := 0; i < n; i++ {
			procs = append(procs, map[string]any{"pid": 2 + i, "minecraft": true, "inicio": hace(5), "textos": []string{"prueba"}})
		}
		b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "secciones": []map[string]any{
			{"nombre": "JAVAW", "estado": "ok", "datos": procs},
			{"nombre": "PREFETCH", "estado": "ok", "datos": map[string]any{"archivos": []map[string]any{pf("X.pf", "X.EXE", hace(3), `D:\X.EXE`)}}},
		}})
		r, _ := Analizar(b, &Firmas{Clientes: []Cliente{{Nombre: "ClienteA", Memoria: []string{"prueba"}}}})
		if len(niveles(r, "ALTA")) != n || (len(niveles(r, "MEDIA")) > 0) != (n == 1) {
			t.Errorf("%d instancias: %v", n, r.Hallazgos)
		}
	}
}

func TestDetalleJar(t *testing.T) {
	hash := strings.Repeat("a", 64)
	b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "secciones": []map[string]any{
		{"nombre": "JARS", "estado": "ok", "datos": []map[string]any{
			{"ruta": `C:\a.jar`, "sha256": hash, "mods": []mod{{ID: "ejemplo", Nombre: "Ejemplo", Cargador: "Fabric", Version: "1.2"}}},
			{"ruta": `C:\otro.jar`, "sha256": hash}, {"ruta": `D:\a.jar`, "sha256": strings.Repeat("b", 64)},
		}}}})
	r, _ := Analizar(b, &Firmas{Clientes: []Cliente{{Nombre: "ClienteB", Mods: []string{"ejemplo"}}}})
	for _, dato := range []string{"Ejemplo 1.2", hash, `mismo nombre en D:\a.jar`, `mismo SHA-256 en C:\otro.jar`, "En disco"} {
		if !strings.Contains(Texto(r), dato) {
			t.Error(dato)
		}
	}
}

func TestRegistroAnterior(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "ClienteA", Mods: []string{"ejemplo"}}}}
	b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "secciones": []map[string]any{
		{"nombre": "JAVAW", "estado": "ok", "datos": []map[string]any{{"pid": 7, "inicio": hace(15), "minecraft": true}}},
		{"nombre": "JUEGO", "estado": "ok", "datos": []map[string]any{{"ruta": `C:\juego`, "logs": []map[string]any{{"archivo": "latest.log", "modificado": hace(70), "mods": []mod{{ID: "ejemplo", Version: "1.2"}}}}}}},
	}})
	r, err := Analizar(b, f)
	if err != nil || !strings.Contains(r.TituloVeredicto(), "solo registros anteriores al juego") || len(r.Archivos) != 0 || len(niveles(r, "MEDIA")) != 1 {
		t.Fatalf("registro anterior mal atribuido: %v %v", err, r)
	}
}

func TestCrucePorRuta(t *testing.T) {
	ruta := `C:\juego\mods\ejemplo.jar`
	b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "secciones": []map[string]any{
		{"nombre": "JAVAW", "estado": "ok", "hallazgos": []map[string]any{{"nivel": "MEDIA", "texto": "Referencia a un JAR", "rutas": []string{ruta}}}},
		{"nombre": "RASTROS BORRADOS (USN)", "estado": "ok", "datos": map[string]any{"eventos": []map[string]any{
			{"nombre": "ejemplo.jar", "carpeta": `C:\juego\mods`, "tipo": "eliminado", "hora": hace(2)},
			{"nombre": "ejemplo.jar", "carpeta": `C:\otra`, "tipo": "renombrado", "nombre_nuevo": "distinto.jar", "hora": hace(1)},
		}}},
	}})
	r, _ := Analizar(b, firmasX)
	txt := Texto(r)
	if !strings.Contains(txt, "USN · Borrado registrado") || strings.Contains(txt, "distinto.jar") {
		t.Fatal("cruce incorrecto por nombre de archivo")
	}
}

func TestMemoriaLocal(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "ClienteA", Memoria: []string{"cadena de ejemplo", "CADENA DE EJEMPLO", "otra cadena"}}}}
	coincidencias := f.CompararMemoria([]string{"CADENA DE EJEMPLO", "mensaje privado"})
	b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "secciones": []map[string]any{
		{"nombre": "JAVAW", "estado": "ok", "datos": []map[string]any{{"pid": 7, "inicio": hace(15), "minecraft": true, "coincidencias_memoria": coincidencias}}},
	}})
	r, err := Analizar(b, nil)
	if err != nil || len(r.Hallazgos) != 1 || !strings.Contains(Texto(r), "1 de 2 indicadores") || strings.Contains(string(b), "EJEMPLO") || strings.Contains(string(b), "privado") {
		t.Fatal("resumen de memoria inválido")
	}
}

func TestCobertura(t *testing.T) {
	var secs []map[string]any
	for _, nombre := range seccionesEsperadas {
		s := map[string]any{"nombre": nombre, "estado": "ok"}
		if nombre == "JAVAW" {
			s["datos"] = []map[string]any{{"pid": 5, "inicio": hace(4), "minecraft": true}}
		}
		secs = append(secs, s)
	}
	revisar := func(f *Firmas) string {
		b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "secciones": secs})
		r, err := Analizar(b, f)
		if err != nil {
			t.Fatal(err)
		}
		return r.Veredicto
	}
	if revisar(firmasX) != "SIN COINCIDENCIAS" || revisar(nil) != "ANÁLISIS INCOMPLETO" {
		t.Fatal("cobertura de firmas incorrecta")
	}
	secs = secs[:len(secs)-1]
	if revisar(firmasX) != "ANÁLISIS INCOMPLETO" {
		t.Fatal("se ignoró una sección ausente")
	}
}
