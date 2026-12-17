# Prueba del recolector y resumen de Defender. Como administrador:
#   powershell -NoProfile -ExecutionPolicy Bypass -File probar.ps1 -Salida <carpeta>
param([Parameter(Mandatory)][string]$Salida)
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$exe = Join-Path $PSScriptRoot 'ss-recolector.exe'
New-Item -ItemType Directory -Force $Salida | Out-Null
Set-Location $Salida
$antes = @(Get-MpThreatDetection -ErrorAction SilentlyContinue).Count

& $exe
$codigo = $LASTEXITCODE

Start-MpScan -ScanType CustomScan -ScanPath $exe
$det = @(Get-MpThreatDetection -ErrorAction SilentlyContinue)
$amenazas = @($det | ForEach-Object { (Get-MpThreat -ThreatID $_.ThreatID -ErrorAction SilentlyContinue).ThreatName })
[ordered]@{
    fecha = (Get-Date).ToString('s'); exe_bytes = (Get-Item $exe).Length; exe_sha256 = (Get-FileHash $exe).Hash
    salida_codigo = $codigo; detecciones_antes = $antes; detecciones_despues = $det.Count
    nuevas = @($det | Where-Object { $_.Resources -match 'ss-recolector' } | ForEach-Object { "$($_.ThreatID) $($_.InitialDetectionTime)" })
    nombres_amenazas = $amenazas; exe_sigue_existiendo = Test-Path $exe
} | ConvertTo-Json | Set-Content -Encoding UTF8 (Join-Path $PSScriptRoot ('..\resultados\defender-{0}.json' -f (Get-Date -Format 'yyyy-MM-dd_HHmm')))
