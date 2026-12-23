//go:build windows

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInformeSinTextos(t *testing.T) {
	b, err := json.Marshal(ProcesoJava{Textos: []string{"ejemplo privado"}, LineaComandos: "argumentos privados"})
	if err != nil || strings.Contains(string(b), "privado") {
		t.Fatal("se guardaron datos en bruto de Java")
	}
}

func TestDispositivoSinSerie(t *testing.T) {
	if tipoDispositivo(`USB\VID_0000&PID_0001\SERIE-FICTICIA`) != `USB\VID_0000&PID_0001` {
		t.Fatal("identificador individual")
	}
}
func TestSoloPerfilActual(t *testing.T) {
	t.Setenv("USERPROFILE", `C:\Users\Prueba`)
	if p := perfiles(); len(p) != 1 || p[0] != `C:\Users\Prueba` {
		t.Fatal("perfil incorrecto")
	}
}
