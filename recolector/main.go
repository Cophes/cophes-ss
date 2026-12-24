package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"mcss/recolector/informe"
)

const version = "0.9.1"

type paso struct {
	nombre, que string
	f           func(*Seccion) error
}

const (
	verde    = "\x1b[32m"
	amarillo = "\x1b[33m"
	rojo     = "\x1b[31m"
	tenue    = "\x1b[2m"
	normal   = "\x1b[0m"

	// pantallaEntera: quita la región de desplazamiento y deja el cursor en su sitio.
	pantallaEntera = "\x1b7\x1b[r\x1b8"
)

// Hallazgo es una linea de una seccion. Nivel: "ALTA", "MEDIA", "ok", "" (dato) o "NC" (no se pudo comprobar).
type Hallazgo struct {
	Nivel string    `json:"nivel"`
	Texto string    `json:"texto"`
	Hora  time.Time `json:"hora,omitzero"`
	Rutas []string  `json:"rutas,omitempty"`
	SHA   string    `json:"sha256,omitempty"`
}

// Estado de una seccion: "ok", "parcial", "sin_permiso", "no_existe", "no_compatible" o "error".
type Seccion struct {
	Nombre    string     `json:"nombre"`
	Estado    string     `json:"estado"`
	Version   string     `json:"version"`
	Inicio    time.Time  `json:"inicio"`
	Fin       time.Time  `json:"fin"`
	Ms        int64      `json:"ms"`
	Error     string     `json:"error,omitempty"`
	Hallazgos []Hallazgo `json:"hallazgos"`
	Datos     any        `json:"datos"`
}

func (s *Seccion) add(nivel, formato string, a ...any) {
	s.Hallazgos = append(s.Hallazgos, Hallazgo{Nivel: nivel, Texto: fmt.Sprintf(formato, a...)})
}

// alerta: hallazgo con hora y rutas para el detalle.
func (s *Seccion) alerta(nivel string, cuando time.Time, rutas []string, formato string, a ...any) {
	s.Hallazgos = append(s.Hallazgos, Hallazgo{nivel, fmt.Sprintf(formato, a...), cuando, rutas, ""})
}

var (
	inicioSS time.Time
	arranque time.Time
	consola  bool
)

func main() {
	abrir := flag.String("abrir", "", "abre una SS guardada (SS-<fecha>.json.gz) sin recoger nada")
	registro := flag.Bool("registro", false, "exporta también el registro técnico local de mods y JAR")
	soloVersion := flag.Bool("version", false, "muestra la versión")
	flag.Parse()
	if *soloVersion {
		fmt.Printf("Cophes SS %s · %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
		return
	}
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	activarColor()
	consola = informe.EsConsola()
	if consola {
		fmt.Print(pantallaEntera)
	}
	if *abrir != "" {
		b, err := informe.Abrir(*abrir)
		if err == nil {
			err = resultados(b, *abrir, *registro)
		}
		if err != nil {
			fmt.Println(rojo + err.Error() + normal)
			os.Exit(1)
		}
		return
	}

	if consola {
		intro()
	}
	fmt.Printf("Cophes SS %s · revisión local de Minecraft\n", version)
	avisar()
	fmt.Println("El informe local contiene rutas, horas y datos técnicos. Nada se envía por red.")
	fmt.Println("Registro opcional para revisar nuevas reglas: clientes y señales, IDs de mods, hashes y")
	fmt.Println("rasgos de JAR y un número aleatorio de la SS, sin rutas ni nombre del equipo.")
	if *registro {
		fmt.Println("Enter acepta con registro local. N y Enter cancela.")
	} else {
		fmt.Println("Enter acepta. R y Enter acepta con registro local. N y Enter cancela.")
	}
	respuesta, err := bufio.NewReader(os.Stdin).ReadString('\n')
	aceptar, extra := consentimiento(respuesta, err)
	if !aceptar {
		fmt.Println("Revisión cancelada.")
		return
	}
	inicioSS = time.Now()
	var ver string
	arranque, ver = entorno()
	equipo, _ := os.Hostname()
	fmt.Printf("SS iniciada %s · %s · %s · arranque %s\n", hora(inicioSS), equipo, ver, hora(arranque))
	fmt.Printf("Minecraft SS %s · solo lectura · el informe se guarda en este PC\n\n", version)
	var secciones []*Seccion
	for _, p := range fuentes() {
		s := &Seccion{Nombre: p.nombre, Version: version}
		fin := progreso(p.nombre, p.que)
		s.Inicio = time.Now()
		func() {
			defer func() {
				if r := recover(); r != nil {
					s.Error = fmt.Sprint("fallo interno: ", r)
					s.Estado = "error"
				}
			}()
			if err := p.f(s); err != nil {
				s.Error = err.Error()
				s.Estado = estadoDeError(err)
			}
		}()
		finalizar(s)
		s.Fin = time.Now()
		s.Ms = s.Fin.Sub(s.Inicio).Milliseconds()
		if s.Estado == "" {
			s.Estado = "ok"
		}
		if s.Error != "" {
			s.add("NC", "%s", s.Error)
		}
		fin(s)
		secciones = append(secciones, s)
	}

	datos := map[string]any{
		"version": version, "captura": nuevaCaptura(), "ss_iniciada": inicioSS, "arranque": arranque, "equipo": equipo, "sistema": ver, "plataforma": runtime.GOOS, "secciones": secciones,
	}
	if runtime.GOOS == "windows" {
		datos["windows"] = ver
	}
	ruta, b := guardar(datos)
	if b == nil {
		os.Exit(1)
	}
	if err := resultados(b, ruta, extra || *registro); err != nil {
		fmt.Println(rojo + "no se pudo completar el informe: " + err.Error() + normal)
		os.Exit(1)
	}
}

// nuevaCaptura identifica una SS sin datos del equipo.
func nuevaCaptura() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func consentimiento(respuesta string, err error) (bool, bool) {
	if err != nil {
		return false, false
	}
	opcion := strings.TrimSpace(respuesta)
	extra := strings.EqualFold(opcion, "r")
	return opcion == "" || extra, extra
}

// resultados analiza el JSON y abre la pantalla, o imprime el informe si la salida no es una consola.
func resultados(b []byte, ruta string, registro bool) error {
	firmas := informe.FirmasIncluidas()
	r, err := informe.Analizar(b, firmas)
	if err != nil {
		return err
	}
	var errRegistro error
	if registro {
		errRegistro = exportarRegistro(b, ruta, firmas)
		if errRegistro != nil {
			fmt.Fprintln(os.Stderr, "No se guardó el registro:", errRegistro)
		}
	}
	if !consola {
		fmt.Print("\n" + informe.Texto(r))
		return errRegistro
	}
	return errors.Join(errRegistro, informe.Mostrar(r, b, firmas, ruta))
}

// progreso escribe una linea por seccion; mientras trabaja, la linea gira y cuenta los segundos.
func progreso(nombre, que string) func(*Seccion) {
	etiqueta := fmt.Sprintf("  %-24s %-34s", nombre, que)
	listo := make(chan struct{})
	var wg sync.WaitGroup
	if consola {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := time.Now()
			for i := 0; ; i++ {
				fmt.Printf("\r%s %c %ds", etiqueta, `|/-\`[i%4], int(time.Since(t).Seconds()))
				select {
				case <-listo:
					return
				case <-time.After(200 * time.Millisecond):
				}
			}
		}()
	}
	return func(s *Seccion) {
		close(listo)
		wg.Wait()
		estado, color := "ok", verde
		if s.Estado != "ok" {
			estado, color = "no comprobado", amarillo
		}
		borrar := ""
		if consola {
			borrar = "\r\x1b[K"
		}
		fmt.Printf("%s%s %s%-13s%s %s%5.1f s%s\n", borrar, etiqueta, color, estado, normal, tenue, float64(s.Ms)/1000, normal)
	}
}

func exportarRegistro(b []byte, ruta string, firmas *informe.Firmas) error {
	datos, err := informe.Registro(b, firmas)
	if err != nil {
		return err
	}
	nombre := strings.TrimSuffix(strings.TrimSuffix(ruta, ".gz"), ".json") + ".registro.json"
	if err := escribirNuevo(nombre, datos); err != nil {
		return err
	}
	fmt.Println("Registro local para revisión manual:", nombre)
	return nil
}

func escribirNuevo(nombre string, datos []byte) error {
	archivo, err := os.OpenFile(nombre, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = archivo.Write(datos)
	err = errors.Join(err, archivo.Close())
	if err != nil {
		os.Remove(nombre)
	}
	return err
}

// guardar escribe SS-<fecha>.json.gz y devuelve su ruta y el JSON (nil si fallo).
func guardar(datos map[string]any) (string, []byte) {
	b, err := json.Marshal(datos)
	if err != nil {
		fmt.Println(rojo + "no se pudo crear el JSON: " + err.Error() + normal)
		return "", nil
	}
	var gz bytes.Buffer
	w, _ := gzip.NewWriterLevel(&gz, gzip.BestSpeed)
	w.Write(b)
	w.Close()
	nombre := "SS-" + inicioSS.Format("2006-01-02_150405") + ".json.gz"
	nombre = salida(nombre)
	err = escribirNuevo(nombre, gz.Bytes())
	if err != nil {
		fmt.Println(rojo + "no se pudo guardar: " + err.Error() + normal)
		return "", nil
	}
	abs, _ := filepath.Abs(nombre)
	suma := sha256.Sum256(gz.Bytes())
	fmt.Printf("\nGuardado %s · %.1f MB (%.1f MB sin comprimir) · sha256 %s\n",
		abs, float64(gz.Len())/1e6, float64(len(b))/1e6, hex.EncodeToString(suma[:]))
	return abs, b
}

func hora(t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	return t.Local().Format("15:04:05")
}

// antes describe t respecto al inicio de la SS: "12 min antes del inicio".
func antes(t time.Time) string {
	d := inicioSS.Sub(t)
	switch {
	case d < 0:
		return "despues del inicio"
	case d < time.Hour:
		return fmt.Sprintf("%d min antes del inicio", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h antes del inicio", int(d.Hours()))
	}
	return fmt.Sprintf("%d dias antes del inicio", int(d.Hours()/24))
}
