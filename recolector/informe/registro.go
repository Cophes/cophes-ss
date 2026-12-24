package informe

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	maxRegistroEntrada    = maxInforme
	maxRegistroSecciones  = 64
	maxRegistroJars       = 2000
	maxRegistroModsPorJar = 50
	maxRegistroModsEnLog  = 500
	maxRegistroSospechas  = 500
	maxRegistroConteo     = 1_000_000_000
)

type registroEntrada struct {
	Version    string            `json:"version"`
	Plataforma string            `json:"plataforma"`
	Captura    string            `json:"captura"`
	Secciones  []registroSeccion `json:"secciones"`
}

type registroSeccion struct {
	Nombre string          `json:"nombre"`
	Estado string          `json:"estado"`
	Datos  json.RawMessage `json:"datos"`
}

type registroJarCrudo struct {
	SHA256            string                     `json:"sha256"`
	Origen            string                     `json:"origen"`
	Clases            int                        `json:"clases"`
	Nativos           json.RawMessage            `json:"nativos"`
	Mods              []registroMod              `json:"mods"`
	Paquetes          json.RawMessage            `json:"paquetes"`
	Manifiesto        map[string]json.RawMessage `json:"manifiesto"`
	ExtensionEnganosa bool                       `json:"extension_enganosa"`
	Errores           json.RawMessage            `json:"errores"`
}

type registroMod struct {
	ID       string `json:"id"`
	Cargador string `json:"cargador"`
}

type registroJuegoCrudo struct {
	Logs []registroLogCrudo `json:"logs"`
}

type registroLogCrudo struct {
	Mods []struct {
		ID string `json:"id"`
	} `json:"mods"`
}

type registroSalida struct {
	Esquema       string                `json:"esquema"`
	Version       int                   `json:"version"`
	Plataforma    string                `json:"plataforma"`
	Captura       string                `json:"captura,omitempty"`
	VersionSS     string                `json:"version_ss,omitempty"`
	Clientes      []registroCliente     `json:"clientes"`
	Senales       []registroSenal       `json:"senales"`
	Observaciones registroObservaciones `json:"observaciones"`
	Sospechas     []registroSospecha    `json:"sospechas"`
	Cobertura     registroCobertura     `json:"cobertura"`
}

type registroCliente struct {
	Nombre string   `json:"nombre"`
	Nivel  string   `json:"nivel"`
	Tipos  []string `json:"tipos"`
}

type registroSenal struct {
	Seccion string `json:"seccion"`
	Tipo    string `json:"tipo"`
	Nivel   string `json:"nivel"`
	Veces   int    `json:"veces"`
}

// registroConocido: JAR atribuido a un cliente; Nuevo si su hash no estaba en la lista.
type registroConocido struct {
	SHA256     string `json:"sha256"`
	Cliente    string `json:"cliente"`
	Nuevo      bool   `json:"nuevo"`
	Contenedor string `json:"contenedor,omitempty"`
}

type registroObservaciones struct {
	JarsConocidos   []registroConocido     `json:"jars_conocidos"`
	Jars            []registroJarObservado `json:"jars"`
	ModsEnLogSinJar []registroModLog       `json:"mods_en_log_sin_jar"`
}

type registroJarObservado struct {
	SHA256            string        `json:"sha256"`
	Clases            int           `json:"clases"`
	Nativos           int           `json:"nativos"`
	Mods              []registroMod `json:"mods"`
	Agente            bool          `json:"agente"`
	ExtensionEnganosa bool          `json:"extension_enganosa"`
	Contenedor        string        `json:"contenedor,omitempty"`
}

type registroModLog struct {
	ID        string `json:"id"`
	Menciones int    `json:"menciones"`
}

type registroSospecha struct {
	Tipo       string   `json:"tipo"`
	SHA256     string   `json:"sha256,omitempty"`
	ID         string   `json:"id,omitempty"`
	Cargadores []string `json:"cargadores,omitempty"`
}

type registroCobertura struct {
	FuentesParciales []string         `json:"fuentes_parciales"`
	JarsSinSHA256    int              `json:"jars_sin_sha256,omitempty"`
	Truncado         bool             `json:"truncado"`
	Omitidos         registroOmitidos `json:"omitidos,omitempty"`
}

type registroOmitidos struct {
	Jars       int `json:"jars,omitempty"`
	Conocidos  int `json:"jars_conocidos,omitempty"`
	ModsPorJar int `json:"mods_por_jar,omitempty"`
	ModsEnLog  int `json:"mods_en_log,omitempty"`
	Sospechas  int `json:"sospechas,omitempty"`
}

type jarRegistroAcumulado struct {
	SHA256            string
	Origen            string
	Clases            int
	Nativos           int
	Mods              map[string]registroMod
	Cargadores        map[string]bool
	Agente            bool
	ExtensionEnganosa bool
	Contenedor        string
}

var cargadoresRegistro = map[string]bool{
	"fabric": true, "quilt": true, "forge": true, "forge-legacy": true, "neoforge": true,
}

var idsEntornoRegistro = map[string]bool{
	"minecraft": true, "java": true, "fabricloader": true, "forge": true, "neoforge": true,
}

// Registro genera un resumen local minimizado para revisar reglas manualmente.
func Registro(datos []byte, f *Firmas) ([]byte, error) {
	if len(datos) == 0 || len(datos) > maxRegistroEntrada {
		return nil, errors.New("tamaño de informe no válido")
	}
	var entrada registroEntrada
	if err := json.Unmarshal(datos, &entrada); err != nil {
		return nil, errors.New("JSON de informe no válido")
	}
	if entrada.Version == "" || entrada.Secciones == nil || len(entrada.Secciones) == 0 || len(entrada.Secciones) > maxRegistroSecciones {
		return nil, errors.New("estructura de informe no válida")
	}
	plataforma := "windows"
	switch strings.ToLower(entrada.Plataforma) {
	case "":
	case "windows":
		plataforma = "windows"
	case "linux":
		plataforma = "linux"
	default:
		return nil, errors.New("plataforma no válida")
	}

	parcial := map[string]bool{}
	vieronJars, vieronJuego := false, false
	for _, s := range entrada.Secciones {
		switch s.Nombre {
		case "JARS":
			vieronJars = true
			if s.Estado != "ok" || len(s.Datos) == 0 || bytes.Equal(bytes.TrimSpace(s.Datos), []byte("null")) {
				parcial["JARS"] = true
			}
		case "JUEGO":
			vieronJuego = true
			if s.Estado != "ok" || len(s.Datos) == 0 || bytes.Equal(bytes.TrimSpace(s.Datos), []byte("null")) {
				parcial["JUEGO"] = true
			}
		}
	}
	if !vieronJars {
		parcial["JARS"] = true
	}
	if !vieronJuego {
		parcial["JUEGO"] = true
	}
	if !vieronJars && !vieronJuego {
		return nil, errors.New("faltan las fuentes JARS y JUEGO")
	}

	jars := map[string]*jarRegistroAcumulado{}
	idsEnJars := map[string]bool{}
	vistos := map[registroConocido]bool{}

	analizado, err := Analizar(datos, f)
	if err != nil {
		return nil, err
	}
	resultado := registroSalida{
		Esquema:    "minecraft-ss-registro",
		Version:    2,
		Plataforma: plataforma,
		Captura:    capturaValida(entrada.Captura),
		VersionSS:  versionValida(entrada.Version),
		Clientes:   []registroCliente{},
		Senales:    []registroSenal{},
		Observaciones: registroObservaciones{
			JarsConocidos:   []registroConocido{},
			Jars:            []registroJarObservado{},
			ModsEnLogSinJar: []registroModLog{},
		},
		Sospechas: []registroSospecha{},
		Cobertura: registroCobertura{FuentesParciales: []string{}},
	}
	resultado.resumir(analizado, f)

	for _, s := range entrada.Secciones {
		if s.Nombre != "JARS" || len(s.Datos) == 0 || bytes.Equal(bytes.TrimSpace(s.Datos), []byte("null")) {
			continue
		}
		var lista []registroJarCrudo
		if err := json.Unmarshal(s.Datos, &lista); err != nil || lista == nil {
			return nil, errors.New("datos de JARS no válidos")
		}
		var disco []jarDisco
		if json.Unmarshal(s.Datos, &disco) != nil || len(disco) != len(lista) {
			return nil, errors.New("datos de JARS no válidos")
		}
		for n, j := range lista {
			if j.Clases < 0 {
				return nil, errors.New("recuento de clases no válido")
			}
			nativos, err := longitudArreglo(j.Nativos)
			if err != nil {
				return nil, errors.New("recuento de nativos no válido")
			}
			errores, err := longitudArreglo(j.Errores)
			if err != nil {
				return nil, errors.New("estado de JARS no válido")
			}
			if errores > 0 {
				parcial["JARS"] = true
			}

			conocidos := false
			mods := make([]registroMod, 0, len(j.Mods))
			for _, m := range j.Mods {
				id, okID := normalizarIDRegistro(m.ID)
				loader, okLoader := normalizarCargadorRegistro(m.Cargador)
				if !okID || !okLoader {
					continue
				}
				idsEnJars[id] = true
				if modReconocidoPorFirmas(f, id) {
					conocidos = true
					continue
				}
				mods = append(mods, registroMod{ID: id, Cargador: loader})
			}
			sha, okSHA := normalizarSHA256Registro(j.SHA256)
			propio, atribuidos := false, map[string]bool{}
			for _, c := range conocidosDeJar(f, disco[n]) {
				propio = propio || c.Contenedor == ""
				atribuidos[c.SHA256] = true
				if vistos[c] {
					continue
				}
				vistos[c] = true
				if len(resultado.Observaciones.JarsConocidos) >= maxRegistroJars {
					resultado.Cobertura.Truncado = true
					resultado.Cobertura.Omitidos.Conocidos++
					continue
				}
				resultado.Observaciones.JarsConocidos = append(resultado.Observaciones.JarsConocidos, c)
			}
			for _, i := range disco[n].Internos {
				a := &jarRegistroAcumulado{Origen: "interno", Clases: limitarConteo(i.Clases), Agente: i.Agente, Contenedor: sha, Mods: map[string]registroMod{}}
				for _, m := range i.Mods {
					id, okID := normalizarIDRegistro(m.ID)
					loader, okLoader := normalizarCargadorRegistro(m.Cargador)
					if okID {
						idsEnJars[id] = true
					}
					if okID && okLoader && !modReconocidoPorFirmas(f, id) {
						a.Mods[id+"\x00"+loader] = registroMod{ID: id, Cargador: loader}
					}
				}
				var ok bool
				if a.SHA256, ok = normalizarSHA256Registro(i.SHA256); ok && okSHA && jars[a.SHA256] == nil && (len(a.Mods) > 0 || a.Agente && !atribuidos[a.SHA256]) {
					jars[a.SHA256] = a
				}
			}
			if (okSHA && hashReconocidoPorFirmas(f, sha)) || (len(mods) == 0 && (conocidos || propio)) || paqueteReconocido(f, j.Paquetes) {
				continue
			}
			if !okSHA {
				resultado.Cobertura.JarsSinSHA256++
				continue
			}
			indicio := declaraAgenteRegistro(j.Manifiesto) || (j.ExtensionEnganosa && j.Clases > 0) || len(mods) > 0
			if esOrigenNeutroRegistro(j.Origen) && !indicio {
				continue
			}
			a := jars[sha]
			if a == nil || a.Contenedor != "" {
				a = &jarRegistroAcumulado{SHA256: sha, Origen: j.Origen, Mods: map[string]registroMod{}, Cargadores: map[string]bool{}}
				jars[sha] = a
			}
			if j.Clases > a.Clases {
				a.Clases = limitarConteo(j.Clases)
			}
			if nativos > a.Nativos {
				a.Nativos = limitarConteo(nativos)
			}
			a.Agente = a.Agente || declaraAgenteRegistro(j.Manifiesto)
			a.ExtensionEnganosa = a.ExtensionEnganosa || j.ExtensionEnganosa
			for _, m := range mods {
				a.Mods[m.ID+"\x00"+m.Cargador] = m
				a.Cargadores[m.Cargador] = true
			}
		}
	}

	shaOrden := make([]string, 0, len(jars))
	for sha := range jars {
		shaOrden = append(shaOrden, sha)
	}
	sort.Slice(shaOrden, func(i, j int) bool {
		a, b := jars[shaOrden[i]], jars[shaOrden[j]]
		pa, pb := prioridadJarRegistro(a), prioridadJarRegistro(b)
		if pa != pb {
			return pa < pb
		}
		return shaOrden[i] < shaOrden[j]
	})
	if len(shaOrden) > maxRegistroJars {
		resultado.Cobertura.Truncado = true
		resultado.Cobertura.Omitidos.Jars = len(shaOrden) - maxRegistroJars
		shaOrden = shaOrden[:maxRegistroJars]
	}

	for _, sha := range shaOrden {
		a := jars[sha]
		mods := make([]registroMod, 0, len(a.Mods))
		for _, m := range a.Mods {
			mods = append(mods, m)
		}
		sort.Slice(mods, func(i, j int) bool {
			if mods[i].ID != mods[j].ID {
				return mods[i].ID < mods[j].ID
			}
			return mods[i].Cargador < mods[j].Cargador
		})
		if len(mods) > maxRegistroModsPorJar {
			resultado.Cobertura.Truncado = true
			resultado.Cobertura.Omitidos.ModsPorJar += len(mods) - maxRegistroModsPorJar
			mods = mods[:maxRegistroModsPorJar]
		}
		cargadores := make([]string, 0, len(a.Cargadores))
		for c := range a.Cargadores {
			cargadores = append(cargadores, c)
		}
		sort.Strings(cargadores)
		resultado.Observaciones.Jars = append(resultado.Observaciones.Jars, registroJarObservado{
			SHA256: sha, Clases: a.Clases, Nativos: a.Nativos, Mods: mods,
			Agente: a.Agente, ExtensionEnganosa: a.ExtensionEnganosa, Contenedor: a.Contenedor,
		})
		if a.Agente {
			resultado.Sospechas = append(resultado.Sospechas, registroSospecha{Tipo: "agente_java_declarado", SHA256: sha})
		}
		if a.ExtensionEnganosa && a.Clases > 0 {
			resultado.Sospechas = append(resultado.Sospechas, registroSospecha{Tipo: "extension_enganosa_con_clases", SHA256: sha})
		}
		if len(cargadores) > 1 {
			resultado.Sospechas = append(resultado.Sospechas, registroSospecha{Tipo: "varios_cargadores_en_jar", SHA256: sha, Cargadores: cargadores})
		}
	}

	modsLog := map[string]int{}
	for _, s := range entrada.Secciones {
		if s.Nombre != "JUEGO" || len(s.Datos) == 0 || bytes.Equal(bytes.TrimSpace(s.Datos), []byte("null")) {
			continue
		}
		var juegos []registroJuegoCrudo
		if err := json.Unmarshal(s.Datos, &juegos); err != nil || juegos == nil {
			return nil, errors.New("datos de JUEGO no válidos")
		}
		for _, juego := range juegos {
			for _, log := range juego.Logs {
				for _, m := range log.Mods {
					id, ok := normalizarIDRegistro(m.ID)
					if !ok || idsEntornoRegistro[id] || idsEnJars[id] || modReconocidoPorFirmas(f, id) {
						continue
					}
					modsLog[id]++
				}
			}
		}
	}
	idsLog := make([]string, 0, len(modsLog))
	for id := range modsLog {
		idsLog = append(idsLog, id)
	}
	sort.Strings(idsLog)
	if len(idsLog) > maxRegistroModsEnLog {
		resultado.Cobertura.Truncado = true
		resultado.Cobertura.Omitidos.ModsEnLog = len(idsLog) - maxRegistroModsEnLog
		idsLog = idsLog[:maxRegistroModsEnLog]
	}
	for _, id := range idsLog {
		resultado.Observaciones.ModsEnLogSinJar = append(resultado.Observaciones.ModsEnLogSinJar, registroModLog{ID: id, Menciones: limitarConteo(modsLog[id])})
	}

	sort.Slice(resultado.Sospechas, func(i, j int) bool {
		a, b := resultado.Sospechas[i], resultado.Sospechas[j]
		if prioridadSospechaRegistro(a.Tipo) != prioridadSospechaRegistro(b.Tipo) {
			return prioridadSospechaRegistro(a.Tipo) < prioridadSospechaRegistro(b.Tipo)
		}
		if a.Tipo != b.Tipo {
			return a.Tipo < b.Tipo
		}
		if a.SHA256 != b.SHA256 {
			return a.SHA256 < b.SHA256
		}
		return a.ID < b.ID
	})
	if len(resultado.Sospechas) > maxRegistroSospechas {
		resultado.Cobertura.Truncado = true
		resultado.Cobertura.Omitidos.Sospechas = len(resultado.Sospechas) - maxRegistroSospechas
		resultado.Sospechas = resultado.Sospechas[:maxRegistroSospechas]
	}
	for _, s := range entrada.Secciones {
		if nombre := seccionConocida(s.Nombre); s.Estado != "ok" && nombre != "" {
			parcial[nombre] = true
		}
	}
	if plataforma == "linux" && slices.ContainsFunc(analizado.NoComprobado, func(n string) bool { return strings.HasPrefix(n, "MEMORIA:") }) {
		parcial["MEMORIA"] = true
	}
	for nombre := range parcial {
		resultado.Cobertura.FuentesParciales = append(resultado.Cobertura.FuentesParciales, nombre)
	}
	sort.Strings(resultado.Cobertura.FuentesParciales)

	var salida bytes.Buffer
	enc := json.NewEncoder(&salida)
	enc.SetIndent("", "  ")
	if err := enc.Encode(resultado); err != nil {
		return nil, fmt.Errorf("no se pudo serializar el registro: %w", err)
	}
	return salida.Bytes(), nil
}

var (
	reCaptura   = regexp.MustCompile(`^[0-9a-f]{32}$`)
	reVersionSS = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4}){1,3}$`)
)

func capturaValida(s string) string { return soloSi(reCaptura, s) }
func versionValida(s string) string { return soloSi(reVersionSS, s) }

func soloSi(re *regexp.Regexp, s string) string {
	if re.MatchString(s) {
		return s
	}
	return ""
}

// resumir agrupa los hallazgos por cliente y por tipo de señal, sin rutas.
func (r *registroSalida) resumir(a *Resultado, f *Firmas) {
	for _, h := range a.Hallazgos {
		seccion := seccionConocida(h.Seccion)
		if seccion == "" {
			continue
		}
		if f != nil && slices.ContainsFunc(f.Clientes, func(c Cliente) bool { return c.Nombre == h.Cliente }) {
			i := slices.IndexFunc(r.Clientes, func(c registroCliente) bool { return c.Nombre == h.Cliente })
			if i < 0 {
				r.Clientes = append(r.Clientes, registroCliente{Nombre: h.Cliente, Nivel: h.Nivel})
				i = len(r.Clientes) - 1
			}
			if !slices.Contains(r.Clientes[i].Tipos, h.Tipo) {
				r.Clientes[i].Tipos = append(r.Clientes[i].Tipos, h.Tipo)
			}
		}
		i := slices.IndexFunc(r.Senales, func(s registroSenal) bool {
			return s.Seccion == seccion && s.Tipo == h.Tipo && s.Nivel == h.Nivel
		})
		if i < 0 {
			r.Senales = append(r.Senales, registroSenal{Seccion: seccion, Tipo: h.Tipo, Nivel: h.Nivel})
			i = len(r.Senales) - 1
		}
		r.Senales[i].Veces++
	}
}

// seccionConocida devuelve el nombre propio de una sección o "" si no existe.
func seccionConocida(nombre string) string {
	for _, s := range append([]string{"HISTORIAL", "ENTORNO", "MEMORIA"}, seccionesEsperadas...) {
		if strings.HasPrefix(nombre, s) {
			return s
		}
	}
	return ""
}

// conocidosDeJar atribuye a un cliente el JAR o el JAR interno que coincide.
func conocidosDeJar(f *Firmas, j jarDisco) []registroConocido {
	if f == nil || f.ejemplo {
		return nil
	}
	var lista []registroConocido
	fuera, _ := normalizarSHA256Registro(j.SHA256)
	for _, cl := range f.Clientes {
		if fuera != "" && len(cl.contenido(jarInterno{SHA256: j.SHA256, Mods: j.Mods, Paquetes: j.Paquetes})) > 0 {
			lista = append(lista, registroConocido{SHA256: fuera, Cliente: cl.Nombre, Nuevo: !hashReconocidoPorFirmas(f, fuera)})
		}
		for _, i := range j.Internos {
			if sha, ok := normalizarSHA256Registro(i.SHA256); ok && len(cl.contenido(i)) > 0 {
				lista = append(lista, registroConocido{SHA256: sha, Cliente: cl.Nombre, Nuevo: !hashReconocidoPorFirmas(f, sha), Contenedor: fuera})
			}
		}
	}
	return lista
}

func longitudArreglo(raw json.RawMessage) (int, error) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return 0, nil
	}
	var elementos []json.RawMessage
	if err := json.Unmarshal(raw, &elementos); err != nil || elementos == nil {
		return 0, errors.New("se esperaba un arreglo")
	}
	return len(elementos), nil
}

func limitarConteo(n int) int {
	if n > maxRegistroConteo {
		return maxRegistroConteo
	}
	if n < 0 {
		return 0
	}
	return n
}

func normalizarIDRegistro(s string) (string, bool) {
	if len(s) == 0 || len(s) > 128 {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.') {
			return "", false
		}
	}
	return strings.ToLower(s), true
}

func normalizarCargadorRegistro(s string) (string, bool) {
	if len(s) == 0 || len(s) > 32 {
		return "", false
	}
	s = strings.ToLower(s)
	return s, cargadoresRegistro[s]
}

func normalizarSHA256Registro(s string) (string, bool) {
	if len(s) != 64 {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return "", false
		}
	}
	return strings.ToLower(s), true
}

func esOrigenNeutroRegistro(origen string) bool {
	switch strings.ToLower(origen) {
	case "perfil", "descargas", "escritorio", "temp", "biblioteca", "proceso java", "versiones":
		return true
	default:
		return false
	}
}

func prioridadJarRegistro(j *jarRegistroAcumulado) int {
	if j.Agente {
		return 0
	}
	if j.ExtensionEnganosa && j.Clases > 0 {
		return 1
	}
	if len(j.Cargadores) > 1 {
		return 2
	}
	if j.Contenedor != "" {
		return 4
	}
	return 3
}

func prioridadSospechaRegistro(tipo string) int {
	switch tipo {
	case "agente_java_declarado":
		return 0
	case "extension_enganosa_con_clases":
		return 1
	case "varios_cargadores_en_jar":
		return 2
	default:
		return 3
	}
}

func declaraAgenteRegistro(manifiesto map[string]json.RawMessage) bool {
	for _, clave := range []string{"Premain-Class", "Agent-Class", "Launcher-Agent-Class"} {
		if _, ok := manifiesto[clave]; ok {
			return true
		}
	}
	return false
}

func paqueteReconocido(f *Firmas, paquetesRaw json.RawMessage) bool {
	if f == nil {
		return false
	}
	if len(paquetesRaw) == 0 || bytes.Equal(bytes.TrimSpace(paquetesRaw), []byte("null")) {
		return false
	}
	var paquetes []string
	if json.Unmarshal(paquetesRaw, &paquetes) != nil {
		return false
	}
	for _, cliente := range f.Clientes {
		for _, paquete := range paquetes {
			for _, prefijo := range cliente.Paquetes {
				if prefijo != "" && (paquete == prefijo || strings.HasPrefix(paquete, prefijo+"/")) {
					return true
				}
			}
		}
	}
	return false
}

func modReconocidoPorFirmas(f *Firmas, id string) bool {
	if f == nil || id == "" {
		return false
	}
	for _, cliente := range f.Clientes {
		for _, firma := range cliente.Mods {
			if firma != "" && strings.EqualFold(id, firma) {
				return true
			}
		}
	}
	return false
}

func hashReconocidoPorFirmas(f *Firmas, sha string) bool {
	if f == nil || sha == "" {
		return false
	}
	for _, cliente := range f.Clientes {
		if cliente.coincideSHA256(sha) {
			return true
		}
	}
	return false
}
