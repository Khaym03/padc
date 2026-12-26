<#
.SYNOPSIS
    Builds the padc desktop app, with the CLI embedded, and its per-user NSIS installer.
.DESCRIPTION
    Run it after build-msi.ps1: it embeds the build\padc.exe produced there, so the app and the MSI
    carry exactly the same (and equally signed) CLI.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory)]
    [ValidatePattern('^v?\d+\.\d+\.\d+$')]
    [string]$Version,

    [string]$SignCertThumbprint,

    [string]$TimestampUrl = "http://timestamp.digicert.com"
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$Version       = $Version -replace '^v', ''
$RepoRoot      = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$BuildDir      = Join-Path $RepoRoot "build"
$AppDir        = Join-Path $RepoRoot "cmd\padc-desktop"
$CliExe        = Join-Path $BuildDir "padc.exe"
$AppExe        = Join-Path $BuildDir "padc-desktop-$Version-windows-amd64.exe"
$InstallerExe  = Join-Path $BuildDir "padc-desktop-$Version-windows-amd64-installer.exe"
$WebView2Setup = Join-Path $BuildDir "MicrosoftEdgeWebview2Setup.exe"

function Assert-Success {
    param([Parameter(Mandatory)][string]$What)
    if ($LASTEXITCODE -ne 0) { throw "$What failed with exit code $LASTEXITCODE." }
}

function Invoke-CodeSign {
    param([Parameter(Mandatory)][string]$FilePath)
    if ([string]::IsNullOrWhiteSpace($SignCertThumbprint)) { return }
    & signtool.exe sign /sha1 $SignCertThumbprint /fd SHA256 /tr $TimestampUrl /td SHA256 /d "padc" $FilePath
    Assert-Success "signtool"
}

if (-not (Test-Path $CliExe)) { throw "'$CliExe' was not found. Run scripts\build-msi.ps1 first." }

$MakeNsisCmd = Get-Command makensis -ErrorAction SilentlyContinue
$MakeNsis = if ($MakeNsisCmd) { $MakeNsisCmd.Source } else { "${env:ProgramFiles(x86)}\NSIS\makensis.exe" }
if (-not (Test-Path $MakeNsis)) { throw "NSIS was not found. Install it with: choco install nsis" }

Push-Location $RepoRoot
try {
    Write-Host "==> [1/4] Building the frontend..." -ForegroundColor Cyan
    Push-Location (Join-Path $AppDir "frontend")
    try {
        & npm ci
        Assert-Success "npm ci"
        & npm run build
        Assert-Success "npm run build"
    }
    finally { Pop-Location }

    Write-Host "==> [2/4] Embedding the CLI..." -ForegroundColor Cyan
    $EmbedDir = Join-Path $AppDir "embedded"
    New-Item -Path $EmbedDir -ItemType Directory -Force | Out-Null
    Copy-Item -Path $CliExe -Destination (Join-Path $EmbedDir "padc.exe") -Force

    Write-Host "==> [3/4] Compiling padc-desktop.exe (v$Version)..." -ForegroundColor Cyan
    & go-winres make --in winres\desktop.json --arch amd64 --out (Join-Path $AppDir "rsrc") --file-version "$Version.0" --product-version "$Version.0"
    Assert-Success "go-winres"
    $Commit = (& git rev-parse --short HEAD)
    $Date   = (& git show -s --format=%cI HEAD)
    $env:GOOS = "windows"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
    $Pkg = "github.com/Khaym03/padc/internal/version"
    & go build -trimpath -tags "production,embedcli" `
        -ldflags "-s -w -H windowsgui -X $Pkg.Version=v$Version -X $Pkg.Commit=$Commit -X $Pkg.Date=$Date" `
        -o $AppExe .\cmd\padc-desktop
    Assert-Success "go build"
    Invoke-CodeSign $AppExe

    Write-Host "==> [4/4] Building the installer..." -ForegroundColor Cyan
    Invoke-WebRequest -Uri "https://go.microsoft.com/fwlink/p/?LinkId=2124703" -OutFile $WebView2Setup
    if ($PSVersionTable.PSEdition -eq 'Desktop') {
        Import-Module (Join-Path $PSHOME "Modules\Microsoft.PowerShell.Security")
    }
    $sig = Get-AuthenticodeSignature $WebView2Setup
    if ($sig.Status -ne "Valid" -or -not $sig.SignerCertificate -or $sig.SignerCertificate.Subject -notmatch "O=Microsoft Corporation") {
        throw "The WebView2 installer that was downloaded is not signed by Microsoft."
    }
    & $MakeNsis /V2 "/DVERSION=$Version" "/DAPP_EXE=$AppExe" "/DWEBVIEW2_SETUP=$WebView2Setup" "/DOUTPUT=$InstallerExe" packaging\windows\desktop\installer.nsi
    Assert-Success "makensis"
    Invoke-CodeSign $InstallerExe
    Remove-Item $WebView2Setup

    Write-Host "App       : $AppExe" -ForegroundColor Green
    Write-Host "Installer : $InstallerExe" -ForegroundColor Green
}
finally {
    Remove-Item -Path (Join-Path $AppDir "*.syso") -Force -ErrorAction SilentlyContinue
    Pop-Location
}
