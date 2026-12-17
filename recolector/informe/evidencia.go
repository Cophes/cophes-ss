package informe

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

type mod struct {
	ID       string `json:"id"`
	Nombre   string `json:"nombre"`
	Version  string `json:"version"`
	Cargador string `json:"cargador"`
}

type jarDisco struct {
	Ruta       string            `json:"ruta"`
	SHA256     string            `json:"sha256"`
	Mods       []mod             `json:"mods"`
	Paquetes   []string          `json:"paquetes"`
	Clases     int               `json:"clases"`
	Nativos    []string          `json:"nativos"`
	Anidados   []string          `json:"anidados"`
	Manifiesto map[string]string `json:"manifiesto"`
}

func (a *analisis) aviso(s string) {
	if !slices.Contains(a.r.NoComprobado, s) {
		a.r.NoComprobado = append(a.r.NoComprobado, s)
	}
}

var seccionesEsperadas = []string{"PROCESOS", "CANALES", "JAVAW", "DNS", "VENTANAS", "SERVICIOS", "RASTROS BORRADOS", "PREFETCH", "BAM", "JARS", "UBICACIONES", "JUEGO", "EVENTOS", "OTROS RASTROS"}

func (a *analisis) cobertura(f *Firmas) {
	if a.c.Inicio.IsZero() {
		a.aviso("Falta la hora de inicio de la SS")
	}
	for _, nombre := range seccionesEsperadas {
		if !slices.ContainsFunc(a.c.Secciones, func(s seccionCruda) bool { return strings.HasPrefix(s.Nombre, nombre) }) {
			a.aviso(nombre + ": sección ausente")
		}
	}
	if f == nil || len(f.Clientes) == 0 {
		a.aviso("Sin lista de indicadores de clientes")
	} else if f.ejemplo {
		a.aviso("Solo se cargó la lista de ejemplo")
	}
}

// horaEjecucion devuelve la ejecución más reciente dentro del intervalo observado.
func (a *analisis) horaEjecucion(horas []time.Time) time.Time {
	var hora time.Time
	if a.juego.PID == 0 || a.juego.Inicio.IsZero() {
		return hora
	}
	for _, t := range horas {
		if t.After(a.juego.Inicio.Add(10*time.Second)) && t.Before(a.c.Inicio) && t.After(hora) {
			hora = t
		}
	}
	return hora
}

func (a *analisis) contexto(h *Hallazgo) {
	if h.Tipo == "" {
		switch h.Seccion {
		case "JAVAW":
			h.Tipo = "Proceso del juego"
			h.Limite = "Esta observación del proceso no identifica por sí sola un cliente."
			switch {
			case strings.Contains(h.Titulo, "archivo ausente"):
				h.Tipo = "Referencia a un JAR"
				h.Limite = "Una ruta puede quedar en memoria sin que se haya cargado el archivo."
			case strings.Contains(h.Titulo, "puede escribir"):
				h.Tipo = "Acceso al juego"
				h.Limite = "El proceso tenía permiso para escribir. No se observó si lo usó."
			case strings.Contains(h.Titulo, "redirigida"):
				h.Tipo = "Redirección de función"
				h.Limite = "Programas de grabación y superposiciones también pueden redirigir funciones."
			case strings.Contains(h.Titulo, "-javaagent"):
				h.Tipo = "Agente Java"
				h.Limite = "El argumento de inicio pide cargar un agente. No acredita qué hizo ni si la carga terminó."
			}
		case "JARS", "UBICACIONES":
			h.Tipo = "En disco"
			h.Limite = "La presencia del archivo o carpeta no demuestra que se haya usado."
		case "JUEGO":
			h.Tipo = "Registro del juego"
			h.Limite = "La fecha del registro es la de modificación. Puede corresponder a otra partida."
		case "PROCESOS":
			h.Tipo = "Proceso abierto"
			h.Limite = "El proceso estaba abierto. Tener acceso a Minecraft no demuestra que lo modificara."
		case "PREFETCH":
			h.Tipo = "Registro de Windows"
			h.Limite = "El estado de Prefetch no identifica qué programa lo causó."
			if len(h.Rutas) > 0 {
				h.Limite = "El archivo pudo cambiar de ubicación o haberse actualizado. La ruta no identifica el contenido."
			}
		case "CANALES":
			h.Tipo = "Canal abierto"
			h.Limite = "El nombre del canal no identifica al proceso que lo abrió."
		case "DNS":
			h.Tipo = "Caché DNS"
			h.Limite = "La caché no indica qué proceso hizo la consulta ni cuándo."
		case "VENTANAS":
			h.Tipo = "Captura de pantalla"
			h.Limite = "La configuración de captura no indica el contenido ni el uso de la ventana."
		case "BAM":
			h.Tipo = "Actividad registrada"
			h.Limite = "La última actividad registrada no demuestra interacción con el juego."
		default:
			if strings.HasPrefix(h.Seccion, "RASTROS BORRADOS") {
				h.Tipo = "Cambios en disco"
				h.Limite = "El registro describe un cambio de archivo. No indica la intención del usuario."
			} else {
				h.Tipo = "Sistema"
				h.Limite = "Este dato de Windows no demuestra el uso de un cliente."
			}
		}
	}
	if len(h.Rutas) == 0 {
		return
	}
	ruta := h.Rutas[0]
	k := strings.ToUpper(ruta)
	if j, ok := a.jars[k]; ok {
		for _, m := range j.Mods {
			h.Prueba = append(h.Prueba, strings.TrimSpace(fmt.Sprintf("Mod declarado (%s) %s %s · ID %s", m.Cargador, m.Nombre, m.Version, m.ID)))
		}
		if j.Clases > 0 {
			h.Prueba = append(h.Prueba, fmt.Sprintf("Contenido del JAR · %d clases, %d bibliotecas nativas, %d JAR internos", j.Clases, len(j.Nativos), len(j.Anidados)))
		}
		for _, campo := range []string{"Premain-Class", "Agent-Class", "Launcher-Agent-Class"} {
			if j.Manifiesto[campo] != "" {
				h.Prueba = append(h.Prueba, "El manifiesto declara un agente Java ("+campo+"). Esto no acredita su carga.")
				break
			}
		}
		if j.SHA256 != "" {
			h.Prueba = append(h.Prueba, "SHA-256 del JAR actual · "+j.SHA256)
		}
	}
	for _, p := range a.procs {
		if strings.EqualFold(p.Ruta, ruta) && p.Firmado != nil {
			firma := "Windows no pudo validar la firma"
			if *p.Firmado {
				firma = "Windows validó la firma sin comprobar revocación"
			}
			h.Prueba = append(h.Prueba, fmt.Sprintf("PID %d · %s", p.PID, firma))
			break
		}
	}
}

func motivo(h Hallazgo) string {
	switch {
	case h.Cliente != "":
		switch h.Seccion {
		case "JARS":
			return "El contenido del JAR coincide con indicadores de " + h.Cliente
		case "PREFETCH":
			return "Posible cargador de " + h.Cliente + " por su certificado o por las rutas de Prefetch"
		case "PROCESOS":
			return "El certificado del programa abierto coincide con un indicador de " + h.Cliente
		case "UBICACIONES", "JUEGO":
			return h.Titulo
		}
		return "Coincidencia con " + h.Cliente
	case h.Seccion == "PREFETCH + USN":
		return "DLL temporal en el registro de Java y borrado posterior en la misma ruta"
	case h.Seccion == "PREFETCH" && len(h.Rutas) > 0 && strings.HasSuffix(strings.ToLower(h.Rutas[0]), ".jar"):
		return "JAR fuera de las carpetas del juego en el registro de Java"
	case h.Seccion == "PREFETCH" && h.Tipo == "Ejecución":
		return "Programa ejecutado desde la raíz de una unidad con el juego abierto"
	}
	s := h.Titulo
	if len(h.Rutas) > 0 {
		s = strings.ReplaceAll(s, h.Rutas[0], base(h.Rutas[0]))
	}
	return s
}

// cambios cruza rutas completas del informe con el diario y el historial de ejecución.
func (a *analisis) cambios() {
	porRuta := map[string][]int{}
	for i, h := range a.r.Hallazgos {
		if len(h.Rutas) == 0 || h.Tipo == "Registro del juego" || h.Tipo == "Registro anterior al juego" {
			continue
		}
		if ruta := h.Rutas[0]; len(ruta) > 2 && ruta[1] == ':' {
			k := strings.ToUpper(ruta)
			porRuta[k] = append(porRuta[k], i)
		}
	}
	for _, b := range a.bam {
		if b.Ultima.IsZero() {
			continue
		}
		for _, i := range porRuta[strings.ToUpper(b.Ruta)] {
			h := &a.r.Hallazgos[i]
			if h.Seccion != "BAM" {
				h.Prueba = append(h.Prueba, "BAM · última actividad en esta ruta "+horaDia(b.Ultima, a.c.Inicio))
			}
		}
	}
	for _, p := range a.pf.Archivos {
		if len(p.Ultimas) == 0 {
			continue
		}
		for _, i := range porRuta[strings.ToUpper(a.rutaExe(p))] {
			h := &a.r.Hallazgos[i]
			if h.Seccion != "PREFETCH" {
				h.Prueba = append(h.Prueba, fmt.Sprintf("Prefetch · %s en esta ruta, último inicio %s", vecesN(p.Ejecuciones), horaDia(p.Ultimas[0], a.c.Inicio)))
			}
		}
	}
	for _, e := range a.usn {
		if e.Carpeta == "" || e.Nombre == "" || e.Hora.IsZero() {
			continue
		}
		ruta := strings.TrimRight(e.Carpeta, `\`) + `\` + e.Nombre
		indices := porRuta[strings.ToUpper(ruta)]
		if len(indices) == 0 {
			continue
		}
		var cambio string
		switch e.Tipo {
		case "eliminado", "borrado_directo":
			cambio = "Borrado registrado"
		case "renombrado":
			cambio = "Cambio de nombre a " + e.NombreNuevo
		case "movido":
			cambio = "Movimiento a " + e.CarpetaNueva
		case "a_papelera":
			cambio = "Traslado a la papelera"
		default:
			continue
		}
		mostrar := false
		for _, i := range indices {
			h := &a.r.Hallazgos[i]
			if h.Seccion == "PREFETCH + USN" && h.Hora.Equal(e.Hora) {
				continue
			}
			mostrar = true
			h.Prueba = append(h.Prueba, fmt.Sprintf("USN · %s en esta ruta · %s", cambio, horaDia(e.Hora, a.c.Inicio)))
		}
		if mostrar {
			a.extras = append(a.extras, Evento{Hora: e.Hora, Texto: cambio + " · " + ruta})
		}
	}
}

// inventario: mods identificados, con o sin firma.
func (a *analisis) inventario() {
	for i := range a.r.Datos {
		b := &a.r.Datos[i]
		if b.Seccion != "JARS" {
			continue
		}
		for _, j := range a.ordenJars {
			if len(j.Mods) == 0 {
				continue
			}
			b.Lineas = append(b.Lineas, "En disco · "+j.Ruta)
			for _, m := range j.Mods {
				b.Lineas = append(b.Lineas, fmt.Sprintf("  %s %s · ID %s · %s", m.Nombre, m.Version, m.ID, m.Cargador))
			}
			if j.SHA256 != "" {
				b.Lineas = append(b.Lineas, "  SHA-256 · "+j.SHA256)
			}
		}
	}
}
