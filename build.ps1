# Builds romsmith.exe as a GUI app (no console window). No C compiler needed:
# Tk is used without CGO.
$ErrorActionPreference = 'Stop'
$env:CGO_ENABLED = '0'
go build -ldflags '-H windowsgui -s -w' -o romsmith.exe .
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Write-Host 'OK: romsmith.exe'
