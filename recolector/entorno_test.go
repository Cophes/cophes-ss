package main

import "testing"

func TestFamiliaVM(t *testing.T) {
	for _, c := range []struct{ fabricante, producto, familia string }{
		{"QEMU\n", "Standard PC (Q35 + ICH9, 2009)\n", "QEMU/KVM"}, {"innotek GmbH", "VirtualBox", "VirtualBox"},
		{"VMware, Inc.", "VMware Virtual Platform", "VMware"}, {"Microsoft Corporation", "Virtual Machine", "Hyper-V"},
		{"Microsoft Corporation", "Surface Pro 9", ""}, {"ASUS", "System Product Name", ""}, {"", "", ""},
	} {
		if f := familiaVM(c.fabricante, c.producto); f != c.familia {
			t.Errorf("%s %s: %q", c.fabricante, c.producto, f)
		}
	}
	s := &Seccion{}
	describirProgramas(s, []string{"obs", "OBS64.exe", "obsidian", "qemu-system-x86", "bash"})
	if len(s.Hallazgos) != 2 {
		t.Fatalf("%+v", s.Hallazgos)
	}
}
