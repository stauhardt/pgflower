# ──────────────────────────────────────────────────────────────────────────────
# pgflower — Windows installer (PowerShell)
#
# Downloads the prebuilt binary from GitHub Releases (you do NOT need Go).
# If you run it inside a clone of the repo and the download fails, it builds
# from source.
#
# Usage (one-liner):
#   irm https://raw.githubusercontent.com/stauhardt/pgflower/main/install.ps1 | iex
#
# Local usage:
#   .\install.ps1
#   $env:PGFLOWER_INSTALL_DIR = "C:\Tools"; .\install.ps1
# ──────────────────────────────────────────────────────────────────────────────
[CmdletBinding()]
param([string]$InstallDir = $env:PGFLOWER_INSTALL_DIR)

$ErrorActionPreference = "Stop"
$Repo = "stauhardt/pgflower"
$ToolName = "pgflower"
if (-not $InstallDir) { $InstallDir = Join-Path $env:LOCALAPPDATA "pgflower" }

Write-Host ""
Write-Host "🐘  Installing pgflower (Windows)..."

# ── detect architecture ───────────────────────────────────────────────────────
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
$asset = "$ToolName-windows-$arch.exe"
$url = "https://github.com/$Repo/releases/latest/download/$asset"

New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
$dest = Join-Path $InstallDir "$ToolName.exe"

# ── download prebuilt binary + checksums.txt, verify SHA256 ──────────────────
$ReleaseBase = "https://github.com/$Repo/releases/latest/download"
$ChecksumsUrl = "$ReleaseBase/checksums.txt"
$TmpBin = Join-Path $env:TEMP "pgflower-install.exe"
$TmpChecksums = Join-Path $env:TEMP "pgflower-checksums.txt"

$downloaded = $false
$downloadError = $null
try {
    Invoke-WebRequest -Uri $url -OutFile $TmpBin -UseBasicParsing
    try {
        Invoke-WebRequest -Uri $ChecksumsUrl -OutFile $TmpChecksums -UseBasicParsing
    } catch { $ChecksumsUrl = $null } # release may exist without checksums yet
    $line = if ($ChecksumsUrl) { Select-String -Path $TmpChecksums -Pattern "  $asset$" | Select-Object -First 1 } else { $null }
    if ($line) {
        $expected = ($line -split '\s+')[0].ToLower()
        $actual = (Get-FileHash -Algorithm SHA256 -Path $TmpBin).Hash.ToLower()
        if ($actual -eq $expected) {
            Write-Host "✅  SHA256 verified" -ForegroundColor Green
            Move-Item -Path $TmpBin -Destination $dest -Force
            $downloaded = $true
            Write-Host ("✅  Downloaded and installed → " + $dest) -ForegroundColor Green
        } else {
            Write-Host "❌  SHA256 mismatch (expected $expected, got $actual)." -ForegroundColor Red
            Write-Host "    The download may be compromised. See: $ReleaseBase"
            Remove-Item -Path $TmpBin -ErrorAction SilentlyContinue
            exit 1
        }
    } elseif ($ChecksumsUrl) {
        Write-Host "⚠️  checksums.txt does not include $asset — installing without verification." -ForegroundColor Yellow
        Move-Item -Path $TmpBin -Destination $dest -Force
        $downloaded = $true
        Write-Host ("✅  Downloaded and installed → " + $dest) -ForegroundColor Green
    } else {
        Write-Host "⚠️  No checksums.txt in the release — installing without verification." -ForegroundColor Yellow
        Move-Item -Path $TmpBin -Destination $dest -Force
        $downloaded = $true
        Write-Host ("✅  Downloaded and installed → " + $dest) -ForegroundColor Green
    }
} catch {
    $downloadError = $_
    Write-Host ("⚠️   Could not download (" + $url + "): " + $_.Exception.Message) -ForegroundColor Yellow
    Remove-Item -Path $TmpBin -ErrorAction SilentlyContinue
}

# ── fallback: build from source if Go is available and we're in a clone ───────
if (-not $downloaded) {
    $go = Get-Command go -ErrorAction SilentlyContinue
    if ($go -and $PSScriptRoot -and (Test-Path (Join-Path $PSScriptRoot "go.mod"))) {
        Write-Host "🔨  Building from source (go build)..." -ForegroundColor Cyan
        Push-Location $PSScriptRoot
        try { go build -ldflags="-s -w" -o $dest . } finally { Pop-Location }
        Write-Host ("✅  Built and installed → " + $dest) -ForegroundColor Green
    } else {
        Write-Host "    To verify the binary, clone the repo and run:"
        Write-Host "      Get-FileHash dist\pgflower-windows-amd64.exe -Algorithm SHA256"
        Write-Host "    and compare with https://github.com/$Repo/releases/latest/download/checksums.txt"
        Write-Host "    Or install Go and retry the installer."
        exit 1
    }
}

# ── runtime deps (warning only) ───────────────────────────────────────────────
$missing = @()
foreach ($dep in @("psql", "pg_dump", "pg_restore", "ssh")) {
    if (-not (Get-Command $dep -ErrorAction SilentlyContinue)) { $missing += $dep }
}
if ($missing.Count -gt 0) {
    Write-Host ("⚠️   Missing runtime tools: " + ($missing -join ", ")) -ForegroundColor Yellow
    Write-Host "    PostgreSQL client: https://www.postgresql.org/download/windows/"
    Write-Host "    OpenSSH client:    Add-WindowsCapability -Online -Name OpenSSH.Client~~~~0.0.1.0"
}

# ── PATH ──────────────────────────────────────────────────────────────────────────
$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($userPath -notlike "*$InstallDir*") {
    Write-Host ""
    Write-Host "⚠️  $InstallDir is not in your PATH (user). To add it:" -ForegroundColor Yellow
    Write-Host "      [Environment]::SetEnvironmentVariable('Path',`"$InstallDir;`" + [Environment]::GetEnvironmentVariable('Path','User'),'User')"
    Write-Host "    Then open a NEW PowerShell window."
}

Write-Host ""
Write-Host "🚀  Done. Run:  pgflower      (help: pgflower --help)" -ForegroundColor Green
