<#
.SYNOPSIS
  Tests the updater end to end against a local fake GitHub, never the network.

.DESCRIPTION
  .\scripts\release.ps1 v0.5.0 -NoPublish
  .\scripts\test-update.ps1 -Dist dist

  Builds an old copy of the program into a temp folder, serves the dist folder as the
  "latest release" and checks that `limitly update` replaces it, and that a tampered
  archive is refused. The real install is untouched.
#>
param(
    [Parameter(Mandatory = $true)][string]$Dist,
    [string]$Tag = ''
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$Dist = (Resolve-Path $Dist).Path

$zip = Get-ChildItem $Dist -Filter 'limitly_*_windows_amd64.zip' | Select-Object -First 1
if (-not $zip) { throw "No windows_amd64 zip in $Dist (run release.ps1 -NoPublish first)" }
if (-not $Tag) { $Tag = 'v' + ($zip.Name -replace '^limitly_(.+)_windows_amd64\.zip$', '$1') }

$tmp = Join-Path ([IO.Path]::GetTempPath()) ('limitly-test-update-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory $tmp | Out-Null
$script:fail = 0
function Check($ok, $what) {
    if ($ok) { Write-Host "  ok   $what" } else { Write-Host "  FAIL $what"; $script:fail++ }
}

function Start-Fake($distDir, $name) {
    $out = Join-Path $tmp "$name.out"
    $p = Start-Process -FilePath $fake -ArgumentList @('-dist', $distDir, '-tag', $Tag) -RedirectStandardOutput $out -PassThru -WindowStyle Hidden
    $base = $null
    for ($i = 0; $i -lt 50 -and -not $base; $i++) {
        Start-Sleep -Milliseconds 100
        $m = Select-String -Path $out -Pattern 'listening (http://\S+)' -ErrorAction SilentlyContinue | Select-Object -First 1
        if ($m) { $base = $m.Matches[0].Groups[1].Value }
    }
    if (-not $base) { $p.Kill(); throw 'fake GitHub did not start' }
    return @{ Proc = $p; Base = $base }
}

$servers = @()
try {
    $app = Join-Path $tmp 'app'
    New-Item -ItemType Directory $app | Out-Null
    $exe = Join-Path $app 'limitly.exe'
    go build -trimpath -ldflags "-X main.version=v0.0.1" -o $exe ./cmd/limitly
    if ($LASTEXITCODE -ne 0) { throw 'build failed' }
    $fake = Join-Path $tmp 'fakegithub.exe'
    go build -o $fake ./scripts/fakegithub
    if ($LASTEXITCODE -ne 0) { throw 'could not build scripts/fakegithub' }

    $s1 = Start-Fake $Dist 'server1'
    $servers += $s1.Proc
    Write-Host "fake GitHub at $($s1.Base) serving $Tag"
    $env:LIMITLY_HOME = Join-Path $tmp 'home'
    $env:LIMITLY_UPDATE_BASE = $s1.Base
    Remove-Item Env:\LIMITLY_NO_UPDATE_CHECK -ErrorAction SilentlyContinue

    $ErrorActionPreference = 'Continue'
    $o = & $exe update --check 2>&1 | Out-String
    Check ($LASTEXITCODE -eq 10) "update --check exits 10 when newer ($($o.Trim()))"
    $o = & $exe update 2>&1 | Out-String
    Check ($LASTEXITCODE -eq 0) "update installs ($($o.Trim()))"
    $v = (& $exe --version 2>&1 | Out-String).Trim()
    Check ($v -like "*$($Tag.TrimStart('v'))*") "the replaced program reports $Tag (got '$v')"
    $o = & $exe update --check 2>&1 | Out-String
    Check ($LASTEXITCODE -eq 0) 'update --check is now up to date'
    $ErrorActionPreference = 'Stop'

    # a tampered archive must be refused and leave the program as it was
    $bad = Join-Path $tmp 'bad'
    New-Item -ItemType Directory $bad | Out-Null
    Copy-Item (Join-Path $Dist '*') $bad
    [IO.File]::AppendAllText((Join-Path $bad $zip.Name), 'tampered')
    $app2 = Join-Path $tmp 'app2'
    New-Item -ItemType Directory $app2 | Out-Null
    $exe2 = Join-Path $app2 'limitly.exe'
    go build -trimpath -ldflags "-X main.version=v0.0.1" -o $exe2 ./cmd/limitly
    if ($LASTEXITCODE -ne 0) { throw 'build failed' }
    $s2 = Start-Fake $bad 'server2'
    $servers += $s2.Proc
    $env:LIMITLY_UPDATE_BASE = $s2.Base
    $env:LIMITLY_HOME = Join-Path $tmp 'home2'
    $ErrorActionPreference = 'Continue'
    $o = & $exe2 update 2>&1 | Out-String
    $code = $LASTEXITCODE
    $v2 = (& $exe2 --version 2>&1 | Out-String).Trim()
    $ErrorActionPreference = 'Stop'
    Check ($code -ne 0) 'a tampered archive is refused'
    Check ($v2 -like '*0.0.1*') "the program is unchanged after a refused update (got '$v2')"
}
finally {
    foreach ($p in $servers) { if (-not $p.HasExited) { $p.Kill() } }
    Remove-Item Env:\LIMITLY_HOME, Env:\LIMITLY_UPDATE_BASE -ErrorAction SilentlyContinue
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
if ($script:fail) { Write-Host "`n$($script:fail) check(s) failed"; exit 1 }
Write-Host "`nall checks passed"
