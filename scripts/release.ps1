<#
.SYNOPSIS
  Builds every platform archive locally and publishes a GitHub release.

.DESCRIPTION
  .\scripts\release.ps1 v0.1.0            build + test + publish
  .\scripts\release.ps1 v0.1.0 -NoPublish build into .\dist only

  The release is created with your own `gh` login, so it is published under your
  account (not by a bot). The working tree must be clean and pushed.
#>
param(
    [Parameter(Mandatory = $true)][string]$Version,
    [switch]$NoPublish,
    [string]$Notes = ''
)

$ErrorActionPreference = 'Stop'
if ($Version -notmatch '^v\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$') { throw "Version must look like v1.2.3 (got '$Version')" }

$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$ver = $Version.TrimStart('v')
$repo = 'MarkDev82/limitly'

if (-not $NoPublish) {
    if (git status --porcelain) { throw 'Working tree is not clean: commit your changes first.' }
    git fetch origin main --quiet
    if ((git rev-parse HEAD) -ne (git rev-parse origin/main)) { throw 'HEAD is not pushed to origin/main: push first.' }
}

$dist = Join-Path $root 'dist'
if (Test-Path $dist) { Remove-Item -Recurse -Force $dist }
New-Item -ItemType Directory $dist | Out-Null

Write-Host 'Running tests...'
go test ./...
if ($LASTEXITCODE -ne 0) { throw 'tests failed' }

# Windows' tar stores every file as 0666 (binary not executable), so tarballs are
# written by a tiny Go helper built for this machine, outside dist\.
$tools = Join-Path ([IO.Path]::GetTempPath()) 'limitly-release-tools'
New-Item -ItemType Directory -Force $tools | Out-Null
$maketar = Join-Path $tools 'maketar.exe'
go build -o $maketar ./scripts/maketar
if ($LASTEXITCODE -ne 0) { throw 'could not build scripts/maketar' }

$targets = @(
    @('windows', 'amd64'), @('windows', 'arm64'),
    @('linux', 'amd64'), @('linux', 'arm64'),
    @('darwin', 'amd64'), @('darwin', 'arm64')
)
try {
    foreach ($t in $targets) {
        $os = $t[0]; $arch = $t[1]
        Write-Host "Building $os/$arch..."
        $stage = Join-Path $dist "stage_${os}_${arch}"
        New-Item -ItemType Directory $stage | Out-Null
        $exeName = 'limitly'
        if ($os -eq 'windows') { $exeName = 'limitly.exe' }
        $env:GOOS = $os; $env:GOARCH = $arch; $env:CGO_ENABLED = '0'
        go build -trimpath -ldflags "-s -w -X main.version=$Version" -o (Join-Path $stage $exeName) ./cmd/limitly
        if ($LASTEXITCODE -ne 0) { throw "build failed for $os/$arch" }
        Copy-Item LICENSE, README.md $stage
        $name = "limitly_${ver}_${os}_${arch}"
        if ($os -eq 'windows') {
            Compress-Archive -Path (Join-Path $stage '*') -DestinationPath (Join-Path $dist "$name.zip")
        } else {
            & $maketar (Join-Path $dist "$name.tar.gz") $exeName (Join-Path $stage $exeName) (Join-Path $stage 'LICENSE') (Join-Path $stage 'README.md')
            if ($LASTEXITCODE -ne 0) { throw "tar failed for $os/$arch" }
        }
        Remove-Item -Recurse -Force $stage
    }
}
finally {
    Remove-Item Env:\GOOS, Env:\GOARCH, Env:\CGO_ENABLED -ErrorAction SilentlyContinue
}

# checksums.txt: "<sha256>  <file>" with LF line endings (sha256sum compatible)
$lines = @()
foreach ($f in (Get-ChildItem $dist -File | Sort-Object Name)) {
    $lines += ('{0}  {1}' -f (Get-FileHash -LiteralPath $f.FullName -Algorithm SHA256).Hash.ToLower(), $f.Name)
}
[IO.File]::WriteAllText((Join-Path $dist 'checksums.txt'), (($lines -join "`n") + "`n"))
# package-manager files (npm, Scoop, winget) for this release: only written to dist\pkg, published by hand afterwards
go run ./scripts/pkgs $dist $ver
if ($LASTEXITCODE -ne 0) { throw 'scripts/pkgs failed' }
Write-Host ''
Get-ChildItem $dist -File | ForEach-Object { '{0,-46} {1,8:N1} MB' -f $_.Name, ($_.Length / 1MB) }

if ($NoPublish) { Write-Host "`nBuilt into $dist (not published)."; return }

if (-not $Notes) {
    $Notes = @"
**Install (Windows PowerShell):**

``````powershell
irm https://raw.githubusercontent.com/$repo/main/install.ps1 | iex
``````

Then open a new terminal and run ``limitly``. Archives for other platforms are attached; verify them with ``checksums.txt``.
"@
}
$assets = @(Get-ChildItem $dist -File | ForEach-Object { $_.FullName })
gh release create $Version @assets --repo $repo --target main --title "limitly $Version" --notes $Notes
if ($LASTEXITCODE -ne 0) { throw 'gh release create failed' }
Write-Host "`nPublished: https://github.com/$repo/releases/tag/$Version"
