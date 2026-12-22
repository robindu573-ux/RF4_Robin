# Compile rf4ctl.exe. Utilise le Go du PC s'il convient, sinon une copie portable
# rangée dans local\go (rien n'est installé dans Windows).
# Compatible Windows PowerShell 5.1.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'   # sinon les téléchargements sont très lents

$root   = Split-Path -Parent $PSScriptRoot
$local  = Join-Path $root 'local'
$server = Join-Path $root 'serveur'
$exe    = Join-Path (Join-Path $local 'bin') 'rf4ctl.exe'

# Chaîne Go officielle, servie par le dépôt de modules de Go. L'empreinte a été
# recoupée avec le registre public sum.golang.org.
$goName = 'toolchain@v0.0.1-go1.27.5.windows-amd64'
$goUrl  = 'https://proxy.golang.org/golang.org/toolchain/@v/v0.0.1-go1.27.5.windows-amd64.zip'
$goHash = '3c723b5608c6d2b010c6630aa84da3471880731447dc122892e004897e0f01f6'
$goMin  = [version]'1.27.3'

function Get-GoCommand {
    $found = Get-Command go -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($found) {
        $text = (& $found.Source env GOVERSION) 2>$null
        if ("$text" -match '^go(\d+\.\d+(\.\d+)?)' -and [version]$Matches[1] -ge $goMin) { return $found.Source }
    }
    $base = Join-Path $local 'go'
    $portable = Join-Path $base "golang.org\$goName\bin\go.exe"
    if (Test-Path -LiteralPath $portable) { return $portable }

    if (-not [Environment]::Is64BitOperatingSystem) { throw 'Windows 64 bits est nécessaire.' }
    Write-Host 'Téléchargement de Go 1.27.5 (77 Mo, une seule fois)...'
    New-Item -ItemType Directory -Force -Path $local | Out-Null
    $zip = Join-Path $local 'go.zip'
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
    Invoke-WebRequest -UseBasicParsing -Uri $goUrl -OutFile $zip
    $hash = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash
    if ($hash -ne $goHash) {
        Remove-Item -LiteralPath $zip
        throw 'Le fichier Go téléchargé n''a pas la bonne empreinte ; il a été supprimé. Réessayez.'
    }
    Write-Host 'Extraction (une à deux minutes)...'
    # Extraction à côté puis renommage : une extraction interrompue ne passe pas
    # pour une installation complète.
    $tmp = Join-Path $local 'go.tmp'
    if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp -Recurse -Force }
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [IO.Compression.ZipFile]::ExtractToDirectory($zip, $tmp)
    if (Test-Path -LiteralPath $base) { Remove-Item -LiteralPath $base -Recurse -Force }
    Move-Item -LiteralPath $tmp -Destination $base
    Remove-Item -LiteralPath $zip
    return $portable
}

$go = Get-GoCommand
Write-Host 'Compilation du serveur (quelques minutes la première fois)...'
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $exe) | Out-Null
$env:CGO_ENABLED = '0'
$env:GOTOOLCHAIN = 'local'
$env:GOFLAGS = '-mod=readonly'
Push-Location $server
try {
    & $go build -trimpath -o $exe ./cmd/rf4ctl
    if ($LASTEXITCODE -ne 0) { throw 'La compilation a échoué (voir les messages ci-dessus).' }
} finally { Pop-Location }
Write-Host 'Compilation terminée.'
