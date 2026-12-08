<#
.SYNOPSIS
    Relay installer for Windows.

.DESCRIPTION
    Downloads the prebuilt Relay archive for Windows, verifies it against the
    release checksums when possible, installs relay.exe and adds the install
    directory to the current user's PATH.

.PARAMETER Version
    Release tag to install. The default is v0.4. Use "latest" for the newest
    published release.

.PARAMETER InstallDir
    Destination directory. The default is %LOCALAPPDATA%\Programs\relay.

.PARAMETER NoPath
    Do not add the install directory to the user PATH.

.EXAMPLE
    .\install.ps1

.EXAMPLE
    .\install.ps1 -Version v0.4 -InstallDir "$env:LOCALAPPDATA\Programs\relay"

.EXAMPLE
    powershell -NoProfile -ExecutionPolicy Bypass -Command "irm https://github.com/badlinuxuser/relay/releases/download/v0.4/relay-install.ps1 | iex"
#>
[CmdletBinding()]
param(
    [string]$Version = "v0.4",
    [string]$InstallDir = "",
    [switch]$NoPath
)

$ErrorActionPreference = "Stop"

$Repo = "badlinuxuser/relay"

function Write-Step([string]$Message) {
    Write-Host $Message -ForegroundColor Cyan
}

function Write-Ok([string]$Message) {
    Write-Host $Message -ForegroundColor Green
}

function Fail([string]$Message) {
    throw "relay installer: $Message"
}

if ($Version -ne "latest" -and -not $Version.StartsWith("v")) {
    $Version = "v$Version"
}

# GitHub requires TLS 1.2 on older Windows PowerShell versions.
try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
} catch {
    # Newer runtimes already negotiate TLS correctly.
}

$arch = ""
try {
    $arch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
} catch {
    $arch = $env:PROCESSOR_ARCHITECTURE
}
switch ($arch) {
    "X64"     { $arch = "amd64" }
    "AMD64"   { $arch = "amd64" }
    "Arm64"   { $arch = "arm64" }
    "ARM64"   { $arch = "arm64" }
    default   { Fail "unsupported CPU architecture: $arch" }
}
if ($arch -ne "amd64") {
    Fail "this release provides a Windows amd64 build only (detected: $arch)"
}

if ([string]::IsNullOrWhiteSpace($InstallDir)) {
    $localAppData = $env:LOCALAPPDATA
    if ([string]::IsNullOrWhiteSpace($localAppData)) {
        $localAppData = Join-Path $env:USERPROFILE "AppData\Local"
    }
    $InstallDir = Join-Path $localAppData "Programs\relay"
}
$InstallDir = [System.IO.Path]::GetFullPath($InstallDir)

$headers = @{
    "User-Agent" = "relay-installer"
    "Accept"     = "application/vnd.github+json"
}

if ($Version -eq "latest") {
    $apiUrl = "https://api.github.com/repos/$Repo/releases/latest"
} else {
    $apiUrl = "https://api.github.com/repos/$Repo/releases/tags/$Version"
}

Write-Step "Fetching Relay release information ($Version)..."
try {
    $release = Invoke-RestMethod -Uri $apiUrl -Headers $headers -UseBasicParsing
} catch {
    Fail "could not fetch release information from $apiUrl`n$($_.Exception.Message)"
}

$asset = $release.assets | Where-Object { $_.name -match "windows-amd64\.zip$" } | Select-Object -First 1
if ($null -eq $asset) {
    Fail "no Windows amd64 archive found in release $Version"
}

$checksumsAsset = $release.assets | Where-Object { $_.name -eq "checksums.txt" } | Select-Object -First 1

$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("relay-install-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null

try {
    $zipPath = Join-Path $tmpDir $asset.name
    Write-Step "Downloading $($asset.name)..."
    Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $zipPath -UseBasicParsing

    if ($null -ne $checksumsAsset) {
        Write-Step "Verifying checksum..."
        $checksumsPath = Join-Path $tmpDir "checksums.txt"
        Invoke-WebRequest -Uri $checksumsAsset.browser_download_url -OutFile $checksumsPath -UseBasicParsing
        $line = Get-Content -Path $checksumsPath | Where-Object { $_ -match ("[ \t]" + [regex]::Escape($asset.name) + "$") } | Select-Object -First 1
        if ($null -ne $line) {
            $expected = ($line -split "\s+")[0].ToLowerInvariant()
            $actual = (Get-FileHash -Path $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
            if ($expected -ne $actual) {
                Fail "checksum verification failed for $($asset.name)"
            }
        }
    }

    $extractDir = Join-Path $tmpDir "extract"
    Expand-Archive -Path $zipPath -DestinationPath $extractDir -Force
    $exe = Get-ChildItem -Path $extractDir -Recurse -Filter "relay.exe" -File | Select-Object -First 1
    if ($null -eq $exe) {
        Fail "the archive does not contain relay.exe"
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    $target = Join-Path $InstallDir "relay.exe"
    $staged = Join-Path $InstallDir "relay.exe.new"
    Copy-Item -Path $exe.FullName -Destination $staged -Force
    try {
        Move-Item -Path $staged -Destination $target -Force
    } catch {
        Remove-Item -Path $staged -Force -ErrorAction SilentlyContinue
        Fail "could not replace $target (is Relay still running?)`n$($_.Exception.Message)"
    }
    Write-Ok "Installed: $target"

    if (-not $NoPath) {
        $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
        if ($null -eq $userPath) {
            $userPath = ""
        }
        $parts = @($userPath -split ";" | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
        if ($parts -notcontains $InstallDir) {
            $newPath = (($parts + $InstallDir) -join ";")
            [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
            Write-Ok "Added to the user PATH: $InstallDir"
        } else {
            Write-Ok "Directory is already in the user PATH: $InstallDir"
        }
    }

    $installedVersion = & $target version 2>$null
    if ($LASTEXITCODE -eq 0 -and $installedVersion) {
        Write-Host $installedVersion
    }

    Write-Host ""
    Write-Ok "Relay is ready. Open a new terminal and run: relay"
} finally {
    Remove-Item -Path $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
}
