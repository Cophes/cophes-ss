package minecraftlogs

import (
	"bufio"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

const (
	maxLineas = 400
	maxLinea  = 64 << 10
	maxMods   = 300
)

var (
	errSinEntradas = errors.New("lista de mods sin entradas reconocibles")
	ErrCargador    = errors.New("lista de mods de Quilt o Forge en otro formato")
)

type Mod struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

var inicioLista = regexp.MustCompile(`^\[[0-9]{2}:[0-9]{2}:[0-9]{2}\] \[[^]\r\n]+/INFO\]: Loading ([0-9]+) mods:$`)

// Cargadores cuya lista usa otro formato.
var otroCargador = regexp.MustCompile(`(?i)(with (Quilt) Loader|\b(NeoForge|Forge) mod loading, version|ModLauncher running: args .*--launchTarget,? (neoforge|forge)client)`)

// LeerMods: identificadores y versiones de la lista de mods de Fabric.
func LeerMods(ruta string) ([]Mod, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Leer(f, strings.HasSuffix(strings.ToLower(ruta), ".gz"))
}

// Leer interpreta la lista de mods de un registro ya abierto.
func Leer(f io.Reader, comprimido bool) ([]Mod, error) {
	r := f
	if comprimido {
		g, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		defer g.Close()
		r = g
	}
	tope := &io.LimitedReader{R: r, N: 2 << 20}
	sc := bufio.NewScanner(tope)
	sc.Buffer(make([]byte, 0, 4096), maxLinea)
	var mods []Mod
	dentro, invalida := false, false
	cargador := false
	leidas := 0
	for leidas < maxLineas && sc.Scan() {
		leidas++
		linea := sc.Text()
		if !dentro {
			m := inicioLista.FindStringSubmatch(linea)
			if len(m) != 2 {
				cargador = cargador || otroCargador.MatchString(linea)
				continue
			}
			dentro = true
			if m[1] == "0" {
				return nil, nil
			}
			continue
		}
		if !strings.HasPrefix(linea, "\t") {
			if invalida {
				return mods, fmt.Errorf("lista de mods con entradas no reconocidas")
			}
			if len(mods) == 0 {
				return nil, errSinEntradas
			}
			return mods, nil
		}
		if !strings.HasPrefix(linea, "\t- ") {
			continue
		}
		campos := strings.Fields(strings.TrimPrefix(linea, "\t- "))
		if len(campos) != 2 || !tokenSeguro(campos[0], 128) || !tokenSeguro(campos[1], 128) {
			invalida = true
			continue
		}
		if len(mods) == maxMods {
			return mods, fmt.Errorf("lista de mods excede el limite de %d", maxMods)
		}
		mods = append(mods, Mod{ID: campos[0], Version: campos[1]})
	}
	if err := sc.Err(); err != nil {
		return mods, err
	}
	if tope.N == 0 || dentro && leidas == maxLineas {
		return mods, fmt.Errorf("lista de mods truncada por el limite de lectura")
	}
	if dentro && invalida {
		return mods, fmt.Errorf("lista de mods con entradas no reconocidas")
	}
	if dentro && len(mods) == 0 {
		return nil, errSinEntradas
	}
	if !dentro && cargador {
		return nil, ErrCargador
	}
	return mods, nil
}

func tokenSeguro(s string, max int) bool {
	if s == "" || len(s) > max {
		return false
	}
	for _, r := range s {
		if r <= 0x20 || r == 0x7f || r == '<' || r == '>' {
			return false
		}
	}
	return true
}
