package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"mcss/recolector/informe"
)

func firmasMemoriaPrueba() *informe.Firmas {
	return &informe.Firmas{Clientes: []informe.Cliente{{Nombre: "ClienteDemo", Memoria: []string{"marca-demo-primera", "MARCA-DEMO-PRIMERA", "marca-demo-segunda"}}}}
}

func TestMapasJuego(t *testing.T) {
	base := `10000-20000 r-xp 0000 00:00 1 /demo/libjvm.so
20000-30000 rw-p 0000 00:00 0
30000-40000 rw-p 0000 00:00 0 [heap]
40000-50000 rw-p 0000 00:00 0 [stack]
50000-60000 rw-s 0000 00:00 0
60000-70000 rw-p 0000 00:00 3 /privado.txt
70000-80000 ---p 0000 00:00 0
80000-90000 r-xp 0000 00:00 4 /demo/lib prueba.so (deleted)
90000-a0000 rw-p 0000 00:00 0 [anon:java_heap]
a0000-b0000 r--p 0000 00:00 6 /juego/mod prueba.jar (deleted)
b0000-c0000 r--p 0100 00:00 6 /juego/mod prueba.jar (deleted)
c0000-d0000 r--p 0000 00:00 8 /juego/otro.jar
`
	var m memoriaJuego
	regiones, ok := mapasJuego(strings.NewReader(base), &m)
	if !ok || len(regiones) != 3 || m.Bibliotecas != 2 || m.Borradas != 1 || m.JarsBorrados != 1 || regiones[2].inicio != 0x90000 {
		t.Fatal(regiones, m)
	}
	for _, texto := range []string{base + "incompleto", strings.ReplaceAll(base, "libjvm.so", "demo.so"), base + "10000-20000 rw-p 0000 00:00 0"} {
		if _, ok := mapasJuego(strings.NewReader(texto), &memoriaJuego{}); ok {
			t.Fatal("mapa no válido aceptado")
		}
	}
}

func TestMemoriaResidente(t *testing.T) {
	pag := os.Getpagesize()
	datos := make([]byte, 2*bloqueMemoria)
	entradas := make([]byte, len(datos)/pag*8)
	for i := 0; i < len(entradas); i += 8 {
		binary.NativeEndian.PutUint64(entradas[i:], 1<<63)
	}
	copy(datos, "dato-privado-ficticio")
	copy(datos[bloqueMemoria-5:], "MARCA-demo-primera")
	copy(datos[bloqueMemoria+128:], "marca-demo-primera")
	for i, c := range []byte("MARCA-demo-segunda") {
		datos[bloqueMemoria+201+i*2] = c
	}
	leer := func(n int64) memoriaJuego {
		var m memoriaJuego
		leerResidentes(&m, []regionJuego{{0, int64(len(datos))}}, bytes.NewReader(entradas), bytes.NewReader(datos), firmasMemoriaPrueba().NuevoDetector(), &presupuestoMemoria{n, time.Now().Add(time.Second)})
		return m
	}
	m := leer(maxMemoriaSS)
	if m.Estado != "completa" || m.Leidos != int64(len(datos)) || len(m.Coincidencias) != 1 || m.Coincidencias[0].Cantidad != 2 || m.Coincidencias[0].Total != 2 {
		t.Fatal(m)
	}
	b, _ := json.Marshal(m)
	if bytes.Contains(b, []byte("privado")) || bytes.Contains(b, []byte("marca-demo")) {
		t.Fatal("se guardó contenido privado")
	}
	clear(datos[bloqueMemoria+100:])
	if x := leer(maxMemoriaSS); len(x.Coincidencias) != 1 || x.Coincidencias[0].Cantidad != 1 {
		t.Fatal("coincidencia entre bloques perdida", x)
	}
	if x := leer(int64(pag)); x.Estado != "parcial" || !x.Limite || x.Leidos != int64(pag) {
		t.Fatal(x)
	}
	if x := leer(0); x.Estado != "limite" || x.Leidos != 0 {
		t.Fatal(x)
	}
	copy(datos[bloqueMemoria+pag:], "demo-primera")
	binary.NativeEndian.PutUint64(entradas[bloqueMemoria/pag*8:], 1<<62)
	if x := leer(maxMemoriaSS); x.Estado != "parcial" || x.Intercambio != int64(pag) || len(x.Coincidencias) != 0 {
		t.Fatal("se cruzó una página ausente", x)
	}
	var fallo memoriaJuego
	leerResidentes(&fallo, []regionJuego{{0, int64(pag)}}, bytes.NewReader(nil), bytes.NewReader(datos), firmasMemoriaPrueba().NuevoDetector(), &presupuestoMemoria{maxMemoriaSS, time.Now().Add(time.Second)})
	if fallo.Estado != "error" || fallo.Leidos != 0 {
		t.Fatal(fallo)
	}
}

func TestMemoriaSinJuego(t *testing.T) {
	anteriores := procesosLinux
	t.Cleanup(func() { procesosLinux = anteriores })
	procesosLinux = nil
	s := &Seccion{}
	if err := memoriaLinux(s); err != nil || s.Estado != "no_existe" {
		t.Fatal(err, s)
	}
	p := procesoJavaLinux{PID: uint32(os.Getpid()), dir: "/proc/self", Minecraft: false}
	if mismoJuego(p) {
		t.Fatal("se aceptó un proceso ajeno al juego")
	}
	if (*informe.Firmas)(nil).NuevoDetector().Solape != 0 {
		t.Fatal("reglas sin cargar")
	}
}

func TestMemoriaJVM(t *testing.T) {
	jdk := os.Getenv("SS_JDK")
	if jdk == "" {
		t.Skip("falta SS_JDK")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir := t.TempDir()
	src := filepath.Join(dir, "Main.java")
	crearArchivo(t, src, []byte(`package net.minecraft.client.main;
public class Main {
    static volatile byte[] datos;
    public static void main(String[] args) throws Exception {
        datos=System.in.readNBytes(128);
        System.out.println("lista");
        System.in.read();
    }
}`))
	if b, err := exec.CommandContext(ctx, filepath.Join(jdk, "bin", "javac"), "-d", dir, src).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	cmd := exec.CommandContext(ctx, filepath.Join(jdk, "bin", "java"), "-Xms32m", "-Xmx64m", "-cp", dir, "net.minecraft.client.main.Main")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); cmd.Wait() }()
	marcas := make([]byte, 128)
	copy(marcas, "marca-demo-primera marca-demo-segunda\x00org/demo/Primera\x00org.demo.Segunda\x00Host: demo.example\x00")
	if _, err = in.Write(marcas); err != nil {
		t.Fatal(err)
	}
	if linea, err := bufio.NewReader(out).ReadString('\n'); err != nil || linea != "lista\n" {
		t.Fatal("JVM no lista", err)
	}
	pid := uint32(cmd.Process.Pid)
	proc := "/proc/" + strconv.Itoa(int(pid))
	stat, err := os.ReadFile(filepath.Join(proc, "stat"))
	if err != nil {
		t.Fatal(err)
	}
	ticks, ok := ticksInicioLinux(stat, pid)
	if !ok {
		t.Fatal("inicio")
	}
	ruta, err := os.Readlink(filepath.Join(proc, "exe"))
	if err != nil {
		t.Fatal(err)
	}
	p := procesoJavaLinux{PID: pid, dir: proc, ticks: ticks, Ruta: ruta, argv: cmd.Args, Minecraft: true}
	tope := presupuestoMemoria{maxMemoriaSS, time.Now().Add(10 * time.Second)}
	firmas := firmasMemoriaPrueba()
	firmas.Clientes = append(firmas.Clientes, informe.Cliente{Nombre: "Clases", Paquetes: []string{"org/demo"}}, informe.Cliente{Nombre: "Previo", MemoriaPrevia: "Host: demo.example"}, informe.Cliente{Nombre: "SoloDisco"})
	m := revisarMemoriaJuego(p, firmas, &tope)
	t.Logf("estado %s, %.1f MiB, %d regiones, %d bibliotecas, %d fallos, intercambio %d, límite %v", m.Estado, float64(m.Leidos)/(1<<20), m.Regiones, m.Bibliotecas, m.Fallos, m.Intercambio, m.Limite)
	if m.Leidos <= 0 || m.Comparados != 3 || m.Clientes != 4 || len(m.Coincidencias) != 3 || m.Coincidencias[0].Cantidad != 2 || m.Coincidencias[1].Clases != 2 || !m.Coincidencias[2].Previa {
		t.Fatal("indicadores de la JVM", m)
	}
	p.ticks++
	if x := revisarMemoriaJuego(p, firmasMemoriaPrueba(), &tope); x.Estado != "cambio" || x.Leidos != 0 || len(x.Coincidencias) > 0 {
		t.Fatal(x)
	}
	if _, err := fmt.Fprint(in, "x"); err != nil {
		t.Fatal("la JVM dejó de responder", err)
	}
}

func TestMemoriaOmitida(t *testing.T) {
	anterior, entrada := procesosLinux, entradaSS
	t.Cleanup(func() { procesosLinux, entradaSS = anterior, entrada })
	procesosLinux = []procesoJavaLinux{{PID: 123, Minecraft: true}, {PID: 456, Minecraft: true}}
	entradaSS = bufio.NewReader(strings.NewReader("\n"))
	var s Seccion
	if err := memoriaLinux(&s); err != nil || s.Estado != "parcial" {
		t.Fatal(err, s.Estado)
	}
	resultados := s.Datos.([]memoriaJuego)
	if len(resultados) != 2 {
		t.Fatal(resultados)
	}
	for i, m := range resultados {
		if m.PID != procesosLinux[i].PID || m.Estado != "omitida" || m.Leidos != 0 || m.Regiones != 0 || m.Bibliotecas != 0 {
			t.Fatal(m)
		}
	}
}

func TestMemoriaClasesYMarca(t *testing.T) {
	f := &informe.Firmas{Clientes: []informe.Cliente{{Nombre: "Demo", Paquetes: []string{"org/demo"}}, {Nombre: "Otro", MemoriaPrevia: "Host: demo.example"}, {Nombre: "Disco"}}}
	datos := make([]byte, bloqueMemoria*3)
	copy(datos[bloqueMemoria-5:], "org/demo/Una")
	copy(datos[200:], "org.demo.Una")
	copy(datos[400:], "org.demo.Dos")
	for i, c := range []byte("Host: demo.example") {
		datos[2*bloqueMemoria-8+2*i] = c
	}
	pag := os.Getpagesize()
	entradas := make([]byte, len(datos)/pag*8)
	for i := 0; i < len(entradas); i += 8 {
		binary.NativeEndian.PutUint64(entradas[i:], 1<<63)
	}
	var m memoriaJuego
	leerResidentes(&m, []regionJuego{{0, int64(len(datos))}}, bytes.NewReader(entradas), bytes.NewReader(datos), f.NuevoDetector(), &presupuestoMemoria{maxMemoriaSS, time.Now().Add(time.Second)})
	if m.Estado != "completa" || m.Comparados != 2 || len(m.Coincidencias) != 2 || m.Coincidencias[0].Clases != 2 || !m.Coincidencias[1].Previa {
		t.Fatal(m)
	}
}
