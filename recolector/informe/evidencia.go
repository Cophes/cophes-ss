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

	Clases []string `json:"clases_entrada"`
	Mixins []string `json:"mixins"`
}

// jarInterno: contenido de un JAR guardado dentro de otro.
type jarInterno struct {
	Ruta     string   `json:"ruta"`
	SHA256   string   `json:"sha256"`
	Mods     []mod    `json:"mods"`
	Paquetes []string `json:"paquetes"`
	Clases   int      `json:"clases"`
	Agente   bool     `json:"agente"`
}

type jarDisco struct {
	Ruta       string            `json:"ruta"`
	Origen     string            `json:"origen"`
	SHA256     string            `json:"sha256"`
	Mods       []mod             `json:"mods"`
	Paquetes   []string          `json:"paquetes"`
	Clases     int               `json:"clases"`
	Nativos    []string          `json:"nativos"`
	Anidados   []string          `json:"anidados"`
	Manifiesto map[string]string `json:"manifiesto"`
	Internos   []jarInterno      `json:"internos"`
	Abierto    bool              `json:"abierto"`
	Borrado    bool              `json:"borrado"`
}

// uso: tipo y límite de un JAR según Minecraft lo tuviera abierto o no.
func (j jarDisco) uso() (string, string) {
	switch {
	case j.Borrado:
		return "JAR borrado y abierto", "Minecraft conserva abierto un archivo que ya no está en su carpeta. Una actualización también puede dejarlo así."
	case j.Abierto:
		return "Abierto por Minecraft", "Minecraft tenía el archivo abierto. No indica qué funciones se usaron."
	}
	return "En disco", "La presencia del archivo o carpeta no demuestra que se haya usado."
}

func (j jarDisco) deshabilitadoSoloEnDisco() bool {
	return !j.Abierto && !j.Borrado && strings.HasSuffix(strings.ToLower(j.Ruta), ".jar.disabled")
}

// coincidencias indica si el archivo principal también coincide.
func (cl Cliente) coincidencias(j jarDisco) ([]string, bool) {
	prueba := cl.contenido(jarInterno{SHA256: j.SHA256, Mods: j.Mods, Paquetes: j.Paquetes})
	principal := len(prueba) > 0
	for _, i := range j.Internos {
		for _, p := range cl.contenido(i) {
			prueba = append(prueba, "JAR interno "+base(i.Ruta)+" · "+p)
		}
	}
	return prueba, principal
}

func (cl Cliente) contenido(j jarInterno) []string {
	var prueba []string
	if cl.coincideSHA256(j.SHA256) {
		prueba = append(prueba, "SHA-256 idéntico al del JAR de referencia")
	}
	enPaquete := func(p string) bool {
		return slices.ContainsFunc(cl.Paquetes, func(x string) bool { return x != "" && (p == x || strings.HasPrefix(p, x+"/")) })
	}
	for _, m := range j.Mods {
		if m.ID != "" && slices.ContainsFunc(cl.Mods, func(id string) bool { return strings.EqualFold(id, m.ID) }) {
			prueba = append(prueba, "ID de mod coincidente · "+m.ID)
		}
		if i := slices.IndexFunc(m.Mixins, func(x string) bool {
			return slices.ContainsFunc(cl.Mods, func(id string) bool {
				return id != "" && strings.HasPrefix(strings.ToLower(base(x)), strings.ToLower(id)+".")
			})
		}); i >= 0 {
			prueba = append(prueba, "Configuración de mixins coincidente · "+base(m.Mixins[i]))
		}
		if i := slices.IndexFunc(m.Clases, func(c string) bool { return enPaquete(strings.ReplaceAll(c, ".", "/")) }); i >= 0 {
			prueba = append(prueba, "Clase de entrada coincidente · "+m.Clases[i])
		}
	}
	if i := slices.IndexFunc(j.Paquetes, enPaquete); i >= 0 {
		prueba = append(prueba, "Paquete de clases coincidente · "+j.Paquetes[i])
	}
	return prueba
}

func (a *analisis) aviso(s string) {
	if !slices.Contains(a.r.NoComprobado, s) {
		a.r.NoComprobado = append(a.r.NoComprobado, s)
	}
}

var seccionesEsperadas = []string{"PROCESOS", "CANALES", "JAVAW", "DNS", "VENTANAS", "SERVICIOS", "RASTROS BORRADOS", "PREFETCH", "BAM", "JARS", "UBICACIONES", "JUEGO", "EVENTOS", "OTROS RASTROS", "ENTORNO"}

func (a *analisis) cobertura(f *Firmas) {
	if a.c.Inicio.IsZero() {
		a.aviso("Falta la hora de inicio de la SS")
	}
	esperadas := seccionesEsperadas
	if a.c.Plataforma == "linux" {
		esperadas = []string{"JAVAW", "JARS", "JUEGO", "HISTORIAL", "ENTORNO"}
		if versionConMemoriaLinux(a.c.Version) {
			esperadas = append(esperadas, "MEMORIA")
		}
	}
	for _, nombre := range esperadas {
		if !slices.ContainsFunc(a.c.Secciones, func(s seccionCruda) bool {
			return s.Nombre == nombre || nombre == "RASTROS BORRADOS" && s.Nombre == "RASTROS BORRADOS (USN)"
		}) {
			a.aviso(nombre + ": sección ausente")
			a.r.Datos = append(a.r.Datos, Bloque{Seccion: nombre, Estado: "ausente"})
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

// jarDe: JAR al que se refiere un hallazgo.
func (a *analisis) jarDe(h Hallazgo) (jarDisco, bool) {
	if h.jar != nil {
		return *h.jar, true
	}
	if len(h.Rutas) == 0 {
		return jarDisco{}, false
	}
	k := a.clave(h.Rutas[0])
	for _, j := range a.ordenJars {
		if a.clave(j.Ruta) == k && (h.sha != "" && j.SHA256 == h.sha || h.Seccion == "JAVAW" && j.Abierto) {
			return j, true
		}
	}
	j, ok := a.jars[k]
	return j, ok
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
			case strings.Contains(h.Titulo, "puede escribir"), strings.Contains(h.Titulo, "puede crear hilos"):
				h.Tipo = "Acceso al juego"
				h.Limite = "Se observó el permiso de acceso. No se comprobó si el proceso lo usó."
			case strings.Contains(h.Titulo, "redirigida"):
				h.Tipo = "Redirección de función"
				h.Limite = "Programas de grabación y superposiciones también pueden redirigir funciones."
			case strings.Contains(h.Titulo, "-javaagent"), strings.Contains(h.Titulo, "agente nativo"):
				h.Tipo = "Agente Java"
				h.Limite = "El argumento de inicio pide cargar un agente. No acredita qué hizo ni si la carga terminó."
			}
		case "MEMORIA":
			h.Tipo = "JAR mapeado con marca de borrado"
			h.Limite = "Una actualización puede dejar este rastro."
		case "JARS", "UBICACIONES":
			h.Tipo, h.Limite = jarDisco{}.uso()
			if len(h.Rutas) > 0 && h.Seccion == "JARS" {
				j, _ := a.jarDe(*h)
				h.Tipo, h.Limite = j.uso()
			}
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
		case "HISTORIAL":
			h.Tipo = "Comando del historial"
			h.Limite = "El historial indica que se escribió la orden. No confirma su resultado."
		case "ENTORNO":
			h.Tipo = "Entorno de la SS"
			h.Limite = "La revisión no alcanza al equipo anfitrión."
			if strings.HasPrefix(h.Titulo, "Ventana") {
				h.Tipo = "Captura de pantalla"
				h.Limite = "La configuración de captura no indica el contenido ni el uso de la ventana."
			}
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
	if j, ok := a.jarDe(*h); ok {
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
		if len(h.Rutas) == 0 || h.esRegistroJuego() {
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

// prefijoSHA: líneas de datos que sólo salen en el informe de texto.
const prefijoSHA = "    SHA-256 · "

// inventario: mods identificados, con o sin firma, agrupados por carpeta.
func (a *analisis) inventario() {
	for i := range a.r.Datos {
		b := &a.r.Datos[i]
		if b.Seccion != "JARS" {
			continue
		}
		var orden []string
		grupos := map[string][]string{}
		for _, j := range a.ordenJars {
			if len(j.Mods) == 0 {
				continue
			}
			tipo, _ := j.uso()
			g := tipo + " · " + dir(j.Ruta)
			if grupos[g] == nil {
				orden = append(orden, g)
			}
			for _, m := range j.Mods {
				grupos[g] = append(grupos[g], "  "+pad(m.Nombre+" "+m.Version, 42)+"  "+pad("ID "+m.ID+" · "+m.Cargador, 34)+"  "+base(j.Ruta))
			}
			if j.SHA256 != "" {
				grupos[g] = append(grupos[g], prefijoSHA+j.SHA256)
			}
		}
		for _, g := range orden {
			b.Lineas = append(append(b.Lineas, "", g), grupos[g]...)
		}
	}
}

const (
	registroReciente = iota
	registroAnterior
	registroComprimido
	registroSinSesion
)

type grupoRegistros struct {
	rutas, pruebas []string
	ultimo         time.Time
}

func (h Hallazgo) esRegistroJuego() bool {
	return h.Seccion == "JUEGO" && h.Tipo != "Carpeta en disco"
}

// sesionDe localiza una sola instancia confirmada para la ruta del registro.
func (a *analisis) sesionDe(ruta string) procesoJava {
	var sesion procesoJava
	normalizar := func(r string) string {
		if a.c.Plataforma != "linux" {
			r = strings.ReplaceAll(r, "/", `\`)
		}
		return a.clave(r)
	}
	for _, p := range a.sesiones {
		if p.Perfil == nil || *p.Perfil == "" || p.Minecraft == nil || !*p.Minecraft {
			continue
		}
		if normalizar(a.unir(*p.Perfil, "logs", "latest.log")) != normalizar(ruta) {
			continue
		}
		if sesion.PID != 0 {
			return procesoJava{}
		}
		sesion = p
	}
	return sesion
}

// horaLista sitúa la hora sin fecha de la lista en el arranque de Java.
func horaLista(valor string, inicio, fin time.Time) (time.Time, bool) {
	reloj, err := time.Parse("15:04:05", valor)
	if err != nil || len(valor) != 8 || inicio.IsZero() || fin.Before(inicio) {
		return time.Time{}, false
	}
	inicio = inicio.Truncate(time.Second)
	t := time.Date(inicio.Year(), inicio.Month(), inicio.Day(), reloj.Hour(), reloj.Minute(), reloj.Second(), 0, inicio.Location())
	if t.Before(inicio) {
		t = t.AddDate(0, 0, 1)
	}
	return t, !t.After(fin) && t.AddDate(0, 0, 1).After(fin) && t.Sub(inicio) <= 5*time.Minute
}

func (a *analisis) claseRegistro(ruta string, modificado time.Time, hora string, parcial bool) (int, time.Time, uint32) {
	if strings.HasSuffix(strings.ToLower(ruta), ".log.gz") {
		return registroComprimido, modificado, 0
	}
	p := a.sesionDe(ruta)
	if !modificado.IsZero() && (modificado.Before(p.Inicio) || p.PID == 0 && modificado.Before(a.juego.Inicio)) {
		return registroAnterior, modificado, 0
	}
	if !parcial && p.PID != 0 && !p.Inicio.After(a.c.Inicio) && !modificado.After(a.lectura) {
		inicio := p.Inicio.In(a.c.Inicio.Location())
		if t, ok := horaLista(hora, inicio, modificado); ok && !t.After(a.c.Inicio) {
			return registroReciente, t, p.PID
		}
	}
	return registroSinSesion, modificado, 0
}

func (a *analisis) agregarRegistro(clase int, g grupoRegistros, id, cliente string) {
	h := Hallazgo{
		Nivel: "MEDIA", Seccion: "JUEGO", Cliente: cliente, Rutas: g.rutas, Hora: g.ultimo, Prueba: g.pruebas,
		Que: fmt.Sprintf("El ID %s de la lista de mods coincide con %s.", id, cliente),
	}
	switch clase {
	case registroAnterior:
		h.Tipo = "Registro anterior al juego"
		h.Limite = "El registro se modificó antes del inicio del juego."
	case registroComprimido:
		h.Tipo = "Registro archivado"
		h.Limite = "La fecha puede ser la de compresión al reiniciar. Este archivo no identifica la sesión actual."
	case registroSinSesion:
		h.Tipo = "Registro sin sesión confirmada"
		h.Limite = "Falta una coincidencia única de carpeta y hora de arranque con un proceso de Minecraft. La hora mostrada es la de modificación del archivo."
	}
	h.Titulo = cliente + " · " + h.Tipo + " · " + base(g.rutas[0])
	if len(g.rutas) > 1 {
		h.Titulo = fmt.Sprintf("%s · %s · %d archivos", cliente, h.Tipo, len(g.rutas))
	}
	a.r.Hallazgos = append(a.r.Hallazgos, h)
}
