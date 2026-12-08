#!/usr/bin/env pwsh
# Build Relay from source (Windows PowerShell)
# Usage: ./build.ps1 [-Version <version>] [-OutputDir <path>]
# Example: ./build.ps1 -Version v0.5.0 -OutputDir ./dist

param(
    [string]$Version = "",
    [string]$OutputDir = "./dist"
)

$ErrorActionPreference = "Stop"

# Determine version
if (-not $Version) {
    try {
        $Version = git describe --tags --always --dirty 2>$null
    } catch {
        $Version = "dev"
    }
}

if ($Version -eq "dev") {
    try {
        $Version = "dev-$(git rev-parse --short HEAD)"
    } catch {
        $Version = "dev-unknown"
    }
}

Write-Host "Building Relay $Version..." -ForegroundColor Cyan

# Check for Go
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    Write-Error "Go is not installed. Please install Go 1.24+ from https://go.dev/dl/"
    exit 1
}

$GoVersion = (go version) -replace 'go version go([\d.]+).*', '$1'
$RequiredVersion = "1.24"
if ([version]$GoVersion -lt [version]$RequiredVersion) {
    Write-Warning "Go version $GoVersion detected, recommended $RequiredVersion+"
}

# Create temp directory for build
$BuildDir = [System.IO.Path]::Combine([System.IO.Path]::GetTempPath(), "relay-build-$(Get-Random)")
try {
    Write-Host "Cloning repository..." -ForegroundColor Cyan
    
    $RepoUrl = "https://github.com/badlinuxuser/relay.git"
    $Branch = if ($Version.StartsWith("v")) { $Version.Substring(1) } else { $Version }
    
    # Try to clone specific tag, fallback to main
    $CloneResult = git clone --depth 1 --branch $Branch $RepoUrl "$BuildDir/relay" 2>$null
    if (-not $CloneResult) {
        Write-Host "Tag $Version not found, cloning main branch..." -ForegroundColor Yellow
        git clone --depth 1 $RepoUrl "$BuildDir/relay" | Out-Null
    }
    
    Set-Location "$BuildDir/relay"
    
    # Determine actual version from git if not provided
    if ($Version -eq "dev") {
        try {
            $Version = git describe --tags --always --dirty 2>$null
        } catch {
            $Version = "dev-$(git rev-parse --short HEAD)"
        }
    }
    
    Write-Host "Building version: $Version" -ForegroundColor Cyan
    
    # Build
    $OutputPath = (Resolve-Path $OutputDir).Path
    New-Item -ItemType Directory -Force -Path $OutputPath | Out-Null
    
    go build -ldflags="-s -w -X relay/internal/proto.Version=$Version" -o "$OutputPath/relay.exe" ./cmd/relay
    
    Write-Host "Build complete: $OutputPath/relay.exe" -ForegroundColor Green
    Write-Host "Version: $(& "$OutputPath/relay.exe" version 2>$null)" -ForegroundColor Green
    
    Write-Host "Done! Run with: $OutputPath/relay.exe" -ForegroundColor Cyan
}
finally {
    # Cleanup
    if (Test-Path $BuildDir) {
        Remove-Item -Recurse -Force -Path $BuildDir -ErrorAction SilentlyContinue
    }
}