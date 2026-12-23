package minecraftid

import "testing"

func TestIdentificar(t *testing.T) {
	tests := []struct {
		name string
		p    Proceso
		want Estado
	}{
		{"vanilla client", Proceso{LineaComandos: `"C:\Java\bin\javaw.exe" -Xmx2G -cp C:\game\libraries net.minecraft.client.main.Main --gameDir C:\Players\Tester\.minecraft`}, Confirmado},
		{"fabric client", Proceso{LineaComandos: `javaw.exe -cp C:\game\libraries net.fabricmc.loader.impl.launch.knot.KnotClient --gameDir C:\Players\Tester\.minecraft`}, Confirmado},
		{"forge client", Proceso{LineaComandos: `javaw.exe -cp C:\game\libraries cpw.mods.modlauncher.Launcher --launchTarget forgeclient --gameDir C:\Games\BlockWorld`}, Confirmado},
		{"legacy launcher with game directory", Proceso{LineaComandos: `javaw.exe -cp C:\game\libraries net.minecraft.launchwrapper.Launch --gameDir C:\Games\BlockWorld`}, Confirmado},
		{"launcher args with launcher parent", Proceso{LineaComandos: `javaw.exe -cp C:\game\libraries com.example.Bootstrap --gameDir C:\Instances\One --assetsDir C:\Assets`, ProcesoPadre: `C:\Apps\PrismLauncher.exe`}, Confirmado},
		{"known main without context", Proceso{LineaComandos: `javaw.exe -cp C:\game\libraries net.minecraft.launchwrapper.Launch`}, Ambiguo},
		{"game path and weak args", Proceso{LineaComandos: `javaw.exe -cp C:\Apps\tool.jar com.example.Tool --gameDir C:\Players\Tester\.minecraft`}, Ambiguo},
		{"ordinary Java class", Proceso{LineaComandos: `java.exe -cp C:\Apps\tool.jar com.example.Tool`}, NoMinecraft},
		{"ordinary Java jar", Proceso{LineaComandos: `java.exe -jar C:\Apps\tool.jar`}, NoMinecraft},
		{"empty command line", Proceso{}, Ambiguo},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Identificar(tt.p).Estado; got != tt.want {
				t.Fatalf("Identificar() = %v, quiero %v", got, tt.want)
			}
		})
	}
}

func TestArgumentosWindows(t *testing.T) {
	got := argumentosWindows(`"C:\Program Files\Java\bin\javaw.exe" -cp "C:\Games\Block World\libraries" net.minecraft.client.main.Main`)
	want := []string{`C:\Program Files\Java\bin\javaw.exe`, "-cp", `C:\Games\Block World\libraries`, "net.minecraft.client.main.Main"}
	if len(got) != len(want) {
		t.Fatalf("argumentos = %#v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("argumento %d = %q, quiero %q", i, got[i], want[i])
		}
	}
}

func TestIdentificarArgv(t *testing.T) {
	args := []string{
		"/usr/lib/jvm/java-21/bin/java", "-cp", "/home/fake/Prism Instances/one/libraries/*",
		"net.minecraft.client.main.Main", "--version", "1.21", "--gameDir", "/home/fake/Prism Instances/one/.minecraft",
		"--assetsDir", "/home/fake/.local/share/PrismLauncher/assets", "--assetIndex", "17",
	}
	if got := IdentificarArgv(Proceso{Ruta: args[0]}, args).Estado; got != Confirmado {
		t.Fatalf("IdentificarArgv(Prism) = %v, quiero %v", got, Confirmado)
	}

	args = []string{"/usr/lib/jvm/java-21/bin/java", "org.prismlauncher.EntryPoint", "--gameDir", "/home/fake/Prism Instances/one"}
	if got := IdentificarArgv(Proceso{Ruta: args[0]}, args).Estado; got != Confirmado {
		t.Fatalf("IdentificarArgv(Prism EntryPoint) = %v, quiero %v", got, Confirmado)
	}

	args = []string{"/usr/lib/jvm/java-21/bin/java", "org.prismlauncher.EntryPoint"}
	if got := IdentificarArgv(Proceso{Ruta: args[0]}, args).Estado; got != Ambiguo {
		t.Fatalf("IdentificarArgv(Prism sin contexto) = %v, quiero %v", got, Ambiguo)
	}
}
