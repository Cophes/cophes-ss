//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/sys/windows"
)

func TestClasificar(t *testing.T) {
	regs := []registroUSN{
		{frn: 1, razon: razonRenViejo, nombre: "cliente.jar"},
		{frn: 1, razon: razonRenNuevo, nombre: "$RAB12CD.jar"},
		{frn: 1, razon: razonRenNuevo | razonCierre, nombre: "$RAB12CD.jar"}, // repetido de la misma operacion
		{frn: 2, razon: razonBorrado | razonCierre, nombre: "loader.exe"},
		{frn: 3, razon: razonBorrado | razonCierre, nombre: "$RXY99ZZ.dll"},
		{frn: 4, razon: razonBorrado | razonCierre, nombre: "notas.txt"},
		{frn: 5, razon: razonRenViejo, nombre: "a.jar"},
		{frn: 5, razon: razonRenNuevo, nombre: "b.jar"},
		// borrado estando abierto: pasa por $Extend\$Deleted (padre 99) y se borra alli
		{frn: 6, padre: 10, razon: razonRenViejo, nombre: "cliente.exe"},
		{frn: 6, padre: 99, razon: razonRenNuevo, nombre: "cliente.exe"},
		{frn: 6, padre: 99, razon: razonBorrado | razonCierre, nombre: "cliente.exe"},
	}
	got := clasificar(regs)
	want := []string{"renombrado", "eliminado", "eliminado", "renombrado", "movido", "eliminado"}
	if len(got) != len(want) {
		t.Fatalf("eventos = %+v", got)
	}
	for i, e := range got {
		if e.Tipo != want[i] {
			t.Errorf("evento %d (%s) = %s, quiero %s", i, e.Nombre, e.Tipo, want[i])
		}
	}
	if last := got[len(got)-1]; last.padrePrevio != 10 {
		t.Errorf("carpeta de origen = %d, quiero 10", last.padrePrevio)
	}
}

func TestMarcarTrasladoPapelera(t *testing.T) {
	e := EventoUSN{Tipo: "renombrado", CarpetaNueva: `C:\$Recycle.Bin\sample`}
	marcarTrasladoPapelera(&e)
	if e.Tipo != "a_papelera" {
		t.Errorf("tipo = %q, quiero a_papelera", e.Tipo)
	}

	e = EventoUSN{Tipo: "renombrado", CarpetaNueva: `C:\Users\sample\.Recycle.Bin`}
	marcarTrasladoPapelera(&e)
	if e.Tipo != "renombrado" {
		t.Errorf("ruta fuera de la Papelera cambio el tipo a %q", e.Tipo)
	}
}

func TestParsearRegistroUSNCorto(t *testing.T) {
	for _, r := range [][]byte{nil, make([]byte, 7), make([]byte, 60)} {
		if _, ok := parsearRegistro(r); ok {
			t.Errorf("registro incompleto aceptado: %d bytes", len(r))
		}
	}
	r := make([]byte, 60)
	r[4] = 3
	if _, ok := parsearRegistro(r); ok {
		t.Error("registro USN v3 incompleto aceptado")
	}
}

func TestZona(t *testing.T) {
	for c, want := range map[string]string{
		`C:\Users\sample\Downloads`: "usuario", `C:\Users\sample\AppData\Local\Temp\go-build1`: "temp",
		`C:\Program Files (x86)\Microsoft\EdgeUpdate`: "sistema", ``: "desconocida", `C:\cheats`: "desconocida",
	} {
		if got := zona(c); got != want {
			t.Errorf("zona(%q) = %s, quiero %s", c, got, want)
		}
	}
}

func TestOcultarSecretos(t *testing.T) {
	cl, sec := ocultarSecretos(`javaw.exe -Xmx3072m --accessToken eyJhbGciOiJIUzI1NiJ9.abc.def --username Steve`)
	if cl != `javaw.exe -Xmx3072m --accessToken <oculto> --username Steve` {
		t.Errorf("linea = %q", cl)
	}
	if len(sec) != 1 || guardable("x eyJhbGciOiJIUzI1NiJ9.abc.def", sec) || guardable("eyJhbGciOiJIUzI1NiJ9abcdef", nil) {
		t.Errorf("el token debe descartarse de los textos: %v", sec)
	}
	if !guardable("com.example.keyJoystickController", nil) {
		t.Error("texto normal descartado")
	}
}

func TestExtraerTextos(t *testing.T) {
	b := []byte("xx\x00clientedeprueba\x01ab\x00\x01\x01")
	b = append(b, 'C', 0, 'l', 0, 'i', 0, 'e', 0, 'n', 0, 't', 0, 'e', 0, 'L', 0, 'i', 0, 't', 0, 'e', 0, 0, 0)
	u := map[string]struct{}{}
	extraerTextos(b, u)
	for _, w := range []string{"clientedeprueba", "ClienteLite"} {
		if _, ok := u[w]; !ok {
			t.Errorf("falta %q en %v", w, u)
		}
	}
	if _, ok := u["ab"]; ok {
		t.Error("textos cortos no deben guardarse")
	}
}

func TestEsPE(t *testing.T) {
	b := make([]byte, 0x100)
	copy(b, "MZ")
	b[0x3C] = 0x80
	copy(b[0x80:], "PE\x00\x00")
	if !esPE(b) {
		t.Error("cabecera valida no reconocida")
	}
	b[0x3C] = 0xFE // firma fuera del bloque
	if esPE(b) || esPE([]byte("MZ")) {
		t.Error("cabecera invalida aceptada")
	}
}

func TestDestinoSalto(t *testing.T) {
	jmp := []byte{0xE9, 0x10, 0x00, 0x00, 0x00, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	if d, ok := destinoSalto(0, 0x1000, jmp); !ok || d != 0x1015 {
		t.Errorf("jmp rel32 = 0x%X %v", d, ok)
	}
	movjmp := []byte{0x48, 0xB8, 0x88, 0x77, 0x66, 0x55, 0x44, 0x33, 0x22, 0x11, 0xFF, 0xE0, 0, 0, 0, 0}
	if d, ok := destinoSalto(0, 0x1000, movjmp); !ok || d != 0x1122334455667788 {
		t.Errorf("mov rax; jmp rax = 0x%X %v", d, ok)
	}
	if _, ok := destinoSalto(0, 0x1000, make([]byte, 16)); ok {
		t.Error("bytes sin salto interpretados como salto")
	}
}

func TestFiltrarPorForma(t *testing.T) {
	entra := []string{"net/minecraft/client/Main", "com.example.mod.Clase", `C:\Users\x\a.txt`, "https://x", "panel.example.gg",
		"loader.dll", "KillAuraModule", "autoClicker"}
	sale := []string{"aaaaaaa", "1234567890", "hello world", "ABCDEFG", "aB"}
	got := filtrarPorForma(append(entra, sale...))
	if len(got) != len(entra) {
		t.Errorf("filtrado = %q", got)
	}
}

func TestLineaDeLimpieza(t *testing.T) {
	for _, l := range []string{"fsutil usn deletejournal /d C:", "wevtutil cl System", "Remove-Item .\\cliente.jar", "sc stop PcaSvc",
		"del C:\\Windows\\Prefetch\\*.pf", "Clear-RecycleBin -Force"} {
		if !lineaDeLimpieza(l) {
			t.Errorf("no detectada: %q", l)
		}
	}
	for _, l := range []string{"cd Documents", "git status", "notepad notas.txt", "Get-Service"} {
		if lineaDeLimpieza(l) {
			t.Errorf("falso positivo: %q", l)
		}
	}
}

func TestCategoriasHistorialNoGuardanLineas(t *testing.T) {
	linea := `Remove-Item C:\Users\sample\Downloads\client.jar`
	categorias := categoriasHistorial(linea)
	if len(categorias) != 1 || categorias[0] != "archivos vigilados" {
		t.Fatalf("categorias = %q", categorias)
	}
	if strings.Contains(strings.Join(categorias, " "), "client.jar") || strings.Contains(strings.Join(categorias, " "), "sample") {
		t.Fatalf("la ruta original se guardo en las categorias: %q", categorias)
	}
}

func TestLeerLimpiezaGuardaCategorias(t *testing.T) {
	ruta := t.TempDir() + `\history.txt`
	contenido := "Remove-Item C:\\Users\\sample\\Downloads\\client.jar\n"
	if err := os.WriteFile(ruta, []byte(contenido), 0o600); err != nil {
		t.Fatal(err)
	}
	h := HistorialPS{}
	if err := leerLimpieza(ruta, &h); err != nil {
		t.Fatal(err)
	}
	if strings.Join(h.Lineas, ",") != "archivos vigilados" {
		t.Fatalf("lineas guardadas = %q", h.Lineas)
	}
}

func TestPrefetcherDesactivadoSoloSiSeConsulto(t *testing.T) {
	if prefetcherDesactivado(0, false) {
		t.Error("un error de consulta no debe tratarse como valor cero")
	}
	if !prefetcherDesactivado(0, true) || !prefetcherDesactivado(2, true) {
		t.Error("valores 0 y 2 deben identificarse cuando se consultaron")
	}
	if prefetcherDesactivado(3, true) {
		t.Error("valor 3 no debe marcarse como desactivado")
	}
}

func TestEstadoDeError(t *testing.T) {
	casos := map[error]string{windows.ERROR_ACCESS_DENIED: "sin_permiso", windows.ERROR_FILE_NOT_FOUND: "no_existe",
		windows.ERROR_NOT_SUPPORTED: "no_compatible", errors.New("otro"): "error", fmt.Errorf("x: %w", windows.ERROR_PATH_NOT_FOUND): "no_existe"}
	for e, want := range casos {
		if got := estadoDeError(e); got != want {
			t.Errorf("%v = %s, quiero %s", e, got, want)
		}
	}
}

func TestTraducirVolumen(t *testing.T) {
	vol := map[string]string{"6E4F5C3A": "C:"}
	if got := traducirVolumen(`\VOLUME{01dc634c2e2bf5a0-6e4f5c3a}\USERS\LAB\X.JAR`, vol); got != `C:\USERS\LAB\X.JAR` {
		t.Errorf("traducida = %q", got)
	}
	if got := traducirVolumen(`\VOLUME{01dc634c2e2bf5a0-deadbeef}\X.JAR`, vol); got != `\VOLUME{01dc634c2e2bf5a0-deadbeef}\X.JAR` {
		t.Errorf("volumen desconocido cambiado: %q", got)
	}
}

func TestJarsComando(t *testing.T) {
	l := `"C:\jdk\bin\javaw.exe" -Xmx2G "-javaagent:C:\a b\x.jar" -javaagent:D:\y.jar=opt -jar rel.jar -jar "E:\z.jar" -cp C:\no.jar Main`
	got := strings.Join(jarsComando(l), "|")
	if want := `C:\a b\x.jar|D:\y.jar|E:\z.jar`; got != want {
		t.Fatalf("jarsComando = %q, quiero %q", got, want)
	}
}

func TestJarMemoria(t *testing.T) {
	casos := map[string]string{
		`C:\Users\a\.minecraft\mods\m.jar`: `C:\Users\a\.minecraft\mods\m.jar`,
		`file:/C:/Users/a/mods/m.jar!/`:    `C:/Users/a/mods/m.jar`,
		`/C:/Users/a/mods/m.jar`:           `C:/Users/a/mods/m.jar`,
		`file:///C:/x/m.jar`:               `C:/x/m.jar`,
		`;aft\mods\m.jar`:                  ``,
		`C:\a\m.jar;C:\b\n.jar`:            ``,
		`VMK14R~1.JAR`:                     ``,
	}
	for in, want := range casos {
		got := ""
		if m := reJarMemoria.FindStringSubmatch(in); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%q -> %q, quiero %q", in, got, want)
		}
	}
}

func TestModsDeLog(t *testing.T) {
	f := t.TempDir() + `\latest.log`
	txt := "[02:14:16] [main/INFO]: Loading Minecraft 1.21.5 with Fabric Loader 0.20.1\n" +
		"[02:14:16] [main/INFO]: Loading 4 mods:\n\t- fabricloader 0.20.1\n\t   \\-- mixinextras 0.5.5\n" +
		"\t- java 21\n\t- clientec 7.47.2-MC1.21.5\n\t   |-- fabric-api-base 0.4\n" +
		"[02:14:17] [main/INFO]: <Tester> hola\n\t- falso 1.0\n"
	if err := os.WriteFile(f, []byte(txt), 0o600); err != nil {
		t.Fatal(err)
	}
	mods, horaLista, err := modsDeLog(f)
	var leidos []string
	for _, m := range mods {
		leidos = append(leidos, "{"+m.ID+" "+m.Version+"}")
	}
	got := fmt.Sprint(leidos)
	if err != nil || horaLista != "02:14:16" || got != "[{fabricloader 0.20.1} {java 21} {clientec 7.47.2-MC1.21.5}]" {
		t.Fatalf("modsDeLog = %s, %v", got, err)
	}
}

func TestCuadrosIntro(t *testing.T) {
	ancho, alto, cuadros, err := cuadrosIntro()
	if err != nil || len(cuadros) < 2 {
		t.Fatalf("intro: %v, %d cuadros", err, len(cuadros))
	}
	sinColor := regexp.MustCompile("\x1b\\[[0-9;]*m")
	for i, c := range cuadros {
		lineas := strings.Split(c, "\n")
		if len(lineas) > alto {
			t.Fatalf("cuadro %d: %d líneas, máximo %d", i, len(lineas), alto)
		}
		for _, l := range lineas {
			if n := utf8.RuneCountInString(sinColor.ReplaceAllString(l, "")); n > ancho {
				t.Fatalf("cuadro %d: línea de %d columnas, máximo %d", i, n, ancho)
			}
		}
	}
}
