# Exercises install.ps1 end to end against a local copy of the release (dist\), in a sandbox:
# temp install dir + a throw-away registry key instead of the real user PATH.
param([string]$Repo, [string]$PS = 'powershell.exe')
$ErrorActionPreference = 'Stop'
$dist = Join-Path $Repo 'dist'
$installer = Join-Path $Repo 'install.ps1'
$sandbox = Join-Path $env:TEMP ('lm-install-test-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
$target = Join-Path $sandbox 'bin'
$keyPath = 'Software\LimitlyTest\Environment'
New-Item -ItemType Directory -Force $sandbox | Out-Null

$fail = 0
function Check($name, $cond) { if ($cond) { "  PASS  $name" } else { "  FAIL  $name"; $script:fail++ } }

# throw-away "user environment" with a REG_EXPAND_SZ Path that must survive untouched
$k = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey($keyPath)
$k.SetValue('Path', '%USERPROFILE%\bin;C:\Foo', [Microsoft.Win32.RegistryValueKind]::ExpandString)
$k.Close()
function RawPath { $k = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey($keyPath); try { $k.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames) } finally { $k.Close() } }
function PathKind { $k = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey($keyPath); try { $k.GetValueKind('Path').ToString() } finally { $k.Close() } }

# local "GitHub": a static server on dist\
$port = 18765
$srv = Start-Process python -ArgumentList @('-I', '-m', 'http.server', "$port", '--bind', '127.0.0.1', '--directory', $dist) -PassThru -WindowStyle Hidden
Start-Sleep -Seconds 2

function RunInstaller($extraEnv) {
    $envs = @{ LIMITLY_VERSION = 'v0.0.0-test'; LIMITLY_BASE_URL = "http://127.0.0.1:$port"; LIMITLY_INSTALL_DIR = $target; LIMITLY_TEST_ENVKEY = $keyPath; LIMITLY_LEGACY_DIR = (Join-Path $sandbox 'no-legacy') }
    foreach ($e in $extraEnv.GetEnumerator()) { $envs[$e.Key] = $e.Value }
    $sb = ($envs.GetEnumerator() | ForEach-Object { "`$env:$($_.Key)='$($_.Value)'" }) -join '; '
    $out = & $PS -NoProfile -ExecutionPolicy Bypass -Command "$sb; & '$installer'" 2>&1
    return @{ Out = ($out -join "`n"); Code = $LASTEXITCODE }
}

try {
    "== 1. fresh install ($PS) =="
    $r = RunInstaller @{}
    $r.Out -split "`n" | ForEach-Object { "    | $_" }
    Check 'exit code 0' ($r.Code -eq 0)
    Check 'checksum verified' ($r.Out -match 'Checksum OK')
    Check 'exe installed' (Test-Path (Join-Path $target 'limitly.exe'))
    $v = & (Join-Path $target 'limitly.exe') --version
    Check "binary runs and reports version ($v)" ($v -match 'v0\.0\.0-test')
    $raw = RawPath
    Check 'PATH keeps the unexpanded %USERPROFILE% entry' ($raw -like '%USERPROFILE%\bin;C:\Foo;*')
    Check 'PATH still REG_EXPAND_SZ' ((PathKind) -eq 'ExpandString')
    Check 'PATH contains the install dir exactly once' (([regex]::Matches($raw, [regex]::Escape($target))).Count -eq 1)

    "== 2. re-run = update, with the exe busy =="
    $busy = Start-Process (Join-Path $target 'limitly.exe') -ArgumentList 'doctor' -PassThru -WindowStyle Hidden
    Start-Sleep -Milliseconds 700
    $r = RunInstaller @{}
    Check 'update succeeded while the old exe was running' ($r.Code -eq 0 -and $r.Out -match 'installed to')
    Check 'PATH not duplicated' (([regex]::Matches((RawPath), [regex]::Escape($target))).Count -eq 1)
    if (-not $busy.HasExited) { $busy.Kill() }
    $busy.WaitForExit(5000) | Out-Null
    # Windows keeps the renamed image of a running exe locked, so a .old may remain until the next run
    $r = RunInstaller @{}
    Check 'next run cleans up any .old leftover' (-not (Test-Path (Join-Path $target 'limitly.exe.old')))

    "== 3. tampered archive must be rejected, old install untouched =="
    $tamper = Join-Path $sandbox 'tampered'
    New-Item -ItemType Directory $tamper | Out-Null
    Copy-Item "$dist\*" $tamper
    $zip = Get-ChildItem $tamper -Filter '*windows_amd64.zip' | Select-Object -First 1
    $bytes = [IO.File]::ReadAllBytes($zip.FullName); $bytes[$bytes.Length - 40] = $bytes[$bytes.Length - 40] -bxor 0xFF
    [IO.File]::WriteAllBytes($zip.FullName, $bytes)
    $srv2 = Start-Process python -ArgumentList @('-I', '-m', 'http.server', '18766', '--bind', '127.0.0.1', '--directory', $tamper) -PassThru -WindowStyle Hidden
    Start-Sleep -Seconds 2
    $before = (Get-FileHash (Join-Path $target 'limitly.exe')).Hash
    $envs = "`$env:LIMITLY_VERSION='v0.0.0-test'; `$env:LIMITLY_BASE_URL='http://127.0.0.1:18766'; `$env:LIMITLY_INSTALL_DIR='$target'; `$env:LIMITLY_NO_PATH='1'; $env:LIMITLY_LEGACY_DIR='$sandbox\no-legacy'"
    $out = & $PS -NoProfile -ExecutionPolicy Bypass -Command "$envs; & '$installer'" 2>&1
    $srv2 | Stop-Process -Force
    Check 'installer failed loudly' (($out -join ' ') -match 'Checksum mismatch')
    Check 'existing exe unchanged' ($before -eq (Get-FileHash (Join-Path $target 'limitly.exe')).Hash)

    "== 4. uninstall =="
    $r = RunInstaller @{ LIMITLY_UNINSTALL = '1' }
    Check 'uninstall ok' ($r.Code -eq 0)
    Check 'folder removed' (-not (Test-Path $target))
    Check 'PATH restored to the original two entries' ((RawPath) -eq '%USERPROFILE%\bin;C:\Foo')
    Check 'PATH still REG_EXPAND_SZ' ((PathKind) -eq 'ExpandString')

    "== 5. NO_PATH leaves the registry alone =="
    $before = RawPath
    $r = RunInstaller @{ LIMITLY_NO_PATH = '1' }
    Check 'installed without touching PATH' ($r.Code -eq 0 -and (RawPath) -eq $before)
    "== 6. an old cleanusage install is retired =="
    Remove-Item -Recurse -Force $target -ErrorAction SilentlyContinue
    $legacy = Join-Path $sandbox 'old\cleanusage'
    New-Item -ItemType Directory -Force $legacy | Out-Null
    Set-Content (Join-Path $legacy 'cleanusage.exe') 'not a real exe'
    $k = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey($keyPath)
    $k.SetValue('Path', "%USERPROFILE%\bin;$legacy;C:\Foo", [Microsoft.Win32.RegistryValueKind]::ExpandString)
    $k.Close()
    $r = RunInstaller @{ LIMITLY_LEGACY_DIR = $legacy }
    $r.Out -split "`n" | ForEach-Object { "    | $_" }
    Check 'install ok' ($r.Code -eq 0 -and (Test-Path (Join-Path $target 'limitly.exe')))
    Check 'old install folder removed' (-not (Test-Path $legacy))
    $raw = RawPath
    Check 'old folder gone from PATH' ($raw -notlike "*$legacy*")
    Check 'other PATH entries untouched (unexpanded %USERPROFILE% kept)' ($raw -like '%USERPROFILE%\bin;C:\Foo;*')
    Check 'new folder on PATH' ($raw -like "*$target*")
    Check 'PATH still REG_EXPAND_SZ' ((PathKind) -eq 'ExpandString')
    Check 'tells the user what happened' ($r.Out -match 'old cleanusage program was removed')
}
finally {
    if ($srv -and -not $srv.HasExited) { $srv | Stop-Process -Force }
    [Microsoft.Win32.Registry]::CurrentUser.DeleteSubKeyTree('Software\LimitlyTest', $false)
    Remove-Item -Recurse -Force $sandbox -ErrorAction SilentlyContinue
}
"`nfailures: $fail"
exit $fail
