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
