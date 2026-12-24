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
	p := &pantalla{r: r, vista: 3, ancho: 120, alto: 40}
	if v := p.View(); !strings.Contains(v, "En disco · C:") || !strings.Contains(v, "a.jar") || strings.Contains(v, hash) {
		t.Errorf("vista de datos:\n%s", v)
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

func TestPermisosDelProceso(t *testing.T) {
	for _, c := range []struct {
		mask             string
		escritura, hilos bool
	}{{"0x2", false, true}, {"0x20", true, false}, {"0x22", true, true}, {"", false, false}, {"0x400", false, false}} {
		s := PermisoJava(c.mask)
		if strings.Contains(s, "escribir") != c.escritura || strings.Contains(s, "crear hilos") != c.hilos {
			t.Errorf("%s: %s", c.mask, s)
		}
	}
}

func TestHuellaDeReferencia(t *testing.T) {
	sha := strings.Repeat("a1", 32)
	b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "secciones": []any{map[string]any{
		"nombre": "JARS", "estado": "ok", "datos": []any{map[string]any{"ruta": `C:\ejemplo.jar`, "sha256": sha}},
	}}})
	cl := Cliente{Nombre: "Ejemplo", SHA256: []string{strings.ToUpper(sha)}}
	f := &Firmas{Clientes: []Cliente{cl}}
	r, err := Analizar(b, f)
	if err != nil || len(r.Hallazgos) != 1 || r.Hallazgos[0].Cliente != "Ejemplo" || !strings.Contains(r.Cliente, "solo en disco") {
		t.Fatal("atribución de huella incorrecta")
	}
	if cl.coincideSHA256(sha[:63]) || cl.coincideSHA256(strings.Repeat("z", 64)) || cl.coincideSHA256(sha[:63]+"2") {
		t.Fatal("coincidencia sin hash exacto")
	}
}

func TestRegistrosDeSesionesDistintas(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "ClienteA", Mods: []string{"ejemplo"}, Carpetas: []string{"ajustes-ejemplo"}}}}
	for _, tc := range []struct {
		nombre        string
		procesos      int
		archivos      []string
		altas, medias int
		resumen       string
	}{
		{"archivo comprimido al reiniciar", 1, []string{"2026-12-03-1.log.gz"}, 0, 2, "sin evidencia de uso actual"},
		{"último registro sin juego", 0, []string{"latest.log"}, 0, 2, "sin evidencia de uso actual"},
		{"varias instancias", 2, []string{"latest.log"}, 0, 2, "sin evidencia de uso actual"},
		{"registro actual y comprimido más reciente", 1, []string{"latest.log", "2026-12-03-1.LOG.GZ"}, 1, 2, ""},
		{"carpeta sola", 1, nil, 0, 1, "solo en disco"},
	} {
		t.Run(tc.nombre, func(t *testing.T) {
			var java, logs []map[string]any
			for i := 0; i < tc.procesos; i++ {
				java = append(java, map[string]any{"pid": i + 7, "inicio": hace(15), "minecraft": true})
			}
			for i, n := range tc.archivos {
				logs = append(logs, map[string]any{"archivo": "/juego/logs/" + n, "modificado": hace(3 - float64(i)), "mods": []mod{{ID: "ejemplo", Version: "1.2"}}})
			}
			b, err := json.Marshal(map[string]any{"ss_iniciada": ss, "plataforma": "linux", "secciones": []map[string]any{
				{"nombre": "JAVAW", "estado": "ok", "datos": java},
				{"nombre": "JARS", "estado": "ok", "datos": []any{}},
				{"nombre": "JUEGO", "estado": "ok", "datos": []map[string]any{{"ruta": "/juego", "logs": logs, "entradas": []map[string]any{{"nombre": "ajustes-ejemplo", "carpeta": true}}}}},
			}})
			if err != nil {
				t.Fatal(err)
			}
			r, err := Analizar(b, f)
			if err != nil {
				t.Fatal(err)
			}
			if len(niveles(r, "ALTA")) != tc.altas || len(niveles(r, "MEDIA")) != tc.medias || len(r.Archivos) != 1 || !strings.Contains(r.Cliente, tc.resumen) {
				t.Fatalf("clasificación errónea: %s, altas %v, medias %v, archivos %d", r.Cliente, niveles(r, "ALTA"), niveles(r, "MEDIA"), len(r.Archivos))
			}
			if tc.altas > 0 && (r.Cliente != "ClienteA" || !r.Hallazgos[0].Hora.Equal(hace(3)) || len(r.Hallazgos[0].Rutas) != 1 || base(r.Hallazgos[0].Rutas[0]) != "latest.log") {
				t.Fatalf("la rotación alteró la evidencia reciente: %+v", r.Hallazgos[0])
			}
		})
	}
}

func TestRegistroDeOtraInstancia(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "ClienteA", Mods: []string{"ejemplo"}}}}
	for perfil, altas := range map[string]int{"/juego/a": 1, "/juego/b": 0, "": 0} {
		b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "plataforma": "linux", "secciones": []map[string]any{
			{"nombre": "JAVAW", "estado": "ok", "datos": []map[string]any{
				{"pid": 7, "inicio": hace(15), "minecraft": true, "perfil": perfil}, {"pid": 8, "inicio": hace(9), "minecraft": true, "perfil": "/juego/c"}}},
			{"nombre": "JUEGO", "estado": "ok", "datos": []map[string]any{{"ruta": "/juego/a", "logs": []map[string]any{
				{"archivo": "/juego/a/logs/latest.log", "modificado": hace(3), "mods": []mod{{ID: "ejemplo"}}}}}}},
		}})
		r, err := Analizar(b, f)
		if err != nil || len(niveles(r, "ALTA")) != altas {
			t.Errorf("perfil %q: %v %v", perfil, err, niveles(r, "ALTA"))
		}
	}
}

func TestContenidoRenombrado(t *testing.T) {
	cl := Cliente{Nombre: "ClienteA", Mods: []string{"ejemplo"}, Paquetes: []string{"demo/ejemplo"}}
	for nombre, j := range map[string]jarDisco{
		"mixins":  {Mods: []mod{{ID: "otro", Mixins: []string{"ejemplo.mixins.json"}}}},
		"entrada": {Mods: []mod{{ID: "otro", Clases: []string{"demo.ejemplo.Main::init"}}}},
		"interno": {Internos: []jarInterno{{Ruta: "META-INF/jars/x.jar", Mods: []mod{{ID: "ejemplo"}}}}},
	} {
		if len(cl.coincidencias(j)) != 1 {
			t.Errorf("%s sin detectar", nombre)
		}
	}
	if len(cl.coincidencias(jarDisco{Mods: []mod{{ID: "ejemplos", Mixins: []string{"ejemplos.mixins.json"}, Clases: []string{"demo.ejemplos.Main"}}}})) != 0 {
		t.Error("coincidencia por prefijo parcial")
	}
	b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "plataforma": "linux", "secciones": []map[string]any{
		{"nombre": "JARS", "estado": "ok", "datos": []map[string]any{{"ruta": "/tmp/x.jar", "borrado": true, "abierto": true, "mods": []mod{{ID: "ejemplo"}}}}},
	}})
	r, err := Analizar(b, &Firmas{Clientes: []Cliente{cl}})
	if err != nil || r.Cliente != "ClienteA" || r.Archivos[0].Estado != "borrado, abierto por Minecraft" {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestJarDisabledSoloEnDiscoReducePrioridad(t *testing.T) {
	modDemo := []mod{{ID: "mod_demo", Version: "1.0"}}
	b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "plataforma": "linux", "secciones": []map[string]any{
		{"nombre": "JARS", "estado": "ok", "datos": []jarDisco{
			{Ruta: "/tmp/Cliente.JAR.DiSaBlEd", Mods: modDemo},
			{Ruta: "/tmp/otra-copia.jar", Mods: modDemo},
			{Ruta: "/tmp/abierto.jar.disabled", Abierto: true, Mods: modDemo},
			{Ruta: "/tmp/borrado.jar.disabled", Borrado: true, Mods: modDemo},
		}},
		{"nombre": "JUEGO", "estado": "ok", "datos": []map[string]any{{"ruta": "/juego", "logs": []map[string]any{{
			"archivo": "/juego/logs/latest.log", "modificado": hace(1), "mods": modDemo,
		}}}}},
	}})
	r, err := Analizar(b, &Firmas{Clientes: []Cliente{{Nombre: "ClienteDemo", Mods: []string{"mod_demo"}}}})
	if err != nil {
		t.Fatal(err)
	}

	porRuta := map[string]Hallazgo{}
	registros := 0
	for _, h := range r.Hallazgos {
		if h.Seccion == "JARS" && len(h.Rutas) > 0 {
			porRuta[h.Rutas[0]] = h
		}
		if h.Seccion == "JUEGO" {
			registros++
		}
	}
	deshabilitado, ok := porRuta["/tmp/Cliente.JAR.DiSaBlEd"]
	if !ok || deshabilitado.Nivel != "MEDIA" || deshabilitado.Tipo != "En disco" {
		t.Fatalf("hallazgo deshabilitado: %+v", deshabilitado)
	}
	texto := strings.ToLower(deshabilitado.Titulo + " " + deshabilitado.Que)
	for _, frase := range []string{"deshabilitado por extensión", "solo en disco", ".jar.disabled"} {
		if !strings.Contains(texto, frase) {
			t.Errorf("hallazgo sin %q: %s", frase, texto)
		}
	}
	for _, ruta := range []string{"/tmp/otra-copia.jar", "/tmp/abierto.jar.disabled", "/tmp/borrado.jar.disabled"} {
		if h, ok := porRuta[ruta]; !ok || h.Nivel != "ALTA" {
			t.Errorf("se perdió o bajó evidencia independiente de %s: %+v", ruta, h)
		}
	}
	if registros == 0 {
		t.Fatal("se ocultó el hallazgo independiente del registro del juego")
	}
}

func TestAbrirSoloArchivos(t *testing.T) {
	if _, err := Abrir(t.TempDir()); err == nil {
		t.Fatal("carpeta aceptada como informe")
	}
}

func TestSesionUnicaSinPerfil(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "ClienteA", Mods: []string{"ejemplo"}}}}
	log := func(ruta string, min float64) map[string]any {
		return map[string]any{"ruta": ruta, "latest_log": hace(min), "logs": []map[string]any{{"archivo": ruta + "/logs/latest.log", "modificado": hace(min), "mods": []mod{{ID: "ejemplo"}}}}}
	}
	for altas, juegos := range map[int][]map[string]any{
		1: {log("/juego/a", 3), log("/juego/b", 90), {"ruta": "/juego/c", "latest_log": hace(-60)}},
		0: {log("/juego/a", 3), {"ruta": "/juego/b", "latest_log": hace(4)}},
	} {
		b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "plataforma": "linux", "secciones": []map[string]any{
			{"nombre": "JAVAW", "estado": "ok", "datos": []map[string]any{{"pid": 7, "inicio": hace(15), "minecraft": true, "perfil": ""}}},
			{"nombre": "JUEGO", "estado": "ok", "datos": juegos},
		}})
		r, err := Analizar(b, f)
		if err != nil || len(niveles(r, "ALTA")) != altas {
			t.Errorf("esperadas %d: %v %v", altas, err, niveles(r, "ALTA"))
		}
	}
}

func TestJarBorradoYReemplazado(t *testing.T) {
	viejo, nuevo := strings.Repeat("a", 64), strings.Repeat("b", 64)
	b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "plataforma": "linux", "secciones": []map[string]any{
		{"nombre": "JAVAW", "estado": "ok", "hallazgos": []map[string]any{
			{"nivel": "MEDIA", "texto": "opciones -javaagent al inicio: 1", "hora": hace(15), "rutas": []string{"/juego/x.jar"}}}},
		{"nombre": "JARS", "estado": "ok", "hallazgos": []map[string]any{
			{"nivel": "MEDIA", "texto": "x.jar declara un agente Java", "hora": hace(20), "sha256": viejo, "rutas": []string{"/juego/x.jar"}}},
			"datos": []map[string]any{
				{"ruta": "/juego/x.jar", "sha256": viejo, "borrado": true, "abierto": true, "mods": []mod{{ID: "ejemplo"}}},
				{"ruta": "/juego/x.jar", "sha256": nuevo, "mods": []mod{{ID: "limpio"}}}}},
	}})
	r, err := Analizar(b, &Firmas{Clientes: []Cliente{{Nombre: "ClienteA", Mods: []string{"ejemplo"}}}})
	if err != nil || len(r.Hallazgos) != 3 {
		t.Fatalf("%v %+v", err, r)
	}
	for _, h := range r.Hallazgos {
		if p := strings.Join(h.Prueba, "\n"); !strings.Contains(p, viejo) || strings.Contains(p, nuevo) || strings.Contains(p, "limpio") {
			t.Errorf("%s: %s", h.Titulo, p)
		}
	}
	if len(r.Archivos) != 1 || r.Archivos[0].Estado != "borrado, abierto por Minecraft" {
		t.Errorf("%+v", r.Archivos)
	}
}
