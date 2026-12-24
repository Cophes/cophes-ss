package informe

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestRegistroMinimizaYSeparaObservacionDeSospecha(t *testing.T) {
	sha := strings.Repeat("A", 64)
	entrada := map[string]any{
		"version":     "0.7.1",
		"captura":     strings.Repeat("0f", 16),
		"plataforma":  "linux",
		"equipo":      "equipo-ficticio-no-exportar",
		"ss_iniciada": "2026-12-22T10:00:00Z",
		"secciones": []any{
			map[string]any{"nombre": "JAVAW", "estado": "ok", "datos": map[string]any{
				"ruta": `C:\Users\PersonaDemo\javaw.exe`, "argumentos": "--token=secreto-ficticio", "chat": "mensaje-ficticio-privado",
			}},
			map[string]any{"nombre": "JARS", "estado": "ok", "datos": []any{
				map[string]any{
					"ruta": `C:\Users\PersonaDemo\mods\mod_demo.jar`, "sha256": sha,
					"clases": 12, "nativos": []string{"native-demo.dll", `C:\ruta\privada\native-demo.so`},
					"mods":               []any{map[string]any{"id": "Demo_Mod.1", "cargador": "Fabric", "nombre": "Nombre privado ficticio", "version": "3.2", "entrypoints": []string{"org.demo.ClasePrivada"}}},
					"extension_enganosa": true,
					"manifiesto":         map[string]any{"Agent-Class": "org.demo.AgentePrivado", "Main-Class": "org.demo.Main"},
					"errores":            []string{"C:\\ruta\\privada\\detalle"},
				},
				map[string]any{
					"ruta": `D:\otra\copia.jar`, "sha256": strings.ToLower(sha),
					"clases": 12, "nativos": []string{"native-demo.dll"},
					"mods": []any{map[string]any{"id": "demo_mod.1", "cargador": "quilt"}},
				},
				map[string]any{
					"ruta": `C:\Users\PersonaDemo\mods\firmado.jar`, "sha256": strings.Repeat("b", 64),
					"clases": 99, "mods": []any{map[string]any{"id": "private_mod", "cargador": "forge"}},
				},
			}},
			map[string]any{"nombre": "JUEGO", "estado": "ok", "datos": []any{
				map[string]any{"ruta": `C:\Users\PersonaDemo\.minecraft`, "logs": []any{
					map[string]any{"archivo": `C:\Users\PersonaDemo\latest.log`, "mods": []any{
						map[string]any{"id": "log_only", "version": "v1"},
						map[string]any{"id": "LOG_ONLY", "version": "v2"},
						map[string]any{"id": "private_mod"},
						map[string]any{"id": "private_log_only"},
						map[string]any{"id": "minecraft"},
						map[string]any{"id": "has space"},
					}},
				}},
			}},
		},
	}
	b, err := json.Marshal(entrada)
	if err != nil {
		t.Fatal(err)
	}
	f := &Firmas{Clientes: []Cliente{{Nombre: "firma-ficticia-privada", Mods: []string{"private_mod", "private_log_only"}}}}
	registro, err := Registro(b, f)
	if err != nil {
		t.Fatal(err)
	}

	var got registroSalida
	if err := json.Unmarshal(registro, &got); err != nil {
		t.Fatal(err)
	}
	if got.Esquema != "minecraft-ss-registro" || got.Version != 2 || got.Plataforma != "linux" {
		t.Fatalf("cabecera inesperada: %+v", got)
	}
	if len(got.Observaciones.Jars) != 1 {
		t.Fatalf("JAR deduplicado o filtrado incorrectamente: %+v", got.Observaciones.Jars)
	}
	jar := got.Observaciones.Jars[0]
	if jar.SHA256 != strings.ToLower(sha) || jar.Clases != 12 || jar.Nativos != 2 || !jar.Agente || !jar.ExtensionEnganosa {
		t.Fatalf("observación JAR incompleta: %+v", jar)
	}
	if len(jar.Mods) != 2 || jar.Mods[0] != (registroMod{ID: "demo_mod.1", Cargador: "fabric"}) || jar.Mods[1] != (registroMod{ID: "demo_mod.1", Cargador: "quilt"}) {
		t.Fatalf("mods normalizados/deduplicados incorrectamente: %+v", jar.Mods)
	}
	if len(got.Observaciones.ModsEnLogSinJar) != 1 || got.Observaciones.ModsEnLogSinJar[0] != (registroModLog{ID: "log_only", Menciones: 2}) {
		t.Fatalf("mod del log sin JAR: %+v", got.Observaciones.ModsEnLogSinJar)
	}
	if len(got.Sospechas) != 3 {
		t.Fatalf("el mod de log sin JAR se trató como sospecha: %+v", got.Sospechas)
	}
	for _, tipo := range []string{"agente_java_declarado", "extension_enganosa_con_clases", "varios_cargadores_en_jar"} {
		encontro := false
		for _, s := range got.Sospechas {
			if s.Tipo == tipo {
				encontro = true
			}
		}
		if !encontro {
			t.Errorf("falta sospecha %q: %+v", tipo, got.Sospechas)
		}
	}
	for _, sospecha := range got.Sospechas {
		if sospecha.Tipo == "varios_cargadores_en_jar" && strings.Join(sospecha.Cargadores, ",") != "fabric,quilt" {
			t.Errorf("cargadores no ordenados: %+v", sospecha)
		}
	}

	for _, prohibido := range []string{
		"equipo-ficticio-no-exportar", "PersonaDemo", "mod_demo.jar", "latest.log", "argumentos",
		"secreto-ficticio", "mensaje-ficticio-privado", "native-demo.dll", "native-demo.so",
		"Nombre privado ficticio", "org.demo.ClasePrivada", "org.demo.AgentePrivado", "org.demo.Main",
		"ruta\\privada", "private_mod", "private_log_only", "2026-12-22", "3.2",
	} {
		if strings.Contains(string(registro), prohibido) {
			t.Errorf("se filtró %q en %s", prohibido, registro)
		}
	}
	if len(got.Clientes) != 1 || got.Clientes[0].Nombre != "firma-ficticia-privada" || got.Clientes[0].Nivel != "MEDIA" || got.Captura != strings.Repeat("0f", 16) {
		t.Fatalf("clientes o captura: %+v", got)
	}
	if c := got.Observaciones.JarsConocidos; len(c) != 1 || c[0] != (registroConocido{SHA256: strings.Repeat("b", 64), Cliente: "firma-ficticia-privada", Nuevo: true}) {
		t.Fatalf("JAR conocidos: %+v", c)
	}
	verificaClavesRegistro(t, registro)
}

func TestRegistroOcultaJARNeutroDeCarpetaPersonalWindows(t *testing.T) {
	entrada := `{"version":"0.7.1","secciones":[{"nombre":"JARS","estado":"ok","datos":[{"ruta":"C:\\Users\\PersonaDemo\\Downloads\\lib.jar","origen":"descargas","sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","clases":500,"nativos":["library-native.dll"]}]},{"nombre":"JUEGO","estado":"ok","datos":[]}]}`
	registro, err := Registro([]byte(entrada), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got registroSalida
	if err := json.Unmarshal(registro, &got); err != nil {
		t.Fatal(err)
	}
	if got.Plataforma != "windows" || len(got.Observaciones.Jars) != 0 {
		t.Fatalf("se exportó JAR neutro de carpeta personal: %+v", got.Observaciones.Jars)
	}
}

func TestRegistroFiltraHashDeFirmas(t *testing.T) {
	sha := strings.Repeat("d", 64)
	entrada := `{"version":"0.7.1","secciones":[{"nombre":"JARS","estado":"ok","datos":[{"sha256":"` + sha + `","clases":15}]},{"nombre":"JUEGO","estado":"ok","datos":[]}]}`
	f := &Firmas{Clientes: []Cliente{{Nombre: "firma-ficticia", SHA256: []string{sha}}}}
	registro, err := Registro([]byte(entrada), f)
	if err != nil {
		t.Fatal(err)
	}
	var got registroSalida
	if err := json.Unmarshal(registro, &got); err != nil {
		t.Fatal(err)
	}
	if c := got.Observaciones.JarsConocidos; len(got.Observaciones.Jars) != 0 || len(c) != 1 || c[0].SHA256 != sha || c[0].Nuevo {
		t.Fatalf("JAR reconocido por SHA-256: %s", registro)
	}
}

func TestRegistroValidaInformeYLegadoWindows(t *testing.T) {
	entrada := `{"version":"0.6.0","secciones":[{"nombre":"JARS","estado":"ok","datos":[]},{"nombre":"JUEGO","estado":"ok","datos":[]}]}`
	registro, err := Registro([]byte(entrada), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got registroSalida
	if err := json.Unmarshal(registro, &got); err != nil {
		t.Fatal(err)
	}
	r, err := Analizar([]byte(entrada), nil)
	if err != nil || !strings.Contains(resumenCobertura(r), "2/15 secciones completas") {
		t.Fatal("cobertura del informe", err)
	}
	if got.Plataforma != "windows" || len(got.Cobertura.FuentesParciales) != 13 {
		t.Fatalf("legacy o cobertura incorrectos: %+v", got)
	}

	for _, mal := range []string{
		"", "{", "{}", "[]", `{"version":"1","secciones":[]}`,
		`{"version":"1","plataforma":"macos","secciones":[{"nombre":"JARS","estado":"ok","datos":[]}]}`,
		`{"version":"1","secciones":[{"nombre":"PROCESOS","estado":"ok","datos":[]}]}`,
		`{"version":"1","secciones":[{"nombre":"JARS","estado":"ok","datos":{}}]}`,
		`{"version":"1","secciones":[{"nombre":"JARS","estado":"ok","datos":[{"nativos":"texto"}]}]}`,
	} {
		if _, err := Registro([]byte(mal), nil); err == nil {
			t.Errorf("se aceptó informe inválido: %q", mal)
		}
	}
}

func TestRegistroMarcaFuentesParciales(t *testing.T) {
	entrada := `{"version":"0.7.1","plataforma":"windows","secciones":[{"nombre":"JARS","estado":"parcial","datos":[]},{"nombre":"JUEGO","estado":"ok","datos":null}]}`
	registro, err := Registro([]byte(entrada), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got registroSalida
	if err := json.Unmarshal(registro, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Cobertura.FuentesParciales) != len(seccionesEsperadas) {
		t.Fatalf("fuentes parciales: %+v", got.Cobertura)
	}
}

func TestRegistroAcotaYDeclaraTruncados(t *testing.T) {
	jars := make([]any, maxRegistroJars+1)
	for i := range jars {
		mods := []any{
			map[string]any{"id": fmt.Sprintf("mod_%03d_a", i), "cargador": "fabric"},
			map[string]any{"id": fmt.Sprintf("mod_%03d_b", i), "cargador": "quilt"},
		}
		if i == 0 {
			for n := 0; n < 49; n++ {
				mods = append(mods, map[string]any{"id": fmt.Sprintf("extra_%03d", n), "cargador": "fabric"})
			}
		}
		jars[i] = map[string]any{
			"sha256": fmt.Sprintf("%064x", i+1), "clases": 5, "extension_enganosa": true,
			"mods": mods, "manifiesto": map[string]any{"Agent-Class": "org.demo.Agent"},
		}
	}
	modsLog := make([]any, 501)
	for i := range modsLog {
		modsLog[i] = map[string]any{"id": fmt.Sprintf("log_mod_%03d", i)}
	}
	entrada, err := json.Marshal(map[string]any{
		"version": "0.7.1", "secciones": []any{
			map[string]any{"nombre": "JARS", "estado": "ok", "datos": jars},
			map[string]any{"nombre": "JUEGO", "estado": "ok", "datos": []any{map[string]any{"logs": []any{map[string]any{"mods": modsLog}}}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	registro, err := Registro(entrada, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got registroSalida
	if err := json.Unmarshal(registro, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Cobertura.Truncado || got.Cobertura.Omitidos.Jars != 1 || got.Cobertura.Omitidos.ModsPorJar != 1 || got.Cobertura.Omitidos.ModsEnLog != 1 || got.Cobertura.Omitidos.Sospechas == 0 {
		t.Fatalf("límites sin declarar: %+v", got.Cobertura)
	}
	if len(got.Observaciones.Jars) != maxRegistroJars || len(got.Observaciones.ModsEnLogSinJar) != maxRegistroModsEnLog || len(got.Sospechas) != maxRegistroSospechas {
		t.Fatalf("límites rebasados: jars=%d mods_log=%d sospechas=%d", len(got.Observaciones.Jars), len(got.Observaciones.ModsEnLogSinJar), len(got.Sospechas))
	}
}

func TestRegistroPriorizaAgenteAlTruncarJars(t *testing.T) {
	jars := make([]any, maxRegistroJars+1)
	for i := range jars {
		jar := map[string]any{"sha256": fmt.Sprintf("%064x", i+1), "clases": 10}
		if i == maxRegistroJars {
			jar["manifiesto"] = map[string]any{"Premain-Class": "org.demo.Agent"}
		}
		jars[i] = jar
	}
	entrada, err := json.Marshal(map[string]any{
		"version": "0.7.1", "secciones": []any{
			map[string]any{"nombre": "JARS", "estado": "ok", "datos": jars},
			map[string]any{"nombre": "JUEGO", "estado": "ok", "datos": []any{}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	registro, err := Registro(entrada, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got registroSalida
	if err := json.Unmarshal(registro, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Observaciones.Jars) != maxRegistroJars || got.Observaciones.Jars[0].SHA256 != fmt.Sprintf("%064x", maxRegistroJars+1) || !got.Observaciones.Jars[0].Agente {
		t.Fatalf("JAR con agente no tuvo prioridad: %+v", got.Observaciones.Jars[:1])
	}
}

func verificaClavesRegistro(t *testing.T, datos []byte) {
	t.Helper()
	var raiz map[string]any
	if err := json.Unmarshal(datos, &raiz); err != nil {
		t.Fatal(err)
	}
	comprobarClaves := func(m map[string]any, permitidas ...string) {
		t.Helper()
		for k := range m {
			permitido := false
			for _, p := range permitidas {
				permitido = permitido || k == p
			}
			if !permitido {
				t.Errorf("clave fuera de lista permitida: %q", k)
			}
		}
	}
	comprobarClaves(raiz, "captura", "version_ss", "clientes", "senales", "esquema", "version", "plataforma", "observaciones", "sospechas", "cobertura")
	observaciones, _ := raiz["observaciones"].(map[string]any)
	comprobarClaves(observaciones, "jars_conocidos", "jars", "mods_en_log_sin_jar")
	if jars, ok := observaciones["jars"].([]any); ok {
		for _, valor := range jars {
			jar, _ := valor.(map[string]any)
			comprobarClaves(jar, "sha256", "clases", "nativos", "mods", "agente", "extension_enganosa", "contenedor")
			if mods, ok := jar["mods"].([]any); ok {
				for _, valorMod := range mods {
					mod, _ := valorMod.(map[string]any)
					comprobarClaves(mod, "id", "cargador")
				}
			}
		}
	}
	if mods, ok := observaciones["mods_en_log_sin_jar"].([]any); ok {
		for _, valor := range mods {
			mod, _ := valor.(map[string]any)
			comprobarClaves(mod, "id", "menciones")
		}
	}
	if sospechas, ok := raiz["sospechas"].([]any); ok {
		for _, valor := range sospechas {
			s, _ := valor.(map[string]any)
			comprobarClaves(s, "tipo", "sha256", "id", "cargadores")
		}
	}
	cobertura, _ := raiz["cobertura"].(map[string]any)
	comprobarClaves(cobertura, "fuentes_parciales", "jars_sin_sha256", "truncado", "omitidos")
	if omitidos, ok := cobertura["omitidos"].(map[string]any); ok {
		comprobarClaves(omitidos, "jars", "mods_por_jar", "mods_en_log", "sospechas")
	}
	if raiz["esquema"] != "minecraft-ss-registro" || raiz["version"] != float64(2) || (raiz["plataforma"] != "windows" && raiz["plataforma"] != "linux") {
		t.Errorf("valor fuera de lista en cabecera: %+v", raiz)
	}
	if fuentes, ok := cobertura["fuentes_parciales"].([]any); ok {
		for _, valor := range fuentes {
			if nombre, ok := valor.(string); !ok || nombre == "" || seccionConocida(nombre) != nombre {
				t.Errorf("fuente parcial fuera de lista: %v", valor)
			}
		}
	}
	if jars, ok := observaciones["jars"].([]any); ok {
		for _, valor := range jars {
			jar, _ := valor.(map[string]any)
			sha, _ := jar["sha256"].(string)
			if norm, valido := normalizarSHA256Registro(sha); !valido || norm != sha {
				t.Errorf("SHA-256 fuera de lista: %q", sha)
			}
			if mods, ok := jar["mods"].([]any); ok {
				for _, valorMod := range mods {
					mod, _ := valorMod.(map[string]any)
					id, _ := mod["id"].(string)
					if norm, valido := normalizarIDRegistro(id); !valido || norm != id {
						t.Errorf("ID fuera de lista: %q", id)
					}
					loader, _ := mod["cargador"].(string)
					if norm, valido := normalizarCargadorRegistro(loader); !valido || norm != loader {
						t.Errorf("cargador fuera de lista: %q", loader)
					}
				}
			}
		}
	}
	if sospechas, ok := raiz["sospechas"].([]any); ok {
		tipos := map[string]bool{"agente_java_declarado": true, "extension_enganosa_con_clases": true, "varios_cargadores_en_jar": true}
		for _, valor := range sospechas {
			s, _ := valor.(map[string]any)
			tipo, _ := s["tipo"].(string)
			if !tipos[tipo] {
				t.Errorf("sospecha fuera de lista: %q", tipo)
			}
			if sha, ok := s["sha256"].(string); ok {
				if norm, valido := normalizarSHA256Registro(sha); !valido || norm != sha {
					t.Errorf("SHA-256 de sospecha fuera de lista: %q", sha)
				}
			}
			if cargadores, ok := s["cargadores"].([]any); ok {
				for _, valorCargador := range cargadores {
					loader, _ := valorCargador.(string)
					if !cargadoresRegistro[loader] {
						t.Errorf("cargador de sospecha fuera de lista: %q", loader)
					}
				}
			}
		}
	}
}

func TestRegistroJarMixto(t *testing.T) {
	entrada := `{"version":"0.8.0","plataforma":"linux","secciones":[{"nombre":"JARS","estado":"ok","datos":[{"sha256":"` + strings.Repeat("a", 64) + `","mods":[{"id":"conocido","cargador":"fabric"},{"id":"nuevo","cargador":"quilt"}]}]},{"nombre":"JUEGO","estado":"ok","datos":[]}]}`
	r, err := Registro([]byte(entrada), &Firmas{Clientes: []Cliente{{Nombre: "Demo", Mods: []string{"conocido"}}}})
	if err != nil || strings.Contains(string(r), `"conocido"`) || !strings.Contains(string(r), `"nuevo"`) {
		t.Fatal("filtrado de IDs de un JAR mixto")
	}
}

func TestRegistroJarInterno(t *testing.T) {
	fuera, dentro, otro := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	entrada := `{"version":"0.9.0","plataforma":"linux","secciones":[{"nombre":"JARS","estado":"ok","datos":[{"sha256":"` + fuera +
		`","mods":[{"id":"paquete","cargador":"fabric"}],"internos":[{"ruta":"META-INF/jars/x.jar","sha256":"` + dentro + `","mods":[{"id":"conocido"},{"id":"mixto","cargador":"fabric"}]},{"ruta":"y.jar","sha256":"` + otro + `","clases":3,"mods":[{"id":"nuevo","cargador":"fabric"}]}]}]},` +
		`{"nombre":"JUEGO","estado":"ok","datos":[]},{"nombre":"HISTORIAL /home/demo","estado":"parcial","datos":[]},{"nombre":"INVENTADA","estado":"parcial","datos":[]}]}`
	b, err := Registro([]byte(entrada), &Firmas{Clientes: []Cliente{{Nombre: "Demo", Mods: []string{"conocido"}}}})
	var r registroSalida
	if err != nil || json.Unmarshal(b, &r) != nil {
		t.Fatal(err)
	}
	esperado := registroConocido{SHA256: dentro, Cliente: "Demo", Nuevo: true, Contenedor: fuera}
	if c := r.Observaciones.JarsConocidos; len(c) != 1 || c[0] != esperado {
		t.Errorf("atribución: %+v", c)
	}
	if j := r.Observaciones.Jars; len(j) != 3 || j[1].SHA256 != dentro || j[1].Mods[0].ID != "mixto" || j[2].SHA256 != otro || j[2].Contenedor != fuera || j[2].Mods[0].ID != "nuevo" {
		t.Errorf("interno desconocido: %+v", j)
	}
	if strings.Contains(string(b), "INVENTADA") || strings.Contains(string(b), "/home/demo") || !strings.Contains(string(b), `"HISTORIAL"`) {
		t.Errorf("secciones: %s", b)
	}
}

func TestRegistroConocidosTruncados(t *testing.T) {
	jars := make([]any, maxRegistroJars+2)
	for i := range jars {
		jars[i] = map[string]any{"sha256": fmt.Sprintf("%064x", i+1), "mods": []any{map[string]any{"id": "conocido", "cargador": "fabric"}}}
	}
	entrada, _ := json.Marshal(map[string]any{"version": "0.9.0", "secciones": []any{map[string]any{"nombre": "JARS", "estado": "ok", "datos": jars}}})
	b, err := Registro(entrada, &Firmas{Clientes: []Cliente{{Nombre: "Demo", Mods: []string{"conocido"}}}})
	var r registroSalida
	if err != nil || json.Unmarshal(b, &r) != nil || !r.Cobertura.Truncado || r.Cobertura.Omitidos.Conocidos != 2 {
		t.Fatalf("%v %+v", err, r.Cobertura)
	}
}
