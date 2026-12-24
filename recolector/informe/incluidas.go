package informe

import (
	"embed"
	"encoding/json"
)

//go:embed firmas*.json
var archivosFirmas embed.FS

// FirmasIncluidas devuelve la lista de clientes incluida en el exe.
func FirmasIncluidas() *Firmas {
	b, err := archivosFirmas.ReadFile("firmas.json")
	ejemplo := err != nil
	if err != nil {
		b, _ = archivosFirmas.ReadFile("firmas.ejemplo.json")
	}
	f := &Firmas{ejemplo: ejemplo}
	if json.Unmarshal(b, f) != nil {
		return nil
	}
	return f
}

// ListaReal indica si están disponibles las reglas de clientes.
func (f *Firmas) ListaReal() bool { return f != nil && !f.ejemplo && len(f.Clientes) > 0 }
