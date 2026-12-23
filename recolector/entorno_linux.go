package main

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var familiasSystemd = map[string]string{
	"kvm": "QEMU/KVM", "qemu": "QEMU/KVM", "vmware": "VMware", "oracle": "VirtualBox", "microsoft": "Hyper-V",
	"xen": "Xen", "bochs": "Bochs", "parallels": "Parallels", "bhyve": "Bhyve", "apple": "Apple Virtualization",
	"amazon": "servidor en la nube", "google": "servidor en la nube",
}

// entornoLinux revisa máquina virtual, grabadores y ventanas ocultas a la captura.
func entornoLinux(s *Seccion) error {
	dmi := func(n string) string {
		b, _ := os.ReadFile("/sys/class/dmi/id/" + n)
		return string(b)
	}
	fabricante, producto := dmi("sys_vendor"), dmi("product_name")
	familia, virt := familiaVM(fabricante, producto), ""
	if exe := programaSistema("systemd-detect-virt"); exe != "" {
		b, _ := exec.Command(exe, "--vm").Output()
		virt = strings.TrimSpace(string(b))
	}
	if familia == "" {
		familia = familiasSystemd[virt]
	}
	if fabricante+producto+virt == "" {
		s.Estado = "parcial"
		s.add("NC", "no se pudo consultar si el equipo es una máquina virtual")
	} else {
		describirVM(s, familia)
	}
	if cpu, _ := os.ReadFile("/proc/cpuinfo"); familia == "" && regexp.MustCompile(`(?m)^flags\s*:.*\bhypervisor\b`).Match(cpu) {
		s.add("", "el procesador indica un hipervisor sin identificar")
	}

	var nombres []string
	rutas, _ := filepath.Glob("/proc/[0-9]*")
	for _, r := range rutas {
		if !propio(r) {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(r, "comm"))
		nombres = append(nombres, strings.TrimSpace(string(b)))
	}
	describirProgramas(s, nombres)
	if _, err := os.Stat("/sys/module/v4l2loopback"); err == nil {
		s.add("", "cámara virtual disponible (v4l2loopback)")
	}
	reglasCaptura(s)
	if firma := os.Getenv("HYPRLAND_INSTANCE_SIGNATURE"); firma != "" {
		socket := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "hypr", filepath.Base(firma), ".socket.sock")
		limite := time.Now().Add(5 * time.Second)
		if err := ventanasHyprland(s, func(orden string) ([]byte, error) { return pedirHyprland(socket, orden, limite) }); err != nil {
			s.Estado = "parcial"
			s.add("NC", "ventanas de Hyprland: %v", err)
		}
	}
	return nil
}

// reglasCaptura busca reglas de ocultación en la configuración del compositor.
func reglasCaptura(s *Seccion) {
	config, err := os.UserConfigDir()
	if err != nil {
		return
	}
	for _, c := range []struct {
		nombre   string
		patrones []string
		regla    *regexp.Regexp
	}{
		{"Hyprland", []string{"hypr/*.conf", "hypr/*.lua", "hypr/*/*.conf", "hypr/*/*.lua"}, regexp.MustCompile(`(?m)^[^#\n]*\bno_?screen_?share\b`)},
		{"niri", []string{"niri/*.kdl", "niri/*/*.kdl"}, regexp.MustCompile(`(?m)^\s*block-out-from\b`)},
		{"KWin", []string{"kwinrulesrc"}, regexp.MustCompile(`(?mi)^excludefromcapture=true`)},
	} {
		var archivos []string
		for _, p := range c.patrones {
			m, _ := filepath.Glob(filepath.Join(config, p))
			archivos = append(archivos, m...)
		}
		if slices.ContainsFunc(archivos, func(r string) bool {
			f, err := abrirLocal(sinEnlaces(r), false)
			if err != nil {
				return false
			}
			defer f.Close()
			b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
			return c.regla.Match(b)
		}) {
			s.add("", "la configuración de %s tiene reglas que ocultan ventanas a la captura", c.nombre)
		}
	}
}

func pedirHyprland(socket, orden string, limite time.Time) ([]byte, error) {
	c, err := (&net.Dialer{Deadline: limite}).Dial("unix", socket)
	if err != nil {
		return nil, errors.New("sin acceso al compositor")
	}
	defer c.Close()
	c.SetDeadline(limite)
	if _, err := c.Write([]byte(orden)); err != nil {
		return nil, errors.New("sin respuesta del compositor")
	}
	return io.ReadAll(io.LimitReader(c, 4<<20))
}

var rePropiedad = regexp.MustCompile(`(?i)^(?:no_screen_share)?[\s:]*(true|false|1|0|unset)$`)

// ventanasHyprland señala las ventanas visibles excluidas de la captura.
func ventanasHyprland(s *Seccion, pedir func(string) ([]byte, error)) error {
	b, err := pedir("j/clients")
	if err != nil {
		return err
	}
	var ventanas []struct {
		Direccion string `json:"address"`
		Visible   bool   `json:"mapped"`
		Oculta    bool   `json:"hidden"`
		PID       int    `json:"pid"`
	}
	if json.Unmarshal(b, &ventanas) != nil {
		return errors.New("respuesta no reconocida")
	}
	ocultas, fallidas := 0, 0
	for _, v := range ventanas {
		if !v.Visible || v.Oculta {
			continue
		}
		var m []string
		valor, err := pedir("/getprop address:" + v.Direccion + " no_screen_share")
		if err == nil {
			m = rePropiedad.FindStringSubmatch(strings.TrimSpace(string(valor)))
		}
		if m == nil {
			fallidas++
			continue
		}
		if valor := strings.ToLower(m[1]); valor != "true" && valor != "1" {
			continue
		}
		ocultas++
		nombre := "Minecraft"
		if !slices.ContainsFunc(procesosLinux, func(p procesoJavaLinux) bool { return int(p.PID) == v.PID }) {
			nombre = nombreProceso(v.PID)
		}
		s.alerta("MEDIA", time.Time{}, nil, "Ventana de %s (PID %d) excluida de la captura", nombre, v.PID)
	}
	if fallidas > 0 {
		s.Estado = "parcial"
		s.add("NC", "%d ventanas de Hyprland sin consultar", fallidas)
	} else if ocultas == 0 {
		s.add("ok", "%d ventanas de Hyprland, ninguna excluida de la captura", len(ventanas))
	}
	return nil
}

func nombreProceso(pid int) string {
	dir := filepath.Join("/proc", strconv.Itoa(pid))
	if !propio(dir) {
		return "un programa"
	}
	b, err := os.ReadFile(filepath.Join(dir, "comm"))
	if err != nil {
		return "un programa"
	}
	return strings.TrimSpace(string(b))
}
