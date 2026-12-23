package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"mcss/recolector/jarinfo"
)

func TestOpcionesJava(t *testing.T) {
	o := leerOpcionesJava([]string{"-Xmx2G", "-javaagent:/a/x.jar=clave", "-agentlib:nativo=1", "-Dfabric.addMods=/m/uno.jar:/m/dos.jar", "--add-opens", "java.base/a=ALL", "-cp", "/l/a.jar:/l/b.jar", "demo.Main", "-javaagent:/no.jar"})
	if !slices.Equal(o.agentes, []string{"/a/x.jar"}) || !slices.Equal(o.nativos, []string{"nativo"}) || len(o.archivos) != 5 || !slices.Equal(o.carga, []string{"-Dfabric.addMods"}) || o.externas {
		t.Fatalf("%+v", o)
	}
	if o := leerOpcionesJava([]string{"@/tmp/opciones", "demo.Main"}); !o.externas {
		t.Fatal("archivo de opciones ignorado")
	}
	e, pre := entornoJava([]byte("CLAVE=privado\x00JAVA_TOOL_OPTIONS=-javaagent:'/a b/y.jar'\x00LD_PRELOAD=/usr/lib/libuno.so:libdos.so\x00"))
	if !slices.Equal(e.agentes, []string{"/a b/y.jar"}) || !slices.Equal(pre, []string{"LD_PRELOAD libuno.so", "LD_PRELOAD libdos.so"}) {
		t.Fatalf("%+v %v", e, pre)
	}
}

func TestCategoriasOrden(t *testing.T) {
	for linea, quiero := range map[string]string{
		"rm ~/.minecraft/mods/demo.jar":                                 ordenJuego,
		"cd x && sudo -u demo rm -rf '/home/demo/A B/.minecraft/mods/'": ordenJuego,
		"rm build/libs/demo.jar":                                        ordenOtroJar,
		"echo rm mods/demo.jar":                                         "",
		"history -c":                                                    ordenHistorial,
		"cat /dev/null > ~/.zsh_history":                                ordenHistorial,
		"rm temporal >> ~/.bash_history":                                "",
		"rm temporal < ~/.bash_history":                                 "",
		"echo ls >> ~/.bash_history":                                    "",
		"ln -sf /dev/null ~/.bash_history":                              ordenHistorial,
		"sudo journalctl --vacuum-time=1s":                              ordenJournal,
		"journalctl -b":                                                 "",
		"sudo sysctl -w kernel.yama.ptrace_scope=0":                     ordenPtrace,
		"echo 0 | sudo tee /proc/sys/kernel/yama/ptrace_scope":          ordenPtrace,
		"cat /proc/sys/kernel/yama/ptrace_scope":                        "",
		"LD_PRELOAD=/tmp/x.so java -jar demo.jar":                       ordenPrecarga + "|" + ordenJava,
		"LD_PRELOAD= demo":                                              "",
		"set -gx LD_PRELOAD /tmp/x.so":                                  ordenPrecarga,
		"git commit -m 'rm mods/demo.jar'":                              "",
	} {
		if c := strings.Join(categoriasOrden(linea), "|"); c != quiero {
			t.Errorf("%s: %q, quiero %q", linea, c, quiero)
		}
	}
}

func TestHistorialPorShell(t *testing.T) {
	for shell, texto := range map[string]string{
		"bash": "#1766400000\nhistory -c\nls\n",
		"zsh":  ": 1766400000:0;history -c\n: 1766400001:0;ls\n",
		"fish": "- cmd: history clear\n  when: 1766400000\n  paths:\n    - rm\n- cmd: ls\n  when: 1766400001\n",
	} {
		l, err := leerHistorial(strings.NewReader(texto), shell)
		if err != nil || len(l) != 1 || l[0] != (RastroOrden{ordenHistorial, shell, time.Unix(1766400000, 0)}) {
			t.Errorf("%s: %+v %v", shell, l, err)
		}
	}
	l, err := leerSudo(strings.NewReader(`{"__REALTIME_TIMESTAMP":"1766400000000000","MESSAGE":" demo : TTY=pts/0 ; PWD=/privado ; USER=root ; COMMAND=/usr/bin/journalctl --vacuum-size=1K"}`))
	if err != nil || len(l) != 1 || l[0].Categoria != ordenJournal {
		t.Fatalf("sudo: %+v %v", l, err)
	}
	varias := strings.Repeat(`{"__REALTIME_TIMESTAMP":"1766400000000000","MESSAGE":" ; COMMAND=rm x.jar /var/log/journal/x"}`+"\n", maxRastros-1)
	if l, err := leerSudo(strings.NewReader(varias)); err == nil || len(l) != maxRastros {
		t.Errorf("sudo sin tope: %d %v", len(l), err)
	}
	anterior := inicioSS
	t.Cleanup(func() { inicioSS = anterior })
	inicioSS = time.Unix(1766400100, 0)
	for inicio, nivel := range map[time.Time]string{time.Unix(1766399000, 0): "MEDIA", time.Unix(1766400050, 0): "", {}: ""} {
		s := &Seccion{}
		describirHistorial(s, l, inicio)
		if len(s.Hallazgos) != 1 || s.Hallazgos[0].Nivel != nivel || strings.Contains(s.Hallazgos[0].Texto, "privado") {
			t.Errorf("%s: %+v", inicio, s.Hallazgos)
		}
	}
}

func TestHistorialDesmedido(t *testing.T) {
	for shell, texto := range map[string]string{
		"bash": "#1766400000\n" + strings.Repeat("echo demo\n", 1<<20),
		"zsh":  strings.Repeat("echo demo \\\n", 1<<20),
	} {
		if _, err := leerHistorial(strings.NewReader(texto), shell); err == nil {
			t.Errorf("%s: recorte sin declarar", shell)
		}
	}
	l, err := leerHistorial(strings.NewReader("- cmd: history clear\n  when: 99999999999999\n"), "fish")
	if err != nil || len(l) != 1 || !l[0].Hora.IsZero() {
		t.Errorf("fecha inválida: %+v %v", l, err)
	}
	l, err = leerHistorial(strings.NewReader(strings.Repeat("rm x.jar\n", 3*maxRastros)+"history -c\n"), "bash")
	if err == nil || len(l) != maxRastros || l[len(l)-1].Categoria != ordenHistorial {
		t.Errorf("%d rastros, %v", len(l), err)
	}
}

func TestJarBorradoAbierto(t *testing.T) {
	home := perfilPrueba(t)
	anteriores := procesosLinux
	t.Cleanup(func() { procesosLinux = anteriores })
	rutas := []string{filepath.Join(home, "fuera/demo.jar"), filepath.Join(home, ".minecraft/mods/viejo.jar"), filepath.Join(home, ".minecraft/mods/activo.jar"), filepath.Join(home, "notas.odm")}
	for _, r := range rutas {
		crearArchivo(t, r, contenidoJar(t, "demo", 64))
		f, err := os.Open(r)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
	}
	for _, r := range rutas[:2] {
		if err := os.Remove(r); err != nil {
			t.Fatal(err)
		}
	}
	dir := "/proc/self"
	stat, _ := os.ReadFile(filepath.Join(dir, "stat"))
	exe, _ := os.Readlink(filepath.Join(dir, "exe"))
	ticks, _ := ticksInicioLinux(stat, uint32(os.Getpid()))
	p := procesoJavaLinux{PID: uint32(os.Getpid()), Ruta: exe, dir: dir, ticks: ticks, argv: []string{"java"}}
	procesosLinux = []procesoJavaLinux{p}
	s := &Seccion{}
	if err := jarsLinux(s); err != nil || s.Estado != "" {
		t.Fatalf("%v %+v", err, s.Hallazgos)
	}
	medias, abiertos, borrados := 0, 0, 0
	for _, h := range s.Hallazgos {
		if h.Nivel == "MEDIA" {
			medias++
			if h.Rutas[0] != rutas[0] {
				t.Errorf("ruta señalada %v", h.Rutas)
			}
		}
	}
	for _, j := range s.Datos.([]JarEncontrado) {
		if len(j.Mods) != 1 {
			t.Errorf("contenido sin leer: %s", j.Ruta)
		}
		if j.Abierto {
			abiertos++
		}
		if j.Borrado {
			borrados++
		}
	}
	if medias != 1 || abiertos != 3 || borrados != 2 {
		t.Fatalf("medias %d, abiertos %d, borrados %d", medias, abiertos, borrados)
	}
	lleno := busquedaJar{abiertos: maxAbiertos}
	lleno.deProceso(&Seccion{}, p)
	if len(lleno.candidatos) != 0 || lleno.omitidos < 3 {
		t.Errorf("límite de abiertos: %d candidatos, %d omisiones", len(lleno.candidatos), lleno.omitidos)
	}
	p.argv = []string{"java", "-cp", filepath.Join(home, "notas.odm"), "Main"}
	doc, s := busquedaJar{abiertos: maxAbiertos}, &Seccion{}
	doc.deProceso(s, p)
	if len(doc.candidatos) != 0 || len(s.Hallazgos) != 1 || s.Hallazgos[0].Nivel != "MEDIA" {
		t.Errorf("documento en -cp: %d candidatos, %+v", len(doc.candidatos), s.Hallazgos)
	}
	p.ticks++
	if l, err := new(busquedaJar).descriptores(p); err == nil || len(l) != 0 {
		t.Fatal("se aceptó un PID reutilizado")
	}
	if _, precargas, completo := p.opciones(); completo || precargas != nil {
		t.Fatal("se leyó el entorno de un PID reutilizado")
	}
}

func TestVentanasHyprland(t *testing.T) {
	respuestas := map[string]string{"0xa": "true", "0xb": "false", "0xc": "prop not found"}
	s := &Seccion{}
	err := ventanasHyprland(s, func(orden string) ([]byte, error) {
		if orden == "j/clients" {
			return []byte(`[{"address":"0xa","mapped":true,"pid":1},{"address":"0xb","mapped":true,"pid":1},{"address":"0xc","mapped":true,"pid":1},{"address":"0xd","mapped":false,"pid":1}]`), nil
		}
		return []byte(respuestas[strings.Fields(strings.TrimPrefix(orden, "/getprop address:"))[0]]), nil
	})
	if err != nil || s.Estado != "parcial" || len(s.Hallazgos) != 2 || s.Hallazgos[0].Nivel != "MEDIA" || s.Hallazgos[1].Nivel != "NC" {
		t.Fatalf("%v %+v", err, s)
	}
	if ventanasHyprland(s, func(string) ([]byte, error) { return nil, errors.New("cerrado") }) == nil {
		t.Fatal("fallo del compositor ignorado")
	}
}

func TestAvisosDeJar(t *testing.T) {
	jar := func(ruta string, cargadores ...string) JarEncontrado {
		i := &jarinfo.Info{Ruta: ruta, Clases: 1}
		for _, c := range cargadores {
			i.Mods = append(i.Mods, jarinfo.Mod{Cargador: c, ID: "demo"})
		}
		return JarEncontrado{Info: i}
	}
	for _, c := range []struct {
		j JarEncontrado
		n int
	}{
		{jar("/a.jar", "fabric", "neoforge", "forge"), 0}, {jar("/b.jar", "forge", "forge-legacy"), 0}, {jar("/c.jar", "fabric", "forge", "forge-legacy"), 1},
	} {
		s := &Seccion{}
		describirJars(s, []JarEncontrado{c.j})
		if n := len(slices.DeleteFunc(s.Hallazgos, func(h Hallazgo) bool { return h.Nivel != "MEDIA" })); n != c.n {
			t.Errorf("%s: %+v", c.j.Ruta, s.Hallazgos)
		}
	}
}
