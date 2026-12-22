<#
.SYNOPSIS
  Builds the Windows (amd64) package of Obelisk for internal testing.

.DESCRIPTION
  Builds obelisk.exe with the version stamped in, and puts it in a zip with the
  start shortcut, the README, the licence, the restore runbook and the test
  checklist. Everything is written under dist\ in the repository. Nothing is
  downloaded or installed, and no tracked file is left changed.

  The version is -Version, or what "git describe --tags --always --dirty" says.
  "+<short commit>" is added when the commit is not already in it, and "-dirty"
  when the working tree has uncommitted changes. A dirty tree is refused unless
  -AllowDirty is given.

  Like the release workflow, the build embeds the source of HEAD as the escrow
  tarball. The committed placeholder is put back afterwards, byte for byte.

.PARAMETER Version
  The version to stamp. Letters, digits and . _ + - only.

.PARAMETER AllowDirty
  Build even though the working tree has uncommitted changes. The version then
  ends in -dirty.

.PARAMETER PrintVersion
  Print the version that would be stamped and stop. Builds nothing.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File scripts\build-windows.ps1
#>
[CmdletBinding()]
param(
    [string]$Version = '',
    [switch]$AllowDirty,
    [switch]$PrintVersion
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 2.0

$script:Repo = Split-Path -Parent $PSScriptRoot

function Invoke-Git {
    param([Parameter(ValueFromRemainingArguments = $true)][string[]]$GitArgs)
    $out = & git -C $script:Repo @GitArgs
    if ($LASTEXITCODE -ne 0) {
        throw ('git ' + ($GitArgs -join ' ') + ' failed (exit ' + $LASTEXITCODE + ')')
    }
    return $out
}

# The version to stamp. Pure: the same inputs always give the same text.
function Get-StampedVersion {
    param([string]$Requested, [string]$Describe, [string]$ShortCommit, [bool]$Dirty)
    $v = $Requested
    if (-not $v) { $v = $Describe }
    $v = $v.Trim()
    if (-not $v) { throw 'No version: pass -Version, or build inside a git checkout.' }
    # "git describe --dirty" ends in -dirty; it is put back last, after the commit.
    if ($v.EndsWith('-dirty')) { $v = $v.Substring(0, $v.Length - 6) }
    if ($v -notmatch '^[A-Za-z0-9][A-Za-z0-9._+-]*$') {
        throw "The version '$v' may hold only letters, digits and . _ + - (it becomes part of a file name)."
    }
    if ($v.IndexOf($ShortCommit, [System.StringComparison]::OrdinalIgnoreCase) -lt 0) {
        $v = $v + '+' + $ShortCommit
    }
    if ($Dirty -and -not $v.EndsWith('-dirty')) { $v = $v + '-dirty' }
    return $v
}

if (-not (Get-Command git -ErrorAction SilentlyContinue)) { throw 'git is not on PATH.' }

$short = @(Invoke-Git rev-parse --short HEAD)[0].Trim()
$describe = @(Invoke-Git describe --tags --always --dirty)[0].Trim()
$changed = @(Invoke-Git status --porcelain)
$dirty = @($changed | Where-Object { $_ -ne '' }).Count -gt 0
if ($dirty -and -not $AllowDirty) {
    throw 'The working tree has uncommitted changes, or files that git does not ignore and does not track (the build compiles and embeds those too). Commit them, or pass -AllowDirty for a test build.'
}
$stamp = Get-StampedVersion -Requested $Version -Describe $describe -ShortCommit $short -Dirty $dirty

if ($PrintVersion) {
    Write-Output $stamp
    return
}

if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw 'go is not on PATH.' }

$dist = Join-Path $script:Repo 'dist'
$stageName = 'obelisk-windows-amd64'
$stage = Join-Path (Join-Path $dist 'stage') $stageName
$zipName = "obelisk-windows-amd64-$stamp.zip"
$zipPath = Join-Path $dist $zipName
$sumsPath = Join-Path $dist 'SHA-256SUMS.txt'

# The files that go in the zip: source in the repo -> name in the zip.
$payload = @(
    @{ From = 'README.md'; Name = 'README.md' },
    @{ From = 'LICENSE'; Name = 'LICENSE' },
    @{ From = 'docs\RESTORE_RUNBOOK.md'; Name = 'RESTORE_RUNBOOK.md' },
    @{ From = 'docs\INTERNAL-TEST.md'; Name = 'INTERNAL-TEST.md' },
    @{ From = 'scripts\windows\Start Obelisk.cmd'; Name = 'Start Obelisk.cmd' }
)
foreach ($p in $payload) {
    if (-not (Test-Path -LiteralPath (Join-Path $script:Repo $p.From) -PathType Leaf)) {
        throw ('Missing ' + $p.From + ' in the repository.')
    }
}

# A fresh staging folder. Only a folder this script made under dist\stage is cleared.
$stageParent = Join-Path $dist 'stage'
if (Test-Path -LiteralPath $stageParent) { Remove-Item -LiteralPath $stageParent -Recurse -Force }
New-Item -ItemType Directory -Path $stage -Force | Out-Null

# The escrow tarball is swapped in for the build and put back afterwards. If that
# file already has changes, it is not touched and the build is refused.
$escrowRel = 'escrow/obelisk-src.tar.gz'
$escrowFile = Join-Path $script:Repo 'escrow\obelisk-src.tar.gz'
if (@(Invoke-Git status --porcelain -- $escrowRel | Where-Object { $_ -ne '' }).Count -gt 0) {
    throw "$escrowRel already has changes. Commit them or put them back, then build again. If a build was interrupted, put the committed file back with: git checkout -- $escrowRel"
}
$escrowOriginal = [System.IO.File]::ReadAllBytes($escrowFile)

$saved = @{}
foreach ($n in 'CGO_ENABLED', 'GOOS', 'GOARCH', 'GOTOOLCHAIN') {
    $saved[$n] = [System.Environment]::GetEnvironmentVariable($n, 'Process')
}
try {
    Write-Output "Building Obelisk $stamp (windows/amd64)"
    Invoke-Git archive --format=tar.gz "--prefix=obelisk-$stamp/" "--output=$escrowFile" HEAD | Out-Null

    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:GOTOOLCHAIN = 'local'
    $ldflags = "-s -w -X main.appVersion=$stamp"
    Push-Location $script:Repo
    try {
        & go build -trimpath -ldflags $ldflags -o (Join-Path $stage 'obelisk.exe') .
        if ($LASTEXITCODE -ne 0) { throw "go build failed (exit $LASTEXITCODE)" }
    } finally {
        Pop-Location
    }
} finally {
    [System.IO.File]::WriteAllBytes($escrowFile, $escrowOriginal)
    foreach ($n in $saved.Keys) {
        [System.Environment]::SetEnvironmentVariable($n, $saved[$n], 'Process')
    }
}
if (@(Invoke-Git status --porcelain -- $escrowRel | Where-Object { $_ -ne '' }).Count -gt 0) {
    Write-Warning "$escrowRel differs from the committed file after the build."
}

foreach ($p in $payload) {
    Copy-Item -LiteralPath (Join-Path $script:Repo $p.From) -Destination (Join-Path $stage $p.Name)
}

# The zip: the files at its top level, like the release zips.
if (Test-Path -LiteralPath $zipPath) { Remove-Item -LiteralPath $zipPath -Force }
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem
$zip = [System.IO.Compression.ZipFile]::Open($zipPath, [System.IO.Compression.ZipArchiveMode]::Create)
try {
    foreach ($f in (Get-ChildItem -LiteralPath $stage -File | Sort-Object Name)) {
        [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile(
            $zip, $f.FullName, $f.Name, [System.IO.Compression.CompressionLevel]::Optimal) | Out-Null
    }
} finally {
    $zip.Dispose()
}

# sha256sum format: the hash, two spaces, the name.
$hash = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
$utf8 = New-Object System.Text.UTF8Encoding($false)
[System.IO.File]::WriteAllText($sumsPath, ($hash + '  ' + $zipName + "`n"), $utf8)

Write-Output ''
Write-Output "Version:  $stamp"
Write-Output "Zip:      $zipPath"
Write-Output "SHA-256:  $hash"
Write-Output "Sums:     $sumsPath"
