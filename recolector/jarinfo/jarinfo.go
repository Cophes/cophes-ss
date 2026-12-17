package jarinfo

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	maxArchivo  = 512 << 20
	maxMetadato = 1 << 20
	maxPaquetes = 500
	maxMods     = 500
)

type Mod struct {
	Cargador    string   `json:"cargador"`
	ID          string   `json:"id,omitempty"`
	Nombre      string   `json:"nombre,omitempty"`
	Version     string   `json:"version,omitempty"`
	Entrypoints []string `json:"entrypoints,omitempty"`
	Mixins      []string `json:"mixins,omitempty"`
}

type Info struct {
	Ruta              string            `json:"ruta"`
	Tamano            int64             `json:"tamano"`
	SHA1              string            `json:"sha1"`
	SHA256            string            `json:"sha256"`
	ExtensionEnganosa bool              `json:"extension_enganosa"`
	Clases            int               `json:"clases"`
	ClasesUnaLetra    int               `json:"clases_una_letra"`
	Paquetes          []string          `json:"paquetes"`
	Nativos           []string          `json:"nativos,omitempty"`
	Anidados          []string          `json:"anidados,omitempty"`
	Manifiesto        map[string]string `json:"manifiesto,omitempty"`
	Mods              []Mod             `json:"mods,omitempty"`
	Errores           []string          `json:"errores,omitempty"`
}

var manifestClaves = map[string]bool{
	"Main-Class":              true,
	"Premain-Class":           true,
	"Agent-Class":             true,
	"Launcher-Agent-Class":    true,
	"Can-Redefine-Classes":    true,
	"Can-Retransform-Classes": true,
	"Implementation-Title":    true,
	"Implementation-Version":  true,
}

func EsZip(ruta string) bool {
	f, err := os.Open(ruta)
	if err != nil {
		return false
	}
	defer f.Close()
	var firma [4]byte
	if _, err := io.ReadFull(f, firma[:]); err != nil {
		return false
	}
	return string(firma[:]) == "PK\x03\x04"
}

func Analizar(ruta string) (*Info, error) {
	st, err := os.Stat(ruta)
	if err != nil {
		return nil, err
	}
	if st.Size() > maxArchivo {
		return nil, fmt.Errorf("archivo demasiado grande: %d bytes", st.Size())
	}
	zr, err := zip.OpenReader(ruta)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	sha, sha256sum, err := hashesArchivo(ruta)
	if err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(ruta))
	info := &Info{
		Ruta:              ruta,
		Tamano:            st.Size(),
		SHA1:              sha,
		SHA256:            sha256sum,
		ExtensionEnganosa: ext != ".jar" && ext != ".zip",
	}
	paquetes := map[string]bool{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			continue
		}
		analizarEntrada(f, info, paquetes)
	}
	lista := make([]string, 0, len(paquetes))
	for p := range paquetes {
		lista = append(lista, p)
	}
	sort.Strings(lista)
	if len(lista) > maxPaquetes {
		info.Errores = append(info.Errores, fmt.Sprintf("paquetes truncados: %d", len(lista)))
		lista = lista[:maxPaquetes]
	}
	info.Paquetes = lista
	return info, nil
}

func hashesArchivo(ruta string) (string, string, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	h1, h256 := sha1.New(), sha256.New()
	if _, err := io.Copy(io.MultiWriter(h1, h256), f); err != nil {
		return "", "", err
	}
	return hex.EncodeToString(h1.Sum(nil)), hex.EncodeToString(h256.Sum(nil)), nil
}

func analizarEntrada(f *zip.File, info *Info, paquetes map[string]bool) {
	nombre := f.Name
	base := path.Base(nombre)
	lower := strings.ToLower(nombre)
	switch {
	case len(base) >= 6 && strings.EqualFold(base[len(base)-6:], ".class"):
		info.Clases++
		stem := base[:len(base)-6]
		if len(stem) == 1 && (('a' <= stem[0] && stem[0] <= 'z') || ('A' <= stem[0] && stem[0] <= 'Z')) {
			info.ClasesUnaLetra++
		}
		dir := path.Dir(nombre)
		if dir == "." {
			dir = "(raiz)"
		}
		paquetes[dir] = true
	case tieneSufijo(lower, ".dll", ".so", ".dylib", ".jnilib"):
		info.Nativos = append(info.Nativos, nombre)
	case tieneSufijo(lower, ".jar"):
		info.Anidados = append(info.Anidados, nombre)
	}

	var parse func([]byte) ([]Mod, error)
	switch nombre {
	case "fabric.mod.json":
		parse = parseFabric
	case "quilt.mod.json":
		parse = parseQuilt
	case "META-INF/mods.toml":
		parse = func(d []byte) ([]Mod, error) { return parseToml(d, "forge") }
	case "META-INF/neoforge.mods.toml":
		parse = func(d []byte) ([]Mod, error) { return parseToml(d, "neoforge") }
	case "mcmod.info":
		parse = parseMcmod
	case "META-INF/MANIFEST.MF":
		if data, ok := leerMetadato(f, info); ok {
			info.Manifiesto = parseManifest(data)
		}
		return
	default:
		return
	}
	data, ok := leerMetadato(f, info)
	if !ok {
		return
	}
	mods, err := parse(data)
	restantes := maxMods - len(info.Mods)
	if restantes < 0 {
		restantes = 0
	}
	if len(mods) > restantes {
		mods = mods[:restantes]
		info.Errores = append(info.Errores, fmt.Sprintf("mods truncados: limite de %d", maxMods))
	}
	info.Mods = append(info.Mods, mods...)
	if err != nil {
		info.Errores = append(info.Errores, nombre+": "+err.Error())
	}
}

func tieneSufijo(s string, sufijos ...string) bool {
	for _, x := range sufijos {
		if strings.HasSuffix(s, x) {
			return true
		}
	}
	return false
}

func leerMetadato(f *zip.File, info *Info) ([]byte, bool) {
	if f.UncompressedSize64 > maxMetadato {
		info.Errores = append(info.Errores, "metadato demasiado grande: "+f.Name)
		return nil, false
	}
	rc, err := f.Open()
	if err != nil {
		info.Errores = append(info.Errores, f.Name+": "+err.Error())
		return nil, false
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxMetadato))
	if err != nil {
		info.Errores = append(info.Errores, f.Name+": "+err.Error())
		return nil, false
	}
	return data, true
}

type fabricJSON struct {
	ID          string                     `json:"id"`
	Name        string                     `json:"name"`
	Version     string                     `json:"version"`
	Entrypoints map[string]json.RawMessage `json:"entrypoints"`
	Mixins      []json.RawMessage          `json:"mixins"`
}

func parseFabric(data []byte) ([]Mod, error) {
	var f fabricJSON
	if err := json.Unmarshal(sinControl(data), &f); err != nil {
		return nil, err
	}
	m := Mod{
		Cargador:    "fabric",
		ID:          limpiarMetadata(f.ID, 256),
		Nombre:      limpiarMetadata(f.Name, 256),
		Version:     limpiarMetadata(f.Version, 128),
		Entrypoints: claves(f.Entrypoints),
		Mixins:      mixinsFabric(f.Mixins),
	}
	if m.ID == "" {
		return nil, fmt.Errorf("falta id de mod")
	}
	return []Mod{m}, nil
}

func mixinsFabric(lista []json.RawMessage) []string {
	var out []string
	for _, raw := range lista {
		var s string
		var obj struct {
			Config string `json:"config"`
		}
		if json.Unmarshal(raw, &s) == nil {
			out = append(out, s)
		} else if json.Unmarshal(raw, &obj) == nil && obj.Config != "" {
			out = append(out, obj.Config)
		}
	}
	return out
}

type quiltJSON struct {
	QuiltLoader struct {
		ID       string `json:"id"`
		Version  string `json:"version"`
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
		Entrypoints map[string]json.RawMessage `json:"entrypoints"`
	} `json:"quilt_loader"`
	Mixin json.RawMessage `json:"mixin"`
}

func parseQuilt(data []byte) ([]Mod, error) {
	var q quiltJSON
	if err := json.Unmarshal(sinControl(data), &q); err != nil {
		return nil, err
	}
	ql := q.QuiltLoader
	m := Mod{
		Cargador:    "quilt",
		ID:          limpiarMetadata(ql.ID, 256),
		Nombre:      limpiarMetadata(ql.Metadata.Name, 256),
		Version:     limpiarMetadata(ql.Version, 128),
		Entrypoints: claves(ql.Entrypoints),
		Mixins:      mixinsQuilt(q.Mixin),
	}
	if m.ID == "" {
		return nil, fmt.Errorf("falta id de mod")
	}
	return []Mod{m}, nil
}

func mixinsQuilt(raw json.RawMessage) []string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []string{s}
	}
	var arr []string
	json.Unmarshal(raw, &arr)
	return arr
}

func parseToml(data []byte, cargador string) ([]Mod, error) {
	var mods []Mod
	var actual *Mod
	truncado := false
	for _, linea := range strings.Split(string(data), "\n") {
		linea = strings.TrimSpace(strings.TrimSuffix(linea, "\r"))
		linea = strings.TrimSpace(sinComentarioToml(linea))
		if strings.HasPrefix(linea, "[[") && strings.HasSuffix(linea, "]]") {
			actual = nil
			if strings.TrimSpace(linea[2:len(linea)-2]) == "mods" {
				if len(mods) < maxMods {
					mods = append(mods, Mod{Cargador: cargador})
					actual = &mods[len(mods)-1]
				} else {
					truncado = true
				}
			}
			continue
		}
		if strings.HasPrefix(linea, "[") {
			actual = nil
			continue
		}
		if actual == nil {
			continue
		}
		i := strings.IndexByte(linea, '=')
		if i < 0 {
			continue
		}
		clave := strings.TrimSpace(linea[:i])
		valor, ok := valorToml(linea[i+1:])
		if !ok {
			continue
		}
		switch clave {
		case "modId":
			actual.ID = valor
		case "displayName":
			actual.Nombre = valor
		case "version":
			actual.Version = valor
		}
	}
	filtrados := mods[:0]
	for _, m := range mods {
		m.ID = limpiarMetadata(m.ID, 256)
		m.Nombre = limpiarMetadata(m.Nombre, 256)
		m.Version = limpiarMetadata(m.Version, 128)
		if m.ID != "" {
			filtrados = append(filtrados, m)
		}
	}
	if truncado {
		return filtrados, fmt.Errorf("limite de %d mods alcanzado", maxMods)
	}
	return filtrados, nil
}

func sinComentarioToml(s string) string {
	var quote rune
	escapado := false
	for i, r := range s {
		if quote == '"' && r == '\\' && !escapado {
			escapado = true
			continue
		}
		if r == quote && !escapado {
			quote = 0
		} else if quote == 0 && (r == '"' || r == '\'') {
			quote = r
		} else if quote == 0 && r == '#' {
			return s[:i]
		}
		escapado = false
	}
	return s
}

func valorToml(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return "", false
	}
	if s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1], true
	}
	if s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	v, err := strconv.Unquote(s)
	return v, err == nil
}

func limpiarMetadata(s string, max int) string {
	s = strings.TrimSpace(string(bytes.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, []byte(s))))
	if len(s) > max {
		s = s[:max]
	}
	return strings.TrimSpace(s)
}

type legacyMod struct {
	Modid   string `json:"modid"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

func parseMcmod(data []byte) ([]Mod, error) {
	var lista []legacyMod
	if err := json.Unmarshal(data, &lista); err != nil {
		var obj struct {
			ModList []legacyMod `json:"modList"`
		}
		if err2 := json.Unmarshal(data, &obj); err2 != nil {
			return nil, err
		}
		lista = obj.ModList
	}
	var mods []Mod
	for _, m := range lista {
		mods = append(mods, Mod{Cargador: "forge-legacy", ID: m.Modid, Nombre: m.Name, Version: m.Version})
	}
	return mods, nil
}

func parseManifest(data []byte) map[string]string {
	todos := map[string]string{}
	clave := ""
	for _, linea := range strings.Split(string(data), "\n") {
		linea = strings.TrimSuffix(linea, "\r")
		if strings.HasPrefix(linea, " ") {
			if clave != "" {
				todos[clave] += linea[1:]
			}
			continue
		}
		i := strings.Index(linea, ":")
		if i < 0 {
			clave = ""
			continue
		}
		clave = strings.TrimSpace(linea[:i])
		todos[clave] = strings.TrimSpace(linea[i+1:])
	}
	out := map[string]string{}
	for k, v := range todos {
		if manifestClaves[k] {
			out[k] = v
		}
	}
	return out
}

// sinControl cambia los caracteres de control por espacios.
func sinControl(b []byte) []byte {
	return bytes.Map(func(r rune) rune {
		if r < 0x20 {
			return ' '
		}
		return r
	}, b)
}

func claves(m map[string]json.RawMessage) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
