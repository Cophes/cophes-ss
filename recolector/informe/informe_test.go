package informe

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

var (
	ss      = time.Date(2026, 12, 3, 10, 6, 30, 0, time.FixedZone("CST", -6*3600))
	hace    = func(m float64) time.Time { return ss.Add(time.Duration(-m * float64(time.Minute))) }
	lunarJW = `C:\Users\Jugador\.lunarclient\jre\zulu\bin\javaw.exe`
)

func pf(archivo, programa string, ult time.Time, cargados ...string) map[string]any {
	return map[string]any{"archivo": archivo, "programa": programa, "ejecuciones": 1, "ultimas": []time.Time{ult}, "cargados": cargados}
}

func caso(cheat bool, extraPF []map[string]any, extraUSN []map[string]any) []byte {
	const c, e = `\VOLUME{01dd6b7dfae16f19-22FAEC37}`, `\VOLUME{01dd4d77bfb76378-82C07C43}`
	archivos := []map[string]any{
		pf("JAVAW.EXE-83F1B132.pf", "JAVAW.EXE", hace(10.1),
			c+`\USERS\JUGADOR\.LUNARCLIENT\JRE\ZULU\BIN\JAVAW.EXE`,
			c+`\USERS\JUGADOR\.LUNARCLIENT\OFFLINE\MULTIVER\LUNAR.JAR`,
			c+`\USERS\JUGADOR\APPDATA\LOCAL\TEMP\LUNAR-FABRIC-SHIM-R6JBQU\ICHOR-0.0.0.JAR`,
			c+`\USERS\JUGADOR\APPDATA\LOCAL\TEMP\LUNAR-FABRIC-SHIM-R6JBQU\MIXINEXTRAS-0.5.5.JAR`),
	}
	usn := []map[string]any{
		{"hora": hace(10.15), "tipo": "borrado_directo", "nombre": "lunar.jar", "carpeta": `C:\Users\Jugador\.lunarclient\offline\multiver`},
	}
	if cheat {
		archivos = append(archivos,
			pf("JAVAW.EXE-2BC86572.pf", "JAVAW.EXE", hace(5.17),
				c+`\PROGRAM FILES\ECLIPSE ADOPTIUM\JRE-21\BIN\JAVAW.EXE`, e+`\EJEMPLO.JAR`,
				c+`\USERS\JUGADOR\APPDATA\LOCAL\TEMP\21566431-796ED094.DLL`),
			pf("JAVA.EXE-A4E2B1D7.pf", "JAVA.EXE", hace(3.9), c+`\PROGRAM FILES\ECLIPSE ADOPTIUM\JRE-21\BIN\JAVA.EXE`))
		usn = append(usn, map[string]any{"hora": hace(5.12), "tipo": "borrado_directo", "nombre": "21566431-796ed094.dll", "carpeta": `C:\Users\Jugador\AppData\Local\Temp`})
	}
	archivos = append(archivos, extraPF...)
	usn = append(usn, extraUSN...)
	sec := func(nombre, estado string, datos any, h ...map[string]any) map[string]any {
		return map[string]any{"nombre": nombre, "estado": estado, "ms": 10, "hallazgos": h, "datos": datos}
	}
	h := func(nivel, texto string) map[string]any { return map[string]any{"nivel": nivel, "texto": texto} }
	b, _ := json.Marshal(map[string]any{
		"version": "0.4.0", "ss_iniciada": ss, "arranque": hace(15.5), "equipo": "PC", "windows": "Windows 11",
		"secciones": []map[string]any{
			sec("PROCESOS", "ok", nil, h("ok", "226 procesos abiertos"), h("", "sin firma: bash.exe (PID 1)")),
			sec("JAVAW", "ok", []map[string]any{{"pid": 4444, "ruta": lunarJW, "inicio": hace(10.1), "textos": []string{"GET /x HTTP/1.1", "Host: cliente.example"}}},
				h("ok", "PID 4444: sin codigo inyectado"), h("", "System (PID 4) puede escribir en javaw")),
			sec("DNS", "error", nil, h("NC", "Windows no entregó la caché DNS (vacía o desactivada)")),
			sec("VENTANAS", "ok", nil, h("", "2 monitores (AnyDesk muestra uno a la vez)")),
			sec("RASTROS BORRADOS (USN)", "ok", map[string]any{"eventos": usn}),
			sec("PREFETCH", "ok", map[string]any{"archivos": archivos, "jars_java": []map[string]any{
				{"ruta": `EJEMPLO.JAR`}, {"ruta": `C:\USERS\JUGADOR\.LUNARCLIENT\OFFLINE\MULTIVER\LUNAR.JAR`}}}),
			sec("BAM", "ok", []map[string]any{{"ruta": `C:\Program Files\Eclipse Adoptium\jre-21\bin\javaw.exe`, "ultima": hace(3.3)}}),
		},
	})
	return b
}

func niveles(r *Resultado, nivel string) []string {
	var t []string
	for _, h := range r.Hallazgos {
		if h.Nivel == nivel {
			t = append(t, h.Titulo)
		}
	}
	return t
}

func TestInyectado(t *testing.T) {
	r, err := Analizar(caso(true, nil, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	altas := niveles(r, "ALTA")
	if r.Veredicto != "HALLAZGOS" || len(altas) != 1 || len(niveles(r, "MEDIA")) != 1 {
		t.Fatalf("veredicto %q, ALTA %q, MEDIA %q", r.Veredicto, altas, niveles(r, "MEDIA"))
	}
	todo := strings.Join(append(altas, niveles(r, "MEDIA")...), "\n")
	for _, x := range []string{`EJEMPLO.JAR`, "5 min 10 s antes de la SS", "21566431-796ED094.DLL", "a los 3 s"} {
		if !strings.Contains(todo, x) {
			t.Errorf("falta %q en %q", x, todo)
		}
	}
	if strings.Contains(todo, "LUNAR") || strings.Contains(todo, "ICHOR") {
		t.Errorf("jars de Lunar como hallazgo: %q", todo)
	}
	if r.Juego != "Lunar (según ruta) abierto desde 09:56:24, PID 4444" {
		t.Errorf("juego %q", r.Juego)
	}
	if len(r.NoComprobado) < 1 || !strings.HasPrefix(r.NoComprobado[0], "DNS: ") {
		t.Errorf("no comprobado %q", r.NoComprobado)
	}
	for i := 1; i < len(r.Linea); i++ {
		if r.Linea[i].Hora.Before(r.Linea[i-1].Hora) {
			t.Fatalf("linea de tiempo desordenada en %d", i)
		}
	}
	if !strings.Contains(Texto(r), "sin jar visible") {
		t.Error("la linea de tiempo no muestra el java.exe sin jar")
	}
}

func TestFirmas(t *testing.T) {
	f := &Firmas{Clientes: []Cliente{{Nombre: "ClienteA", Memoria: []string{"host: CLIENTE.example"}}}}
	r, _ := Analizar(caso(true, nil, nil), f)
	if r.Cliente != "ClienteA" || r.Veredicto != "HALLAZGOS" || len(niveles(r, "ALTA")) != 1 || len(niveles(r, "MEDIA")) != 2 {
		t.Fatalf("%q %q", r.TituloVeredicto(), niveles(r, "ALTA"))
	}
	if strings.Contains(strings.ToLower(Texto(r)), "cliente.example") {
		t.Error("el informe muestra el texto de la firma")
	}
}

func TestFirmasDisco(t *testing.T) {
	b, _ := json.Marshal(map[string]any{
		"version": "0.4.0", "ss_iniciada": ss, "equipo": "PC", "windows": "Windows 11",
		"secciones": []map[string]any{
			{"nombre": "JUEGO", "estado": "ok", "ms": 10, "datos": []map[string]any{{"ruta": `C:\u\.minecraft`,
				"entradas": []map[string]any{{"nombre": "clienteb", "carpeta": true}}}}},
			{"nombre": "JARS", "estado": "ok", "ms": 10, "datos": []map[string]any{
				{"ruta": `C:\u\Downloads\abc.jar`, "paquetes": []string{"ejemplo/clienteb/gui"}},
				{"ruta": `C:\u\mods\x.jar`, "mods": []map[string]any{{"id": "clientec"}}},
				{"ruta": `C:\u\mods\y.jar`, "paquetes": []string{"ejemploX/a"}},
			}},
		},
	})
	f := &Firmas{Clientes: []Cliente{
		{Nombre: "ClienteB", Carpetas: []string{"clienteb"}, Paquetes: []string{"ejemplo/clienteb"}},
		{Nombre: "ClienteC", Mods: []string{"clientec"}},
	}}
	r, err := Analizar(b, f)
	if err != nil {
		t.Fatal(err)
	}
	cuenta := map[string]int{}
	for _, h := range r.Hallazgos {
		if h.Nivel == "MEDIA" && h.Tipo == "En disco" {
			cuenta[h.Cliente]++
		}
	}
	if cuenta["ClienteB"] != 1 || cuenta["ClienteC"] != 1 || len(r.Hallazgos) != 3 || r.Hallazgos[0].Tipo != "Carpeta en disco" || r.Hallazgos[0].Nivel != "MEDIA" {
		t.Fatalf("archivos por cliente %v, hallazgos %+v", cuenta, r.Hallazgos)
	}
}

func TestLecturaParcial(t *testing.T) {
	r, _ := Analizar(caso(false, nil, nil), nil)
	if r.Veredicto != "ANÁLISIS INCOMPLETO" || len(r.Hallazgos) != 0 {
		t.Fatalf("%+v %+v", r.TituloVeredicto(), r.Hallazgos)
	}
	if strings.Join(r.Revisado, " ") != "PROCESOS JAVAW VENTANAS RASTROS BORRADOS (USN) PREFETCH BAM" {
		t.Errorf("revisado %q", r.Revisado)
	}
}

func TestInstaladorYLibreria(t *testing.T) {
	const c = `\VOLUME{01dd6b7dfae16f19-22FAEC37}`
	r, _ := Analizar(caso(false,
		[]map[string]any{pf("JAVAW.EXE-11111111.pf", "JAVAW.EXE", hace(4),
			c+`\PROGRAM FILES\JAVA\BIN\JAVAW.EXE`, c+`\USERS\JUGADOR\DOWNLOADS\FABRIC-INSTALLER-1.0.1.JAR`,
			c+`\USERS\JUGADOR\APPDATA\LOCAL\TEMP\JNA-123\JNA4567.DLL`)},
		[]map[string]any{{"hora": hace(3.5), "tipo": "borrado_directo", "nombre": "jna4567.dll", "carpeta": `C:\Users\Jugador\AppData\Local\Temp\JNA-123`}}), nil)
	if r.Veredicto != "HALLAZGOS" || len(niveles(r, "MEDIA")) != 2 {
		t.Fatalf("%+v %+v", r.Veredicto, r.Hallazgos)
	}
	if !strings.Contains(Texto(r), `C:\USERS\JUGADOR\DOWNLOADS\FABRIC-INSTALLER-1.0.1.JAR`) {
		t.Errorf("volumen sin traducir: %q", niveles(r, "MEDIA"))
	}
}

// SS_CORPUS=<carpeta> go test -run TestCorpus -v ./informe/ analiza cada SS guardada y muestra el veredicto.
func TestCorpus(t *testing.T) {
	dir := os.Getenv("SS_CORPUS")
	if dir == "" {
		t.Skip("SS_CORPUS sin definir")
	}
	rutas, _ := filepath.Glob(filepath.Join(dir, "*.json*"))
	if len(rutas) == 0 {
		t.Fatal("SS_CORPUS sin informes")
	}
	firmas := FirmasIncluidas()
	var casos, extras, ausentes int
	for _, ruta := range rutas {
		if !strings.HasSuffix(ruta, ".json") && !strings.HasSuffix(ruta, ".json.gz") {
			continue
		}
		b, err := Abrir(ruta)
		if err == nil {
			var r *Resultado
			if r, err = Analizar(b, firmas); err == nil {
				if esperados, ok := clientesEsperados(t, ruta); ok {
					casos++
					detectados := clientesDetectados(r)
					for _, x := range detectados {
						if !slices.Contains(esperados, x) {
							extras++
						}
					}
					for _, x := range esperados {
						if !slices.Contains(detectados, x) {
							ausentes++
						}
					}
					if !slices.Equal(esperados, detectados) {
						t.Errorf("%s: no coinciden los clientes esperados", filepath.Base(ruta))
					}
				}
				t.Logf("%-45s %-16s ALTA %d · MEDIA %d · NC %d", filepath.Base(ruta), r.Veredicto, len(niveles(r, "ALTA")), len(niveles(r, "MEDIA")), len(r.NoComprobado))
				continue
			}
		}
		t.Errorf("%s: %v", ruta, err)
	}
	t.Logf("Casos etiquetados %d · coincidencias de más %d · ausentes %d", casos, extras, ausentes)
}

// TestPantalla recorre las vistas con el teclado. Con -v imprime cada pantalla (sin colores).
func TestPantalla(t *testing.T) {
	r, _ := Analizar(caso(true, nil, nil), nil)
	p := &pantalla{r: r, rutaJSON: filepath.Join(t.TempDir(), "SS-x.json.gz")}
	p.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	teclas := []tea.KeyMsg{{}, {Type: tea.KeyDown}, {Type: tea.KeyEnter}, {Type: tea.KeyEsc}, {Type: tea.KeyTab}, {Type: tea.KeyTab}, {Type: tea.KeyTab},
		{Type: tea.KeyRunes, Runes: []rune("e")}}
	esperado := []string{"› ALTA   21566431", "› MEDIA  EJEMPLO", "Límite", "COBERTURA", "Ruta", "SS iniciada", "PROCESOS  lectura ok", "informe guardado"}
	for i, k := range teclas {
		if i > 0 {
			p.Update(k)
		}
		v := ansi.Strip(p.View())
		if n := strings.Count(v, "\n") + 1; n > 30 {
			t.Errorf("paso %d: %d filas en una consola de 30", i, n)
		}
		if !strings.Contains(v, esperado[i]) {
			t.Errorf("paso %d: falta %q", i, esperado[i])
		}
		t.Logf("paso %d\n%s", i, v)
	}
	if _, err := os.Stat(strings.TrimSuffix(p.rutaJSON, ".json.gz") + ".txt"); err != nil {
		t.Error(err)
	}
}

// TestClics busca cada texto en la pantalla y pulsa encima, también con una consola baja.
func TestClics(t *testing.T) {
	datos := bytes.Replace(casoCargador(), []byte(`"secciones":[`), []byte(`"secciones":[{"nombre":"JARS","estado":"ok","datos":[{"sha256":"`+strings.Repeat("ab", 32)+`","clases":9,"mods":[{"id":"modx","cargador":"fabric"}]}]},`), 1)
	r, err := Analizar(datos, firmasX)
	if err != nil {
		t.Fatal(err)
	}
	for _, alto := range []int{40, 11} {
		var copiado, abierto string
		p := &pantalla{r: r, paraPegar: func() string { return textoParaPegar(r, datos, firmasX) },
			copiar: func(s string) error { copiado = s; return nil }, abrir: func(s string) error { abierto = s; return nil }}
		p.Update(tea.WindowSizeMsg{Width: 120, Height: alto})
		pulsar := func(texto string, b tea.MouseButton) {
			t.Helper()
			filas := strings.Split(ansi.Strip(p.View()), "\n")
			filas = filas[max(0, len(filas)-alto):]
			for y, f := range filas {
				if i := strings.Index(f, texto); i >= 0 {
					p.Update(tea.MouseMsg{X: ansi.StringWidth(f[:i]), Y: y, Button: b, Action: tea.MouseActionPress})
					return
				}
			}
			t.Fatalf("alto %d: no se ve %q\n%s", alto, texto, strings.Join(filas, "\n"))
		}
		pulsar("› ", tea.MouseButtonLeft)
		if !p.detalle || p.sel != 0 {
			t.Fatalf("alto %d: el clic no abrió el hallazgo", alto)
		}
		if alto == 40 {
			p.Update(tea.KeyMsg{Type: tea.KeyEsc})
			pulsar("posible cargador", tea.MouseButtonLeft)
			pulsar("mismo nombre en", tea.MouseButtonLeft)
			if copiado != `C:\Users\Jugador\Downloads\tools\cargador.exe` {
				t.Errorf("copia con otro nombre: %q", copiado)
			}
		}
		p.Update(tea.KeyMsg{Type: tea.KeyTab})
		ruta := r.Archivos[0].Ruta
		pulsar(base(ruta), tea.MouseButtonLeft)
		pulsar(base(ruta), tea.MouseButtonRight)
		if copiado != ruta || abierto != ruta {
			t.Errorf("alto %d: copiado %q, abierto %q, se esperaba %q", alto, copiado, abierto, ruta)
		}
		pulsar("COPIAR INFORME", tea.MouseButtonLeft)
		if !strings.Contains(copiado, ruta) || !strings.Contains(copiado, "REGISTRO TÉCNICO · resumen sin inventario de JAR\nOtros mods de JAR principales (sin los identificados por firmas): modx\n{") {
			t.Errorf("alto %d: informe incompleto\n%s", alto, copiado)
		}
		var resumen registroSalida
		linea := copiado[strings.LastIndex(copiado, "\n{")+1:]
		if json.Unmarshal([]byte(linea), &resumen) != nil || !resumen.Cobertura.Truncado || resumen.Cobertura.Omitidos.Jars != 1 {
			t.Fatal("la copia no declara el inventario omitido")
		}
		if alto == 40 {
			pulsar("línea de tiempo", tea.MouseButtonLeft)
			if p.vista != 2 {
				t.Errorf("el clic en el menú dejó la vista %d", p.vista)
			}
		}
	}
	for frase, ruta := range map[string]string{
		`mismo nombre ejecutado desde E:\X a b\C.EXE (último 17:18:22)`: `E:\X a b\C.EXE`,
		`movido de C:\a a D:\b (17:00:00)`:                              `D:\b`,
		`mismo nombre en /home/x/mod (1).jar`:                           `/home/x/mod (1).jar`,
	} {
		if m := reRutaEnTexto.FindStringSubmatch(frase); m == nil || m[1] != ruta {
			t.Errorf("%q: %q", frase, m)
		}
	}
	if s := sinControl("a\nb\x1b[2Jc", ""); s != "a b [2Jc" {
		t.Errorf("control sin quitar: %q", s)
	}
}

var firmasX = &Firmas{Clientes: []Cliente{{Nombre: "ClienteX", DNS: []string{"clientex.example"}, Carpetas: []string{".clientex"},
	Firmantes: []string{"Empresa Ejemplo LLC"}, Canales: []string{"clientex."}}}}

func casoCargador() []byte {
	ss := time.Date(2026, 12, 15, 18, 3, 0, 0, time.FixedZone("CST", -6*3600))
	h := func(hh, mm, s int) time.Time { return time.Date(2026, 12, 15, hh, mm, s, 0, ss.Location()) }
	const c, e = `\VOLUME{01dd6b7dfae16f19-22FAEC37}`, `\VOLUME{01dd4d77bfb76378-82C07C43}`
	no := false
	sec := func(nombre string, datos any, h ...map[string]any) map[string]any {
		return map[string]any{"nombre": nombre, "estado": "ok", "ms": 10, "hallazgos": h, "datos": datos}
	}
	b, _ := json.Marshal(map[string]any{
		"version": "0.6.0", "ss_iniciada": ss, "arranque": h(16, 30, 0), "equipo": "PC", "windows": "Windows 11",
		"secciones": []map[string]any{
			sec("PROCESOS", []map[string]any{{"pid": 21548, "ruta": `C:\Users\Jugador\AppData\Roaming\.minecraft\runtime\bin\javaw.exe`}}),
			sec("CANALES", []string{"mojo.5.123", "clientex.8f3a"}),
			sec("JAVAW", []map[string]any{{"pid": 21548, "ruta": `C:\Users\Jugador\AppData\Roaming\.minecraft\runtime\bin\javaw.exe`, "inicio": h(16, 50, 0)}},
				map[string]any{"nivel": "ALTA", "texto": "Minecraft (PID 21548) tiene un programa cargado en memoria sin archivo en disco (3.7 MB en 0x1F0000)"}),
			sec("DNS", []map[string]any{{"nombre": "online.clientex.example"}}),
			sec("RASTROS BORRADOS (USN)", map[string]any{"eventos": []map[string]any{
				{"hora": h(17, 18, 50), "tipo": "borrado_directo", "nombre": "x.dll", "carpeta": `C:\Users\Jugador\AppData\Roaming\.clientex\cache`}}}),
			sec("PREFETCH", map[string]any{"archivos": []map[string]any{{
				"archivo": "CARGADOR.EXE-1A2B3C4D.pf", "programa": "CARGADOR.EXE", "ejecuciones": 5,
				"ultimas":  []time.Time{h(17, 18, 22), h(17, 16, 3), h(17, 5, 38), h(17, 0, 10), h(16, 58, 1)},
				"cargados": []string{e + `\CARGADOR.EXE`, c + `\USERS\JUGADOR\APPDATA\ROAMING\.CLIENTEX\CACHE`},
				"ruta":     `E:\CARGADOR.EXE`, "existe": no}}}),
			sec("UBICACIONES", map[string]any{
				"archivos": []map[string]any{{"ruta": `C:\Users\Jugador\Downloads\tools\cargador.exe`, "creado": h(17, 40, 0), "modificado": h(16, 54, 0), "firmante": "Empresa Ejemplo LLC"}},
				"carpetas": []map[string]any{{"ruta": `C:\Users\Jugador\AppData\Roaming\.clientex`, "creada": h(16, 58, 2), "modificada": h(17, 18, 44)}}}),
		},
	})
	return b
}

func TestCargador(t *testing.T) {
	r, err := Analizar(casoCargador(), firmasX)
	if err != nil {
		t.Fatal(err)
	}
	if r.Cliente != "ClienteX" || r.Veredicto != "HALLAZGOS" {
		t.Fatalf("veredicto %q, hallazgos %q", r.TituloVeredicto(), niveles(r, "ALTA"))
	}
	n := 0
	for _, h := range r.Hallazgos {
		if h.Cliente == "ClienteX" && h.Nivel == "ALTA" {
			n++
		}
	}
	if n != 0 || len(niveles(r, "MEDIA")) != 5 {
		t.Fatalf("ALTA de ClienteX %d, MEDIA %q", n, niveles(r, "MEDIA"))
	}
	ar := r.archivo(`E:\CARGADOR.EXE`)
	if ar == nil || ar.Estado != "ya no está" || len(ar.Otras) != 1 || ar.Otras[0] != `mismo nombre en C:\Users\Jugador\Downloads\tools\cargador.exe` {
		t.Fatalf("archivo del cargador: %+v", ar)
	}
	if ar := r.archivo(`C:\Users\Jugador\AppData\Roaming\.clientex`); ar == nil || ar.Estado != "sigue ahí" {
		t.Fatalf("carpeta: %+v", ar)
	}
	txt := Texto(r)
	if strings.Contains(txt, "clientex.8f3a") || strings.Contains(txt, "clientex.example") {
		t.Error("el informe muestra el canal o el dominio de la firma")
	}
	if strings.Count(txt, "Se ejecuta E:\\CARGADOR.EXE") != 4 || !strings.Contains(txt, "ClienteX: se borra") {
		t.Errorf("faltan ejecuciones o borrados en la linea de tiempo:\n%s", txt)
	}
	if !strings.Contains(txt, "ARCHIVOS") || !strings.Contains(txt, ar.Motivo) {
		t.Errorf("bloque de archivos:\n%s", txt)
	}
}

func TestRaizSinFirmas(t *testing.T) {
	r, _ := Analizar(casoCargador(), nil)
	medias := strings.Join(niveles(r, "MEDIA"), "\n")
	if r.Veredicto != "HALLAZGOS" || !strings.Contains(medias, `CARGADOR.EXE ejecutado desde la raíz de E: con Minecraft abierto`) {
		t.Fatalf("%q\n%s", r.Veredicto, medias)
	}
}

func TestFirmasIncluidas(t *testing.T) {
	f := FirmasIncluidas()
	if f == nil || len(f.Clientes) == 0 {
		t.Fatal("firmas incluidas ilegibles")
	}
	for _, c := range f.Clientes {
		if c.Nombre == "" {
			t.Errorf("cliente sin nombre: %+v", c)
		}
	}
}
