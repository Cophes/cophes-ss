// Package minecraftid identifica procesos del cliente de Minecraft.
package minecraftid

import (
	"path/filepath"
	"strings"
)

type Estado uint8

const (
	NoMinecraft Estado = iota
	Confirmado
	Ambiguo
)

type Proceso struct {
	Ruta          string
	LineaComandos string
	ProcesoPadre  string
}

type Resultado struct {
	Estado Estado
	Motivo string
}

var lanzadores = map[string]bool{
	"minecraftlauncher.exe": true, "minecraft.exe": true, "prismlauncher.exe": true,
	"multimc.exe": true, "polymc.exe": true, "curseforge.exe": true,
	"modrinth.exe": true, "modrinthapp.exe": true, "feather.exe": true,
	"lunar.exe": true, "badlion.exe": true, "atlauncher.exe": true,
}

var mainMinecraft = map[string]bool{
	"net.minecraft.client.main.main":                  true,
	"net.fabricmc.loader.impl.launch.knot.knotclient": true,
	"net.fabricmc.loader.launch.knot.knotclient":      true,
	"org.quiltmc.loader.impl.launch.knot.knotclient":  true,
}

// Identificar: cliente por señales de lanzamiento y rutas.
func Identificar(p Proceso) Resultado {
	return identificar(p, argumentosWindows(p.LineaComandos))
}

// IdentificarArgv identifica un proceso a partir de sus argumentos separados.
func IdentificarArgv(p Proceso, argv []string) Resultado {
	return identificar(p, argv)
}

func identificar(p Proceso, args []string) Resultado {
	if len(args) == 0 {
		return Resultado{Ambiguo, "línea de comandos vacía"}
	}

	flags := mapaFlags(args)
	gameDir := valorFlag(args, "--gamedir")
	assetsDir := valorFlag(args, "--assetsdir")
	pathJuego := rutaJuego(p.Ruta) || rutaJuego(gameDir) || rutaJuego(assetsDir)
	parent := strings.ToLower(filepath.Base(strings.ReplaceAll(p.ProcesoPadre, `\`, "/")))
	parentLauncher := lanzadores[parent]
	main := mainClass(args)
	mainLower := strings.ToLower(main)

	if mainLower == "org.prismlauncher.entrypoint" && flags["--gamedir"] {
		return Resultado{Confirmado, "entrada de Prism con directorio de juego"}
	}

	if mainMinecraft[mainLower] {
		return Resultado{Confirmado, "clase principal del cliente"}
	}

	forgeTarget := flags["--launchtarget=forgeclient"] || flags["--launchtarget=forgeclientuserdev"] ||
		(flags["--launchtarget"] && (strings.EqualFold(valorFlag(args, "--launchtarget"), "forgeclient") ||
			strings.EqualFold(valorFlag(args, "--launchtarget"), "forgeclientuserdev")))
	if mainLower == "cpw.mods.modlauncher.launcher" && forgeTarget {
		return Resultado{Confirmado, "objetivo forgeclient"}
	}

	if mainLower == "net.minecraft.launchwrapper.launch" && (flags["--gamedir"] || pathJuego || parentLauncher) {
		return Resultado{Confirmado, "lanzador de cliente con contexto de juego"}
	}
	if strings.HasPrefix(mainLower, "net.minecraft.client.") && (flags["--gamedir"] || pathJuego) {
		return Resultado{Confirmado, "clase de cliente con contexto de juego"}
	}
	if flags["--gamedir"] && flags["--assetsdir"] && flags["--assetindex"] && flags["--version"] {
		return Resultado{Confirmado, "argumentos del lanzador oficial"}
	}
	if flags["--gamedir"] && (flags["--assetsdir"] || flags["--assetindex"]) && parentLauncher {
		return Resultado{Confirmado, "argumentos de juego con launcher como proceso padre"}
	}

	indicios := pathJuego || parentLauncher || flags["--gamedir"] || flags["--assetsdir"] || flags["--assetindex"] ||
		flags["--launchtarget=forgeclient"] || mainLower == "net.minecraft.launchwrapper.launch" ||
		mainLower == "cpw.mods.modlauncher.launcher" || mainLower == "org.prismlauncher.entrypoint" ||
		strings.HasPrefix(mainLower, "net.minecraft.")
	if indicios {
		return Resultado{Ambiguo, "hay indicios de juego, pero faltan argumentos de cliente suficientes"}
	}

	if main != "" || flags["-jar"] {
		return Resultado{NoMinecraft, "la clase principal o el jar no identifica Minecraft"}
	}
	return Resultado{Ambiguo, "no se pudo identificar la aplicación Java"}
}

// DirJuego: carpeta de juego indicada en una línea de comandos de Windows.
func DirJuego(linea string) string {
	return valorFlag(argumentosWindows(linea), "--gamedir")
}

func mapaFlags(args []string) map[string]bool {
	flags := make(map[string]bool)
	for i, arg := range args {
		arg = strings.ToLower(arg)
		if strings.HasPrefix(arg, "--") {
			if n := strings.IndexByte(arg, '='); n >= 0 {
				flags[arg] = true
				flags[arg[:n]] = true
			} else {
				flags[arg] = true
				if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
					flags[arg+"=<valor>"] = true
				}
			}
		} else if arg == "-jar" {
			flags[arg] = true
		}
	}
	return flags
}

func valorFlag(args []string, nombre string) string {
	for i, arg := range args {
		if n := strings.IndexByte(arg, '='); n >= 0 && strings.EqualFold(arg[:n], nombre) {
			return arg[n+1:]
		}
		if strings.EqualFold(arg, nombre) && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func mainClass(args []string) string {
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") || strings.ContainsAny(arg, `/\:`) || strings.HasSuffix(strings.ToLower(arg), ".jar") {
			continue
		}
		if strings.Count(arg, ".") >= 2 && !strings.ContainsAny(arg, "=;") {
			return arg
		}
	}
	return ""
}

func rutaJuego(r string) bool {
	r = strings.ToLower(strings.ReplaceAll(r, `\`, "/"))
	for _, parte := range strings.Split(r, "/") {
		switch parte {
		case ".minecraft", "minecraft", ".lunarclient", ".feather", ".badlion", ".prismlauncher",
			"multimc", "polymc", "curseforge", "modrinth", "atlauncher":
			return true
		}
	}
	return false
}

// argumentosWindows separa argumentos de Windows y respeta comillas y barras invertidas.
func argumentosWindows(s string) []string {
	var args []string
	for i := 0; i < len(s); {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i == len(s) {
			break
		}
		var b strings.Builder
		quoted := false
		for i < len(s) {
			if s[i] == '\\' {
				start := i
				for i < len(s) && s[i] == '\\' {
					i++
				}
				n := i - start
				if i < len(s) && s[i] == '"' {
					b.WriteString(strings.Repeat(`\`, n/2))
					if n%2 == 1 {
						b.WriteByte('"')
						i++
					} else if quoted && i+1 < len(s) && s[i+1] == '"' {
						b.WriteByte('"')
						i += 2
					} else {
						quoted = !quoted
						i++
					}
				} else {
					b.WriteString(strings.Repeat(`\`, n))
				}
				continue
			}
			if s[i] == '"' {
				if quoted && i+1 < len(s) && s[i+1] == '"' {
					b.WriteByte('"')
					i += 2
					continue
				}
				quoted = !quoted
				i++
				continue
			}
			if !quoted && (s[i] == ' ' || s[i] == '\t') {
				break
			}
			b.WriteByte(s[i])
			i++
		}
		args = append(args, b.String())
	}
	return args
}
