package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestPermisoRegistro(t *testing.T) {
	for _, c := range []struct {
		v          string
		err        error
		aceptar, r bool
	}{{"\n", nil, true, false}, {"R\r\n", nil, true, true}, {"r\n", nil, true, true}, {"n\n", nil, false, false}, {"s\n", nil, false, false}, {"", io.EOF, false, false}, {"R", io.EOF, false, false}} {
		a, r := consentimiento(c.v, c.err)
		if a != c.aceptar || r != c.r {
			t.Fatalf("opción %q: %v %v", c.v, a, r)
		}
	}
}

func TestNoSobrescribir(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "SS-prueba.registro.json")
	if err := escribirNuevo(ruta, []byte("original")); err != nil {
		t.Fatal(err)
	}
	if err := escribirNuevo(ruta, []byte("nuevo")); err == nil {
		t.Fatal("se permitió sobrescribir")
	}
	datos, err := os.ReadFile(ruta)
	if err != nil || string(datos) != "original" {
		t.Fatal("cambió el archivo")
	}
}
