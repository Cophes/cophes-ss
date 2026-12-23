package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Opciones de Java que llevan su valor en el argumento siguiente.
var opcionConValor = map[string]bool{
	"-cp": true, "-classpath": true, "--class-path": true, "-p": true, "--module-path": true,
	"--upgrade-module-path": true, "--add-modules": true, "--limit-modules": true, "--add-reads": true,
	"--add-exports": true, "--add-opens": true, "--patch-module": true, "--enable-native-access": true,
}

type opcionesJava struct {
	agentes  []string // rutas de -javaagent
	nativos  []string // agentes nativos
	archivos []string // JAR que Java debe cargar
	carga    []string // nombres de otras opciones de carga
	externas bool     // opciones guardadas en un archivo @
}

// leerOpcionesJava interpreta los argumentos anteriores a la clase principal.
func leerOpcionesJava(args []string) (o opcionesJava) {
	lista := func(v string) {
		for _, r := range strings.Split(v, ":") {
			if strings.HasPrefix(r, "@") {
				o.externas = true
			} else if r != "" {
				o.archivos = append(o.archivos, r)
			}
		}
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		nombre, valor, _ := strings.Cut(a, "=")
		if opcionConValor[a] && i+1 < len(args) {
			i++
			valor = args[i]
		}
		switch {
		case strings.HasPrefix(a, "@"):
			o.externas = true
		case a == "-jar":
			if i+1 < len(args) {
				o.archivos = append(o.archivos, args[i+1])
			}
			return o
		case !strings.HasPrefix(a, "-") || nombre == "-m" || nombre == "--module":
			return o
		case strings.HasPrefix(a, "-javaagent:"):
			ruta := strings.TrimPrefix(nombre, "-javaagent:")
			o.agentes = append(o.agentes, ruta)
			o.archivos = append(o.archivos, ruta)
		case strings.HasPrefix(a, "-agentpath:"), strings.HasPrefix(a, "-agentlib:"):
			_, ruta, _ := strings.Cut(nombre, ":")
			o.nativos = append(o.nativos, ruta)
		case strings.HasPrefix(a, "-Xbootclasspath/a:"):
			o.carga = append(o.carga, "-Xbootclasspath/a")
			lista(strings.TrimPrefix(a, "-Xbootclasspath/a:"))
		case nombre == "-Dfabric.addMods", nombre == "-Dloader.addMods":
			o.carga = append(o.carga, nombre)
			lista(valor)
		case nombre == "--patch-module":
			o.carga = append(o.carga, nombre)
			_, rutas, _ := strings.Cut(valor, "=")
			lista(rutas)
		case nombre == "-cp", nombre == "-classpath", nombre == "--class-path", nombre == "-p", nombre == "--module-path":
			lista(valor)
		}
	}
	return o
}

var variablesJava = []string{"JAVA_TOOL_OPTIONS", "JDK_JAVA_OPTIONS", "_JAVA_OPTIONS"}

// entornoJava extrae opciones de Java y bibliotecas precargadas del entorno del proceso.
func entornoJava(entorno []byte) (o opcionesJava, precargas []string) {
	for _, v := range bytes.Split(entorno, []byte{0}) {
		nombre, valor, _ := strings.Cut(string(v), "=")
		switch {
		case slices.Contains(variablesJava, nombre):
			for _, orden := range ordenes(valor) {
				x := leerOpcionesJava(orden)
				o.agentes = append(o.agentes, x.agentes...)
				o.nativos = append(o.nativos, x.nativos...)
				o.archivos = append(o.archivos, x.archivos...)
				o.carga = append(o.carga, x.carga...)
				o.externas = o.externas || x.externas
			}
		case nombre == "LD_PRELOAD" || nombre == "LD_AUDIT":
			for _, r := range strings.FieldsFunc(valor, func(c rune) bool { return c == ':' || c == ' ' }) {
				precargas = append(precargas, nombre+" "+filepath.Base(r))
			}
		}
	}
	return o, precargas
}

// opciones reúne la línea de comandos y el entorno de un proceso del juego.
func (p procesoJavaLinux) opciones() (o opcionesJava, precargas []string, completo bool) {
	o = leerOpcionesJava(p.argv[1:])
	if !p.vigente() {
		return o, nil, false
	}
	raw, err := leerArgvLinux(filepath.Join(p.dir, "environ"))
	cwd, errCwd := os.Readlink(filepath.Join(p.dir, "cwd"))
	mismo := p.vigente()
	completo = mismo && err == nil && errCwd == nil
	if mismo && err == nil {
		e, pre := entornoJava(raw)
		o.agentes = append(o.agentes, e.agentes...)
		o.nativos = append(o.nativos, e.nativos...)
		o.archivos = append(o.archivos, e.archivos...)
		o.carga = append(o.carga, e.carga...)
		o.externas = o.externas || e.externas
		precargas = pre
	}
	for _, l := range [][]string{o.agentes, o.archivos} {
		for i, r := range l {
			if !filepath.IsAbs(r) && mismo && errCwd == nil {
				l[i] = filepath.Join(cwd, r)
			}
		}
	}
	return o, precargas, completo
}

func describirOpciones(s *Seccion, p procesoJavaLinux) {
	o, precargas, completo := p.opciones()
	if !completo {
		s.Estado = "parcial"
		s.add("NC", "Minecraft PID %d · no se pudo leer su entorno de arranque", p.PID)
	}
	if o.externas {
		s.Estado = "parcial"
		s.add("NC", "Minecraft PID %d · parte de las opciones de Java está en un archivo aparte", p.PID)
	}
	if n := len(o.agentes); n > 0 {
		s.alerta("MEDIA", p.Inicio, o.agentes, "Minecraft PID %d · opciones -javaagent al inicio: %d", p.PID, n)
	}
	if len(o.nativos) > 0 {
		s.alerta("MEDIA", p.Inicio, nil, "Minecraft PID %d · agente nativo al inicio: %s", p.PID, nombresDe(o.nativos))
	}
	if len(o.carga) > 0 {
		s.add("", "Minecraft PID %d · opciones de carga: %s", p.PID, strings.Join(o.carga, ", "))
	}
	if len(precargas) > 0 {
		s.add("", "Minecraft PID %d · bibliotecas precargadas: %s", p.PID, strings.Join(precargas, ", "))
	}
}

func nombresDe(rutas []string) string {
	var n []string
	for _, r := range rutas {
		n = append(n, filepath.Base(r))
	}
	return strings.Join(n, ", ")
}
