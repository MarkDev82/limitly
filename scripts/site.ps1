<#
.SYNOPSIS
  Makes the images of the website: the share images (og.png, og-es.png) and the iOS icon.

.DESCRIPTION
  .\scripts\site.ps1

  Asks sitegen for the small HTML pages of the images, photographs them with headless
  Microsoft Edge and writes site\og.png, site\og-es.png and site\apple-touch-icon.png.
  Needs Go and Edge. Run it when the look of the page or its headline changes, then commit
  the three files. (The pages and the frames themselves: go run ./scripts/sitegen.)
#>
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$edge = @("${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe", "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe") | Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $edge) { throw 'Microsoft Edge was not found' }

$tmp = Join-Path ([IO.Path]::GetTempPath()) ('limitly-site-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory $tmp | Out-Null
try {
    go run ./scripts/sitegen -image-pages $tmp
    if ($LASTEXITCODE -ne 0) { throw 'sitegen failed' }
    $shots = @(
        @{ Page = 'og.html'; Png = 'site\og.png'; W = 1200; H = 630 },
        @{ Page = 'og-es.html'; Png = 'site\og-es.png'; W = 1200; H = 630 },
        @{ Page = 'icon.html'; Png = 'site\apple-touch-icon.png'; W = 180; H = 180 }
    )
    foreach ($s in $shots) {
        $png = Join-Path $root $s.Png
        $page = Join-Path $tmp $s.Page
        & $edge --headless --disable-gpu --hide-scrollbars --force-device-scale-factor=1 `
            "--window-size=$($s.W),$($s.H)" "--screenshot=$png" ("file:///" + $page.Replace('\', '/')) 2>$null | Out-Null
        if (-not (Test-Path $png)) { throw "no screenshot for $($s.Page)" }
        Write-Host ('wrote {0} ({1}x{2})' -f $s.Png, $s.W, $s.H)
    }
}
finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
