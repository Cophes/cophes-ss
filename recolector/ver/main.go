// ver abre un SS-*.json.gz guardado y muestra la pantalla de resultados.
//
//	go run ./ver [-firmas <archivo>] [-texto] SS-<fecha>.json.gz
package main

import (
	"flag"
	"fmt"
	"os"

	"mcss/recolector/informe"
)

func main() {
	firmas := flag.String("firmas", "", "otro archivo de firmas (por defecto, la lista incluida en el exe)")
	texto := flag.Bool("texto", false, "imprime el informe en texto en vez de abrir la pantalla")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "uso: ver [-firmas <archivo>] [-texto] SS-<fecha>.json.gz")
		os.Exit(2)
	}
	if err := ver(flag.Arg(0), *firmas, *texto); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func ver(ruta, rutaFirmas string, texto bool) error {
	b, err := informe.Abrir(ruta)
	if err != nil {
		return err
	}
	f := informe.FirmasIncluidas()
	if rutaFirmas != "" {
		if f, err = informe.LeerFirmas(rutaFirmas); err != nil {
			return err
		}
	}
	r, err := informe.Analizar(b, f)
	if err != nil {
		return err
	}
	if texto || !informe.EsConsola() {
		fmt.Print(informe.Texto(r))
		return nil
	}
	return informe.Mostrar(r, b, f, ruta)
}
