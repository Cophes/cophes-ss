//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArgumentosProcLinux(t *testing.T) {
	want := []string{"/usr/lib/jvm/java-21/bin/java", "-cp", "/home/fake/Prism Instances/one/libraries/*", "net.minecraft.client.main.Main"}
	var raw []byte
	for _, arg := range want {
		raw = append(raw, arg...)
		raw = append(raw, 0)
	}
	got, err := argumentosProcLinux(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("argumentos = %#v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("argumento %d = %q, quiero %q", i, got[i], want[i])
		}
	}
	if _, err := argumentosProcLinux([]byte("java -cp broken")); err == nil {
		t.Fatal("aceptó argumentos sin terminador NUL")
	}
}

func TestBuscarProcesosJavaLinux(t *testing.T) {
	proc := t.TempDir()
	uid := uint32(os.Getuid())
	boot := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	observado := boot.Add(2 * time.Minute)

	gameDir := "/home/fake/Prism Instances/one/.minecraft"
	vanilla := []string{
		"/usr/lib/jvm/java-21/bin/java", "-javaagent:/tmp/fake-agent.jar=fake-options", "-cp", "/home/fake/Prism Instances/one/libraries/*",
		"net.minecraft.client.main.Main", "--version", "1.21", "--gameDir", gameDir,
		"--assetsDir", "/home/fake/.local/share/PrismLauncher/assets", "--assetIndex", "17",
		"--accessToken", "synthetic-token-value", "-javaagent:/tmp/second-agent.jar",
	}
	crearProcJavaLinux(t, proc, 42, "/usr/lib/jvm/java-21/bin/java", vanilla, 1250, true)

	prism := []string{"/opt/prism-runtime/bin/java", "org.prismlauncher.EntryPoint", "--gameDir", "/home/fake/Prism Instances/two"}
	crearProcJavaLinux(t, proc, 7, "/opt/prism-runtime/bin/java", prism, 600, true)

	ambiguo := []string{"/usr/lib/jvm/java-21/bin/java", "com.example.Tool", "--gameDir", "/home/fake/.minecraft"}
	crearProcJavaLinux(t, proc, 31, "/usr/lib/jvm/java-21/bin/java", ambiguo, 500, true)
	crearProcJavaLinux(t, proc, 33, "/usr/lib/jvm/java-21/bin/java", nil, 500, false)
	crearProcJavaLinux(t, proc, 34, "/usr/lib/jvm/java-21/bin/java", nil, 500, true)

	procesos, dirs, ambiguos, incompletos, err := buscarProcesosJavaLinux(proc, uid, boot, observado)
	if err != nil {
		t.Fatal(err)
	}
	if len(procesos) != 2 {
		t.Fatalf("confirmados = %#v", procesos)
	}
	if procesos[0].PID != 7 || procesos[1].PID != 42 {
		t.Fatalf("orden de PID = %d, %d", procesos[0].PID, procesos[1].PID)
	}
	if procesos[1].Inicio != boot.Add(1250*(time.Second/100)) {
		t.Fatalf("inicio = %s", procesos[1].Inicio)
	}
	if !procesos[1].Minecraft || procesos[1].Ruta != "/usr/lib/jvm/java-21/bin/java" || procesos[1].JavaAgents != 1 || procesos[1].Perfil != gameDir {
		t.Fatalf("metadatos inesperados: %#v", procesos[1])
	}
	if len(ambiguos) != 1 || ambiguos[0] != 31 {
		t.Fatalf("ambiguos = %#v", ambiguos)
	}
	if len(incompletos) != 1 || incompletos[0] != 34 {
		t.Fatalf("incompletos = %#v", incompletos)
	}
	if len(dirs) != 2 || dirs[0] != gameDir || dirs[1] != "/home/fake/Prism Instances/two" {
		t.Fatalf("directorios confirmados = %#v", dirs)
	}

	serializado, err := json.Marshal(procesos)
	if err != nil {
		t.Fatal(err)
	}
	for _, noDebeGuardar := range []string{"synthetic-token-value", "fake-agent.jar", "fake-options", "second-agent.jar", "net.minecraft.client.main.Main"} {
		if bytes.Contains(serializado, []byte(noDebeGuardar)) {
			t.Errorf("el JSON conservó argv crudo: %q", noDebeGuardar)
		}
	}
}

func TestBuscarProcesosJavaLinuxNoAbreUIDAjeno(t *testing.T) {
	proc := t.TempDir()
	crearProcJavaLinux(t, proc, 55, "/usr/lib/jvm/java-21/bin/java", nil, 100, false)
	uidAjeno := uint32(os.Getuid()) ^ 1

	procesos, dirs, ambiguos, incompletos, err := buscarProcesosJavaLinux(proc, uidAjeno, time.Now().Add(-time.Hour), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(procesos)+len(dirs)+len(ambiguos)+len(incompletos) != 0 {
		t.Fatalf("se inspeccionó o se informó un PID ajeno: %#v %#v %#v %#v", procesos, dirs, ambiguos, incompletos)
	}
}

func TestTiempoInicioLinux(t *testing.T) {
	boot := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	observado := boot.Add(time.Minute)
	if inicio, ok := tiempoInicioLinux(500, boot, observado); !ok || !inicio.Equal(boot.Add(5*time.Second)) {
		t.Fatalf("inicio = %s, válido = %v", inicio, ok)
	}
	if _, ok := tiempoInicioLinux(9000, boot, observado); ok {
		t.Fatal("aceptó un proceso iniciado en el futuro")
	}
	if _, ok := tiempoInicioLinux(1, time.Time{}, observado); ok {
		t.Fatal("aceptó un arranque desconocido")
	}
}

func TestTicksInicioLinux(t *testing.T) {
	stat := statProcLinux(123, 9876)
	if got, ok := ticksInicioLinux(stat, 123); !ok || got != 9876 {
		t.Fatalf("ticks = %d, válido = %v", got, ok)
	}
	if _, ok := ticksInicioLinux(stat, 124); ok {
		t.Fatal("aceptó PID distinto al stat")
	}
}

func crearProcJavaLinux(t *testing.T, root string, pid uint32, exe string, argv []string, ticks uint64, conCmdline bool) {
	t.Helper()
	dir := filepath.Join(root, fmt.Sprint(pid))
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(exe, filepath.Join(dir, "exe")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stat"), statProcLinux(pid, ticks), 0o600); err != nil {
		t.Fatal(err)
	}
	if conCmdline {
		var raw []byte
		for _, arg := range argv {
			raw = append(raw, arg...)
			raw = append(raw, 0)
		}
		if err := os.WriteFile(filepath.Join(dir, "cmdline"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func statProcLinux(pid uint32, ticks uint64) []byte {
	fields := []string{"R"}
	for len(fields) < 19 {
		fields = append(fields, "0")
	}
	fields = append(fields, fmt.Sprint(ticks))
	return []byte(fmt.Sprintf("%d (java worker ) %s", pid, strings.Join(fields, " ")))
}

func TestPrismSinDirectorioEnArgv(t *testing.T) {
	proc := t.TempDir()
	inicio := time.Now().Add(-time.Hour)
	juego := "/home/demo/.local/share/PrismLauncher/instances/Prueba uno/minecraft"
	for i, cwd := range []string{juego, "/home/demo/otra/minecraft"} {
		pid := uint32(50 + i)
		crearProcJavaLinux(t, proc, pid, "/usr/bin/java", []string{"java", "-cp", "/lib/launcher.jar", "org.prismlauncher.EntryPoint"}, 1800, true)
		if err := os.Symlink(cwd, filepath.Join(proc, fmt.Sprint(pid), "cwd")); err != nil {
			t.Fatal(err)
		}
	}
	ps, dirs, dudas, _, err := buscarProcesosJavaLinux(proc, uint32(os.Getuid()), inicio, time.Now())
	if err != nil || len(ps) != 1 || ps[0].PID != 50 || len(dirs) != 1 || dirs[0] != juego || len(dudas) != 1 || dudas[0] != 51 {
		t.Fatalf("prism %v %v %v %v", ps, dirs, dudas, err)
	}
}
