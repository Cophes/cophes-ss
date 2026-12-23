package main

import (
	"slices"
	"strings"
	"time"
)

// familiaVM reconoce una máquina virtual por el fabricante y el producto del equipo.
func familiaVM(fabricante, producto string) string {
	f, p := strings.ToLower(strings.TrimSpace(fabricante)), strings.ToLower(strings.TrimSpace(producto))
	switch {
	case strings.HasPrefix(f, "vmware") || strings.HasPrefix(p, "vmware"):
		return "VMware"
	case f == "innotek gmbh" || p == "virtualbox":
		return "VirtualBox"
	case f == "qemu" || p == "kvm":
		return "QEMU/KVM"
	case f == "microsoft corporation" && p == "virtual machine":
		return "Hyper-V"
	case strings.HasPrefix(f, "parallels"):
		return "Parallels"
	case f == "xen", f == "bochs", f == "bhyve":
		return strings.ToUpper(f[:1]) + f[1:]
	case f == "amazon ec2", p == "google compute engine", strings.HasPrefix(p, "openstack"):
		return "servidor en la nube"
	case strings.HasPrefix(p, "apple virtualization"):
		return "Apple Virtualization"
	}
	return ""
}

func describirVM(s *Seccion, familia string) {
	s.Datos = map[string]string{"maquina_virtual": familia}
	if familia == "" {
		s.add("ok", "sin máquina virtual reconocida")
		return
	}
	s.alerta("MEDIA", time.Time{}, nil, "La SS se ejecuta dentro de una máquina virtual (%s)", familia)
}

var programasEntorno = []struct{ prefijo, texto string }{
	{"qemu-system-", "máquina virtual abierta en este equipo (QEMU)"},
	{"vboxheadless", "máquina virtual abierta en este equipo (VirtualBox)"},
	{"virtualboxvm", "máquina virtual abierta en este equipo (VirtualBox)"},
	{"vmware-vmx", "máquina virtual abierta en este equipo (VMware)"},
	{"vmwp", "máquina virtual abierta en este equipo (Hyper-V)"},
	{"obs", "grabador abierto (OBS)"},
	{"obs64", "grabador abierto (OBS)"},
	{"streamlabs obs", "grabador abierto (Streamlabs)"},
	{"gpu-screen-reco", "grabador abierto (GPU Screen Recorder)"},
	{"wf-recorder", "grabador abierto (wf-recorder)"},
	{"simplescreenrec", "grabador abierto (SimpleScreenRecorder)"},
	{"kooha", "grabador abierto (Kooha)"},
	{"bdcam", "grabador abierto (Bandicam)"},
	{"medal", "grabador abierto (Medal)"},
}

// describirProgramas anota máquinas virtuales y grabadores abiertos.
func describirProgramas(s *Seccion, nombres []string) {
	var vistos []string
	for _, n := range nombres {
		n = strings.TrimSuffix(strings.ToLower(n), ".exe")
		for _, p := range programasEntorno {
			if (n == p.prefijo || len(p.prefijo) >= 11 && strings.HasPrefix(n, p.prefijo)) && !slices.Contains(vistos, p.texto) {
				vistos = append(vistos, p.texto)
			}
		}
	}
	slices.Sort(vistos)
	for _, t := range vistos {
		s.add("", "%s", t)
	}
}
