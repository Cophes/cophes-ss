# Minecraft SS: sondeo de fuentes. Guarda conteos, tamanos, tiempos y disponibilidad. Como administrador:
#   powershell -NoProfile -ExecutionPolicy Bypass -File sondeo.ps1
# Salida: ..\resultados\sondeo-<fecha>.json y .log
#Requires -Version 5.1
$ErrorActionPreference = 'Stop'
$inicio = Get-Date
$dirOut = Join-Path $PSScriptRoot '..\resultados'
New-Item -ItemType Directory -Force $dirOut | Out-Null
$base = Join-Path $dirOut ('sondeo-{0:yyyy-MM-dd_HHmm}' -f $inicio)
Start-Transcript "$base.log" | Out-Null

$res = [ordered]@{}
function Sondea([string]$nombre, [scriptblock]$bloque) {
    $sw = [Diagnostics.Stopwatch]::StartNew()
    $r = [ordered]@{}
    try {
        $d = & $bloque
        foreach ($k in $d.Keys) { $r[$k] = $d[$k] }
        $r.ok = $true
    } catch { $r.ok = $false; $r.error = $_.Exception.Message }
    $r.ms = $sw.ElapsedMilliseconds
    $res[$nombre] = $r
    $estado = if ($r.ok) { 'ok' } else { "ERROR: $($r.error)" }
    Write-Host ('{0,-12} {1,7} ms  {2}' -f $nombre, $r.ms, $estado)
}
function Fecha($d) { if ($d) { ([datetime]$d).ToString('s') } }

Add-Type @'
using System; using System.Collections.Generic; using System.Runtime.InteropServices;
public static class SsWin {
    delegate bool EnumProc(IntPtr h, IntPtr l);
    [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc f, IntPtr l);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll")] static extern bool GetWindowDisplayAffinity(IntPtr h, out uint a);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
    [DllImport("user32.dll")] public static extern int GetSystemMetrics(int i);
    [DllImport("kernel32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    static extern IntPtr CreateFile(string n, uint acc, uint share, IntPtr sa, uint disp, uint flags, IntPtr t);
    [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr h);
    // Devuelve {afinidad, pid} de cada ventana visible.
    public static List<uint[]> Ventanas() {
        var r = new List<uint[]>();
        EnumWindows((h, l) => {
            uint a, pid;
            if (IsWindowVisible(h) && GetWindowDisplayAffinity(h, out a)) {
                GetWindowThreadProcessId(h, out pid);
                r.Add(new uint[] { a, pid });
            }
            return true;
        }, IntPtr.Zero);
        return r;
    }
    // Abre solo para lectura, compartido; 0 = se pudo, si no el codigo de error de Windows.
    public static int Abrir(string n) {
        IntPtr h = CreateFile(n, 0x80000000, 7, IntPtr.Zero, 3, 0, IntPtr.Zero);
        if (h == new IntPtr(-1)) return Marshal.GetLastWin32Error();
        CloseHandle(h); return 0;
    }
}
'@

$esAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
$os = Get-CimInstance Win32_OperatingSystem
$arranque = $os.LastBootUpTime

Sondea 'sistema' {
    $cv = Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion'
    [ordered]@{ producto = $os.Caption; version = $cv.DisplayVersion; compilacion = "$($cv.CurrentBuild).$($cv.UBR)"
        arranque = Fecha $arranque; admin = $esAdmin; idioma = (Get-Culture).Name; powershell = "$($PSVersionTable.PSVersion)" }
}

# 1. Lo que desaparece primero
Sondea 'procesos' {
    $p = Get-Process
    [ordered]@{ conteo = $p.Count; javaw = @($p | Where-Object Name -eq 'javaw').Count }
}

Sondea 'javaw' {
    $js = @(Get-CimInstance Win32_Process -Filter "Name='javaw.exe'")
    $lista = foreach ($j in $js) {
        $p = Get-Process -Id $j.ProcessId
        $sw = [Diagnostics.Stopwatch]::StartNew()
        $m = @($p.Modules)
        $bytes = ($m | ForEach-Object { if (Test-Path -LiteralPath $_.FileName) { (Get-Item -LiteralPath $_.FileName).Length } } | Measure-Object -Sum).Sum
        $cl = "$($j.CommandLine)"
        [ordered]@{ modulos = $m.Count; modulos_bytes = $bytes; modulos_ms = $sw.ElapsedMilliseconds
            memoria_privada = $p.PrivateMemorySize64; inicio = Fecha $p.StartTime; linea_comandos_largo = $cl.Length
            javaagent = $cl -match '-javaagent'; bootclasspath = $cl -match '-Xbootclasspath' }
    }
    [ordered]@{ conteo = $js.Count; procesos = @($lista); nota = 'textos en memoria: se miden en el recolector Go (seccion 5)' }
}

Sondea 'dns' { [ordered]@{ entradas = @(Get-DnsClientCache).Count } }

Sondea 'ventanas' {
    $v = [SsWin]::Ventanas()
    $excl = @($v | Where-Object { $_[0] -eq 0x11 })
    $mon = @($v | Where-Object { $_[0] -eq 1 })
    $nombres = @($excl + $mon | ForEach-Object { (Get-Process -Id $_[1] -ErrorAction SilentlyContinue).Name } | Sort-Object -Unique)
    [ordered]@{ visibles = $v.Count; excluidas_captura = $excl.Count; solo_monitor = $mon.Count
        procesos_con_afinidad = $nombres; monitores = [SsWin]::GetSystemMetrics(80) }
}

# 2. Servicios
Sondea 'servicios' {
    $s = [ordered]@{}
    $svc = Get-CimInstance Win32_Service -Filter "Name='PcaSvc' OR Name='DPS' OR Name='DiagTrack' OR Name='SysMain' OR Name='EventLog'"
    foreach ($x in $svc) {
        $p = if ($x.ProcessId) { Get-Process -Id $x.ProcessId -ErrorAction SilentlyContinue }
        $ini = if ($p) { $p.StartTime }
        $s[$x.Name] = [ordered]@{ estado = $x.State; inicio = $x.StartMode; proceso_inicio = Fecha $ini
            min_tras_arranque = if ($ini) { [math]::Round(($ini - $arranque).TotalMinutes, 1) } }
    }
    $bam = Get-CimInstance Win32_SystemDriver -Filter "Name='bam'"
    $s['bam'] = [ordered]@{ estado = $bam.State; inicio = $bam.StartMode; tipo = 'driver' }
    $s
}

# 3. Rastros borrados
Sondea 'papelera' {
    $d = @(Get-ChildItem 'C:\$Recycle.Bin' -Force -Directory)
    $items = 0; $ultima = $null
    foreach ($x in $d) {
        $items += @(Get-ChildItem -LiteralPath $x.FullName -Force -Filter '$I*' -ErrorAction SilentlyContinue).Count
        if (-not $ultima -or $x.LastWriteTime -gt $ultima) { $ultima = $x.LastWriteTime }
    }
    [ordered]@{ carpetas_sid = $d.Count; elementos = $items; ultima_modificacion = Fecha $ultima }
}

Sondea 'usn' {
    $q = (fsutil usn queryjournal C: | Out-String)
    if ($LASTEXITCODE) { throw "fsutil: $q" }
    $h = [regex]::Matches($q, '0x[0-9a-fA-F]+') | ForEach-Object { $_.Value }
    $sw = [Diagnostics.Stopwatch]::StartNew()
    $n = (fsutil usn readjournal C: csv | Measure-Object -Line).Lines
    [ordered]@{ id = $h[0]; creado = Fecha ([datetime]::FromFileTime([Convert]::ToInt64($h[0], 16)))
        primer_usn = [Convert]::ToInt64($h[1], 16); siguiente_usn = [Convert]::ToInt64($h[2], 16)
        tamano_max = [Convert]::ToInt64($h[5], 16); lineas_csv = $n; lectura_fsutil_ms = $sw.ElapsedMilliseconds }
}

Sondea 'eventos' {
    $r = [ordered]@{}
    foreach ($log in 'Security', 'System') {
        $l = Get-WinEvent -ListLog $log
        $viejo = Get-WinEvent -LogName $log -Oldest -MaxEvents 1
        $r[$log] = [ordered]@{ registros = $l.RecordCount; bytes = $l.FileSize; max_bytes = $l.MaximumSizeInBytes; mas_antiguo = Fecha $viejo.TimeCreated }
    }
    foreach ($e in @(@('Security', 1102), @('System', 104), @('System', 7036), @('System', 7040), @('Security', 4616))) {
        $k = "$($e[0])_$($e[1])"
        try {
            $ev = @(Get-WinEvent -FilterHashtable @{ LogName = $e[0]; Id = $e[1] } -MaxEvents 10000)
            $r[$k] = [ordered]@{ conteo = $ev.Count; ultimo = Fecha $ev[0].TimeCreated }
        } catch { $r[$k] = [ordered]@{ conteo = 0; nota = $_.Exception.Message } }
    }
    $r
}

# 4. Historial de ejecucion
Sondea 'prefetch' {
    $k = Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management\PrefetchParameters' -ErrorAction SilentlyContinue
    $pf = @(Get-ChildItem 'C:\Windows\Prefetch' -Filter '*.pf')
    $sw = [Diagnostics.Stopwatch]::StartNew()
    $mam = 0; $bytes = 0
    foreach ($f in $pf) {
        $b = [IO.File]::ReadAllBytes($f.FullName); $bytes += $b.Length
        if ($b.Length -ge 4 -and $b[0] -eq 0x4D -and $b[1] -eq 0x41 -and $b[2] -eq 0x4D) { $mam++ }
    }
    [ordered]@{ EnablePrefetcher = $k.EnablePrefetcher; archivos = $pf.Count; bytes = $bytes; comprimidos_mam = $mam
        javaw_pf = @($pf | Where-Object Name -like 'JAVAW.EXE-*').Count; lectura_ms = $sw.ElapsedMilliseconds }
}

Sondea 'bam' {
    $ruta = 'HKLM:\SYSTEM\CurrentControlSet\Services\bam\State\UserSettings'
    if (-not (Test-Path $ruta)) { $ruta = 'HKLM:\SYSTEM\CurrentControlSet\Services\bam\UserSettings' }
    $sids = @(Get-ChildItem $ruta)
    $n = 0
    foreach ($s in $sids) { $n += @($s.Property | Where-Object { $_ -notin 'Version', 'SequenceNumber' }).Count }
    [ordered]@{ ruta = $ruta; usuarios = $sids.Count; entradas = $n }
}

Sondea 'pca' {
    $d = 'C:\Windows\appcompat\pca'
    $f = [ordered]@{}
    foreach ($x in @(Get-ChildItem $d -File -ErrorAction SilentlyContinue)) {
        $f[$x.Name] = [ordered]@{ bytes = $x.Length; lineas = [IO.File]::ReadAllLines($x.FullName).Count; modificado = Fecha $x.LastWriteTime }
    }
    [ordered]@{ existe = Test-Path $d; archivos = $f }
}

Sondea 'amcache' {
    $p = 'C:\Windows\appcompat\Programs\Amcache.hve'
    $e = [SsWin]::Abrir($p)
    [ordered]@{ existe = Test-Path $p; bytes = (Get-Item $p -Force).Length
        abrir_directo = if ($e -eq 0) { 'ok' } else { "error $e" }
        abrir_volumen_crudo = if (($v = [SsWin]::Abrir('\\.\C:')) -eq 0) { 'ok' } else { "error $v" }
        instantaneas_vss = @(Get-CimInstance Win32_ShadowCopy -ErrorAction SilentlyContinue).Count }
}

# 5. Minecraft, AnyDesk y otros rastros
Sondea 'rutas' {
    $r = [ordered]@{}
    foreach ($p in '%APPDATA%\AnyDesk\ad.trace', '%ProgramData%\AnyDesk\ad_svc.trace', '%ProgramFiles%\AnyDesk', '%ProgramFiles(x86)%\AnyDesk',
        '%APPDATA%\.minecraft', '%APPDATA%\.minecraft\logs\latest.log', '%APPDATA%\.minecraft\mods', '%APPDATA%\.minecraft\versions',
        '%ProgramFiles(x86)%\Minecraft Launcher', 'C:\XboxGames\Minecraft Launcher', '%LOCALAPPDATA%\Packages\Microsoft.4297127D64EC6_8wekyb3d8bbwe',
        '%USERPROFILE%\.lunarclient', '%LOCALAPPDATA%\Programs\lunarclient', '%APPDATA%\.feather', '%LOCALAPPDATA%\Programs\feather-launcher',
        '%APPDATA%\Badlion Client', '%LOCALAPPDATA%\Programs\Badlion Client', '%APPDATA%\PrismLauncher', '%APPDATA%\ModrinthApp',
        '%APPDATA%\com.modrinth.theseus', '%USERPROFILE%\curseforge\minecraft\Instances') {
        $x = [Environment]::ExpandEnvironmentVariables($p)
        $r[$p] = if (Test-Path -LiteralPath $x -PathType Leaf) { (Get-Item -LiteralPath $x -Force).Length } else { Test-Path -LiteralPath $x }
    }
    [ordered]@{ existe_o_bytes = $r; jnativehook_temp = @(Get-ChildItem $env:TEMP -Filter 'JNativeHook*.dll' -Force -ErrorAction SilentlyContinue).Count }
}

# 6. Captura y maquina virtual
Sondea 'vm' {
    $cs = Get-CimInstance Win32_ComputerSystem
    $bios = Get-CimInstance Win32_BIOS
    $drv = @(Get-CimInstance Win32_SystemDriver | Where-Object Name -in 'VBoxGuest', 'VBoxMouse', 'VBoxSF', 'VBoxVideo', 'vmhgfs', 'vmci', 'vmmouse', 'vm3dmp', 'vioscsi', 'viostor', 'netkvm', 'balloon' | ForEach-Object Name)
    $oui = @{ '08-00-27' = 'VirtualBox'; '00-05-69' = 'VMware'; '00-0C-29' = 'VMware'; '00-50-56' = 'VMware'; '00-15-5D' = 'Hyper-V'; '52-54-00' = 'QEMU/KVM' }
    $macs = @(Get-NetAdapter -IncludeHidden -ErrorAction SilentlyContinue | ForEach-Object { $oui["$($_.MacAddress)".ToUpper() -replace '^(..-..-..).*', '$1'] } | Where-Object { $_ } | Sort-Object -Unique)
    [ordered]@{ fabricante = $cs.Manufacturer; modelo = $cs.Model; hipervisor = $cs.HypervisorPresent; bios = "$($bios.Manufacturer) $($bios.SMBIOSBIOSVersion)"
        drivers_vm = $drv; mac_vm = $macs; video = @(Get-CimInstance Win32_VideoController | ForEach-Object Name); usuario_sandbox = $env:USERNAME -eq 'WDAGUtilityAccount' }
}

Sondea 'defender' {
    $m = Get-MpComputerStatus
    [ordered]@{ servicio = $m.AMServiceEnabled; antivirus = $m.AntivirusEnabled; tiempo_real = $m.RealTimeProtectionEnabled
        proteccion_alteraciones = $m.IsTamperProtected; version_motor = $m.AMEngineVersion; firmas_dias = $m.AntivirusSignatureAge
        otros_antivirus = @(Get-CimInstance -Namespace root/SecurityCenter2 AntiVirusProduct -ErrorAction SilentlyContinue | ForEach-Object displayName) }
}

$res['total_ms'] = [int]((Get-Date) - $inicio).TotalMilliseconds
$res | ConvertTo-Json -Depth 6 | Set-Content -Encoding UTF8 "$base.json"
Write-Host "Guardado: $base.json"
Stop-Transcript | Out-Null
