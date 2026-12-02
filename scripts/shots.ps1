<#
.SYNOPSIS
  Regenerates the README screenshots from the built-in demo data (never real data).

.DESCRIPTION
  .\scripts\shots.ps1 v0.6.0

  Builds limitly with the given version label, draws each tab with `render --demo --color`,
  turns the ANSI frame into HTML (scripts\ansi2html.py) and photographs it with headless
  Microsoft Edge. Needs Python 3 and Edge. Writes docs\usage.png, settings.png, tokens.png
  and history.png.
#>
param([Parameter(Mandatory = $true)][string]$Version)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$python = $null
foreach ($c in @('py', 'python3', 'python')) {
    $cmd = Get-Command $c -ErrorAction SilentlyContinue
    if ($cmd -and $cmd.Source -notlike '*WindowsApps*') { $python = $cmd.Source; break }
}
if (-not $python) { throw 'Python 3 was not found' }
$edge = @("${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe", "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe") | Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $edge) { throw 'Microsoft Edge was not found' }

$tmp = Join-Path ([IO.Path]::GetTempPath()) ('limitly-shots-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory $tmp | Out-Null
try {
    $exe = Join-Path $tmp 'limitly.exe'
    go build -trimpath -ldflags "-X main.version=$Version" -o $exe ./cmd/limitly
    if ($LASTEXITCODE -ne 0) { throw 'build failed' }
    $env:LIMITLY_HOME = Join-Path $tmp 'home'
    [Console]::OutputEncoding = [Text.Encoding]::UTF8

    $shots = @(
        @{ Name = 'usage'; Args = @('110x34', 'usage') },
        @{ Name = 'settings'; Args = @('110x34', 'settings') },
        @{ Name = 'tokens'; Args = @('100x46', 'tokens') },
        @{ Name = 'history'; Args = @('100x44', 'history', '7d') }
    )
    foreach ($s in $shots) {
        $ansi = Join-Path $tmp ($s.Name + '.ansi')
        $html = Join-Path $tmp ($s.Name + '.html')
        $frame = & $exe render --demo @($s.Args) --color
        [IO.File]::WriteAllText($ansi, (($frame -join "`n") + "`n"), (New-Object Text.UTF8Encoding $false))
        $info = & $python -I (Join-Path $PSScriptRoot 'ansi2html.py') $ansi $html
        if ($info -notmatch 'wrote .+ (\d+) (\d+)$') { throw "unexpected converter output: $info" }
        $w = [int]$Matches[1]; $h = [int]$Matches[2]
        $png = Join-Path $root ('docs\' + $s.Name + '.png')
        & $edge --headless --disable-gpu --hide-scrollbars --force-device-scale-factor=2 `
            "--window-size=$w,$h" --default-background-color=00000000 "--screenshot=$png" ("file:///" + ($html -replace '\\', '/')) 2>$null | Out-Null
        if (-not (Test-Path $png)) { throw "no screenshot for $($s.Name)" }
        Write-Host ('wrote docs\{0}.png ({1}x{2})' -f $s.Name, $w, $h)
    }
}
finally {
    Remove-Item Env:\LIMITLY_HOME -ErrorAction SilentlyContinue
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
