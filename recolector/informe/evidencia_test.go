package informe

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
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
			procs = append(procs, map[string]any{"pid": 2 + i, "minecraft": true, "inicio": hace(5), "textos": []string{"prueba", "ejemplo"}})
		}
		b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "secciones": []map[string]any{
			{"nombre": "JAVAW", "estado": "ok", "datos": procs},
			{"nombre": "PREFETCH", "estado": "ok", "datos": map[string]any{"archivos": []map[string]any{pf("X.pf", "X.EXE", hace(3), `D:\X.EXE`)}}},
		}})
		r, _ := Analizar(b, &Firmas{Clientes: []Cliente{{Nombre: "ClienteA", Memoria: []string{"prueba", "ejemplo"}}}})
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
	f.Clientes = append(f.Clientes, Cliente{Nombre: "ClienteB", Memoria: []string{" "}}, Cliente{Nombre: "ClienteC"})
	coincidencias, comparados := f.CompararMemoria([]string{"CADENA DE EJEMPLO", "mensaje privado"})
	if comparados != 1 {
		t.Fatal("se contaron clientes sin indicadores de memoria")
	}
	if sinCoincidencias, n := f.CompararMemoria([]string{"sin coincidencias"}); n != 1 || len(sinCoincidencias) != 0 {
		t.Fatal("se confundió una comparación sin resultados con una omitida")
	}
	if _, n := f.CompararMemoria(nil); n != 0 {
		t.Fatal("se contaron comparaciones sin textos")
	}
	b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "secciones": []map[string]any{
		{"nombre": "JAVAW", "estado": "ok", "datos": []map[string]any{{"pid": 7, "inicio": hace(15), "minecraft": true, "coincidencias_memoria": coincidencias}}},
	}})
	r, err := Analizar(b, nil)
	if err != nil || len(r.Hallazgos) != 1 || r.Hallazgos[0].Nivel != "MEDIA" || !strings.Contains(Texto(r), "1 de 2 indicadores") || strings.Contains(string(b), "EJEMPLO") || strings.Contains(string(b), "privado") {
		t.Fatal("resumen de memoria inválido")
	}
}

func TestCobertura(t *testing.T) {
	var secs []map[string]any
	for _, nombre := range seccionesEsperadas {
		s := map[string]any{"nombre": nombre, "estado": "ok"}
		if nombre == "JARS" || nombre == "JUEGO" {
			s["datos"] = []any{}
		}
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
				java = append(java, map[string]any{"pid": i + 7, "inicio": hace(15), "minecraft": true, "perfil": "/juego"})
			}
			for i, n := range tc.archivos {
				logs = append(logs, map[string]any{"archivo": "/juego/logs/" + n, "hora_lista": hora(hace(14)), "modificado": hace(3 - float64(i)), "mods": []mod{{ID: "ejemplo", Version: "1.2"}}})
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
			if tc.altas > 0 && (r.Cliente != "ClienteA" || !r.Hallazgos[0].Hora.Equal(hace(14)) || len(r.Hallazgos[0].Rutas) != 1 || base(r.Hallazgos[0].Rutas[0]) != "latest.log") {
				t.Fatalf("la rotación alteró la evidencia reciente: %+v", r.Hallazgos[0])
			}
		})
	}
}

func TestRegistroYDescarga(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "Demo", Mods: []string{"demo"}, DNS: []string{"demo.example"}}}}
	instalado := []mod{{ID: "demo", Version: "1.0", Cargador: "fabric"}}
	archivado := map[string]any{"archivo": "anterior.log.gz", "modificado": hace(95), "mods": instalado}
	actual := map[string]any{"archivo": "latest.log", "hora_lista": hora(hace(95.9)), "modificado": hace(1.65), "mods": instalado}
	for _, reciente := range []bool{false, true} {
		logs := []map[string]any{archivado}
		if reciente {
			logs = append([]map[string]any{actual}, logs...)
		}
		b, err := json.Marshal(map[string]any{"version": "0.9.4", "ss_iniciada": ss, "secciones": []map[string]any{
			{"nombre": "JAVAW", "estado": "ok", "datos": []map[string]any{{"pid": 7, "inicio": hace(96), "minecraft": true, "perfil": `C:\juego`}}},
			{"nombre": "DNS", "estado": "ok", "datos": []map[string]any{{"nombre": "demo.example"}}},
			{"nombre": "JUEGO", "estado": "ok", "datos": []map[string]any{{"ruta": `C:\juego`, "logs": logs}}},
			{"nombre": "JARS", "estado": "ok", "datos": []jarDisco{
				{Ruta: `C:\juego\mods\uno.jar`, Origen: "minecraft", Mods: instalado},
				{Ruta: `C:\Downloads\dos.jar`, Origen: "perfil", Mods: []mod{{ID: "demo", Version: "2.0", Cargador: "fabric"}}},
			}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		r, err := Analizar(b, f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(r.Cliente, "sin evidencia de uso actual") == reciente {
			t.Fatalf("resumen con registro reciente %t: %s", reciente, r.Cliente)
		}
		if reciente {
			h := r.Hallazgos[0]
			if h.Tipo != "Registro del juego" || !strings.Contains(h.Que, "latest.log") || !h.Hora.Equal(hace(95.9)) || !strings.Contains(h.Titulo, "PID 7") || !strings.Contains(h.Prueba[0], hora(hace(1.65))) {
				t.Fatal(h.Titulo)
			}
		}
		archivos := 0
		for _, h := range r.Hallazgos {
			if h.Seccion != "JARS" {
				continue
			}
			archivos++
			descarga := base(h.Rutas[0]) == "dos.jar"
			if strings.Contains(h.Titulo, "solo en disco") != descarga || strings.Contains(strings.Join(h.Prueba, " "), "mismo ID y versión") == descarga {
				t.Fatal(h.Titulo, h.Prueba)
			}
		}
		if archivos != 2 || !strings.Contains(Texto(r), "1 h 35 min antes de la SS") {
			t.Fatal("faltan archivos o la hora del registro archivado")
		}
	}
}

func TestRegistroDeOtraInstancia(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "ClienteA", Mods: []string{"ejemplo"}}}}
	for perfil, altas := range map[string]int{"/juego/a": 1, "/juego/b": 0, "": 0} {
		b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "plataforma": "linux", "secciones": []map[string]any{
			{"nombre": "JAVAW", "estado": "ok", "datos": []map[string]any{
				{"pid": 7, "inicio": hace(15), "minecraft": true, "perfil": perfil}, {"pid": 8, "inicio": hace(9), "minecraft": true, "perfil": "/juego/c"}}},
			{"nombre": "JUEGO", "estado": "ok", "datos": []map[string]any{{"ruta": "/juego/a", "logs": []map[string]any{
				{"archivo": "/juego/a/logs/latest.log", "hora_lista": hora(hace(14)), "modificado": hace(3), "mods": []mod{{ID: "ejemplo"}}}}}}},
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
		if pruebas, _ := cl.coincidencias(j); len(pruebas) != 1 {
			t.Errorf("%s sin detectar", nombre)
		}
	}
	if pruebas, _ := cl.coincidencias(jarDisco{Mods: []mod{{ID: "ejemplos", Mixins: []string{"ejemplos.mixins.json"}, Clases: []string{"demo.ejemplos.Main"}}}}); len(pruebas) != 0 {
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
	if h := porRuta["/tmp/otra-copia.jar"]; h.Nivel != "MEDIA" || h.Tipo != "En disco" {
		t.Fatal("se atribuyó uso a la copia en disco")
	}
	for _, ruta := range []string{"/tmp/abierto.jar.disabled", "/tmp/borrado.jar.disabled"} {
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

func TestVinculoConElArranque(t *testing.T) {
	inicio := time.Date(2026, 12, 6, 23, 59, 55, 850000000, ss.Location())
	if _, ok := horaLista("00:00:02", inicio, inicio.Add(24*time.Hour)); !ok {
		t.Fatal("se descartó una hora que solo ocurrió una vez")
	}
	if _, ok := horaLista("00:00:02", inicio, inicio.Add(25*time.Hour)); ok {
		t.Fatal("la hora sin fecha coincide con dos días")
	}
	perfil := `C:\Juego`
	confirmado := true
	p := procesoJava{PID: 7, Minecraft: &confirmado, Inicio: inicio, Perfil: &perfil}
	a := analisis{c: crudo{Inicio: inicio.Add(time.Hour)}, lectura: inicio.Add(time.Hour)}
	const ruta = "c:/juego/logs/latest.log"
	for _, tc := range []struct {
		nombre, hora string
		parcial      bool
		espera       int
	}{
		{"mismo segundo", "23:59:55", false, registroReciente},
		{"medianoche", "00:00:02", false, registroReciente},
		{"lista anterior", "23:59:54", false, registroSinSesion},
		{"hora ausente", "", false, registroSinSesion},
		{"hora inválida", "24:00:01", false, registroSinSesion},
		{"después de la escritura", "00:00:40", false, registroSinSesion},
		{"lista incompleta", "00:00:02", true, registroSinSesion},
	} {
		t.Run(tc.nombre, func(t *testing.T) {
			a.sesiones = []procesoJava{p}
			clase, fecha, pid := a.claseRegistro(ruta, inicio.Add(time.Minute/2), tc.hora, tc.parcial)
			if clase != tc.espera || (pid == 7) != (clase == registroReciente) {
				t.Fatal(clase, pid)
			}
			if clase == registroReciente && (hora(fecha) != tc.hora || fecha.Before(inicio.Truncate(time.Second))) {
				t.Fatal(fecha)
			}
		})
	}
	sinPerfil, sinConfirmar := p, p
	sinPerfil.Perfil = nil
	sinConfirmar.Minecraft = nil
	for _, sesiones := range [][]procesoJava{{sinPerfil}, {sinConfirmar}, {p, p}} {
		a.sesiones = sesiones
		if clase, _, _ := a.claseRegistro(ruta, inicio.Add(time.Minute), "00:00:02", false); clase != registroSinSesion {
			t.Fatal("sesión ambigua atribuida al juego")
		}
	}
	a.sesiones = []procesoJava{p}
	if clase, _, _ := a.claseRegistro(ruta, inicio.Add(45*time.Minute), "00:33:00", false); clase != registroSinSesion {
		t.Fatal("lista ajena al arranque")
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

func TestCargadorConAcceso(t *testing.T) {
	for _, tc := range []struct {
		nombre, acceso       string
		validada, confirmado bool
		nivel                string
	}{
		{"permiso de escritura", "0x20", true, true, "ALTA"},
		{"firma sin validar", "0x20", false, true, "MEDIA"},
		{"consulta", "0x400", true, true, "MEDIA"},
		{"otro Java", "0x22", true, false, "MEDIA"},
	} {
		t.Run(tc.nombre, func(t *testing.T) {
			proceso := map[string]any{"pid": 99, "ruta": `C:\apps\demo.exe`, "firmante": "Empresa Ejemplo LLC", "firmado": tc.validada, "acceso": tc.acceso}
			b, _ := json.Marshal(map[string]any{"ss_iniciada": ss, "secciones": []map[string]any{
				{"nombre": "PROCESOS", "estado": "ok", "datos": []any{proceso}},
				{"nombre": "JAVAW", "estado": "ok", "datos": []map[string]any{{"pid": 7, "inicio": hace(10), "minecraft": tc.confirmado, "handles_con_escritura": []any{proceso}}}},
			}})
			r, err := Analizar(b, firmasX)
			if err != nil || len(r.Hallazgos) != 1 || r.Hallazgos[0].Nivel != tc.nivel || r.Hallazgos[0].Cliente != "ClienteX" {
				t.Fatalf("%v %+v", err, r)
			}
			if (r.Hallazgos[0].Tipo == "Acceso al juego") != tc.confirmado {
				t.Fatal(r.Hallazgos[0])
			}
		})
	}
}

func TestCoberturaMemoriaWindows(t *testing.T) {
	for _, bytes := range []int{0, 12345} {
		b, _ := json.Marshal(map[string]any{"version": "0.9.5", "ss_iniciada": ss, "secciones": []map[string]any{
			{"nombre": "JARS", "estado": "ok", "datos": []any{}},
			{"nombre": "JUEGO", "estado": "ok", "datos": []any{}},
			{"nombre": "JAVAW", "estado": "ok", "datos": []map[string]any{{"pid": 7, "inicio": hace(10), "minecraft": true,
				"bytes_leidos": bytes, "clientes_comparados": 1, "clientes_lista": 5, "coincidencias_memoria": []Coincidencia{{Cliente: "ClienteX", Cantidad: 2, Total: 2}}}}},
		}})
		r, err := Analizar(b, firmasX)
		if err != nil {
			t.Fatal(err)
		}
		if bytes == 0 {
			if len(r.Hallazgos) != 0 || !strings.Contains(resumenCobertura(r), "sin lectura de memoria") {
				t.Fatal("se aceptaron coincidencias sin lectura", r.Hallazgos)
			}
		} else if len(niveles(r, "ALTA")) != 1 || !strings.Contains(resumenCobertura(r), "1/5 clientes") {
			t.Fatal(resumenCobertura(r), r.Hallazgos)
		}
		registro, err := Registro(b, firmasX)
		var salida registroSalida
		if err != nil || json.Unmarshal(registro, &salida) != nil || slices.Contains(salida.Cobertura.FuentesParciales, "JAVAW") != (bytes == 0) {
			t.Fatal(err, salida.Cobertura)
		}
	}
}

func TestCopiaAcortaSoloElHistorial(t *testing.T) {
	r := &Resultado{Hallazgos: []Hallazgo{{Seccion: "JUEGO", Tipo: "Registro archivado", Rutas: []string{"uno.log.gz", "dos.log.gz", "tres.log.gz", "cuatro.log.gz"}, Prueba: []string{"uno", "dos", "tres", "cuatro"}}}}
	copia := texto(r, 30)
	if !strings.Contains(copia, "3 de 4 registros") || strings.Contains(copia, "cuatro") || !strings.Contains(Texto(r), "cuatro.log.gz") {
		t.Fatal(copia)
	}
}
