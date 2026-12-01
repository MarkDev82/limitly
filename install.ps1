<#
.SYNOPSIS
  Installs (or updates) cleanusage on Windows.

.DESCRIPTION
  irm https://raw.githubusercontent.com/MarkDev82/clean_usage/main/install.ps1 | iex

  Works in Windows PowerShell 5.1 and PowerShell 7+. Downloads the release zip
  from GitHub, verifies its SHA-256 against checksums.txt, installs it into
  %LOCALAPPDATA%\Programs\cleanusage and adds that folder to your user PATH.
  No administrator rights needed.

  Optional environment variables:
    CLEANUSAGE_VERSION      tag to install, e.g. v0.1.0   (default: latest release)
    CLEANUSAGE_INSTALL_DIR  target folder                  (default: %LOCALAPPDATA%\Programs\cleanusage)
    CLEANUSAGE_NO_PATH=1    do not touch the PATH
    CLEANUSAGE_UNINSTALL=1  remove cleanusage (your settings are kept)
#>

function Install-CleanUsage {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'   # progress bars make Invoke-WebRequest very slow in 5.1
    $repo = 'MarkDev82/clean_usage'

    try {
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    } catch { }

    $installDir = $env:CLEANUSAGE_INSTALL_DIR
    if (-not $installDir) { $installDir = Join-Path $env:LOCALAPPDATA 'Programs\cleanusage' }

    # Registry key holding the user's environment. Only the test-suite overrides it.
    $envKeyPath = 'Environment'
    if ($env:CLEANUSAGE_TEST_ENVKEY) { $envKeyPath = $env:CLEANUSAGE_TEST_ENVKEY }

    # ---- helpers -------------------------------------------------------------
    function Get-UserPathRaw {
        $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey($envKeyPath, $false)
        if ($null -eq $key) { return '' }
        try {
            $v = $key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
            if ($null -eq $v) { return '' }
            return [string]$v
        } finally { $key.Close() }
    }

    function Set-UserPathRaw([string]$value) {
        # Written as REG_EXPAND_SZ so entries such as %USERPROFILE%\bin keep working.
        $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey($envKeyPath)
        try { $key.SetValue('Path', $value, [Microsoft.Win32.RegistryValueKind]::ExpandString) } finally { $key.Close() }
    }

    function Send-EnvironmentChange {
        # Tell running programs (Explorer, Windows Terminal...) that the environment changed,
        # so NEW terminals see the PATH without logging out.
        try {
            if (-not ('CleanUsageInstaller.Native' -as [type])) {
                Add-Type -Namespace CleanUsageInstaller -Name Native -MemberDefinition @'
[System.Runtime.InteropServices.DllImport("user32.dll", SetLastError = true, CharSet = System.Runtime.InteropServices.CharSet.Auto)]
public static extern System.IntPtr SendMessageTimeout(System.IntPtr hWnd, uint Msg, System.UIntPtr wParam, string lParam, uint fuFlags, uint uTimeout, out System.UIntPtr lpdwResult);
'@
            }
            $result = [UIntPtr]::Zero
            [void][CleanUsageInstaller.Native]::SendMessageTimeout([IntPtr]0xffff, 0x1A, [UIntPtr]::Zero, 'Environment', 2, 5000, [ref]$result)
        } catch { }
    }

    function Same-Dir([string]$a, [string]$b) {
        return ($a.TrimEnd('\') -ieq $b.TrimEnd('\'))
    }

    # ---- uninstall -----------------------------------------------------------
    if ($env:CLEANUSAGE_UNINSTALL -eq '1') {
        if (Test-Path -LiteralPath $installDir) { Remove-Item -LiteralPath $installDir -Recurse -Force }
        if ($env:CLEANUSAGE_NO_PATH -ne '1') {
            $all = @()
            $kept = @()
            foreach ($p in ((Get-UserPathRaw) -split ';')) {
                if ($p -eq '') { continue }
                $all += $p
                if (-not (Same-Dir $p $installDir)) { $kept += $p }
            }
            if ($kept.Count -ne $all.Count) {   # only touch the registry when something changes
                Set-UserPathRaw ($kept -join ';')
                Send-EnvironmentChange
            }
        }
        Write-Host "cleanusage removed from $installDir (settings in %APPDATA%\cleanusage were kept)."
        return
    }

    # ---- what to install -----------------------------------------------------
    $procArch = $env:PROCESSOR_ARCHITEW6432
    if (-not $procArch) { $procArch = $env:PROCESSOR_ARCHITECTURE }
    switch ($procArch) {
        'AMD64' { $arch = 'amd64' }
        'ARM64' { $arch = 'arm64' }
        default { throw "Unsupported processor architecture: $procArch" }
    }

    $tag = $env:CLEANUSAGE_VERSION
    if (-not $tag) {
        Write-Host 'Looking up the latest release...'
        $rel = Invoke-RestMethod -Uri "https://api.github.com/repos/$repo/releases/latest" -Headers @{ 'User-Agent' = 'cleanusage-installer' }
        $tag = $rel.tag_name
    }
    if (-not $tag) { throw 'Could not determine the latest release.' }
    $ver = $tag.TrimStart('v')
    $asset = "cleanusage_${ver}_windows_${arch}.zip"
    $base = "https://github.com/$repo/releases/download/$tag"
    if ($env:CLEANUSAGE_BASE_URL) { $base = $env:CLEANUSAGE_BASE_URL.TrimEnd('/') }   # mirror / offline testing

    $work = Join-Path ([IO.Path]::GetTempPath()) ('cleanusage-' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $work | Out-Null
    try {
        $zip = Join-Path $work $asset
        Write-Host "Downloading $asset ($tag)..."
        Invoke-WebRequest -Uri "$base/$asset" -OutFile $zip -UseBasicParsing
        Invoke-WebRequest -Uri "$base/checksums.txt" -OutFile (Join-Path $work 'checksums.txt') -UseBasicParsing

        # ---- verify ----------------------------------------------------------
        $expected = $null
        foreach ($line in (Get-Content -LiteralPath (Join-Path $work 'checksums.txt'))) {
            $cols = ($line.Trim() -split '\s+')
            if ($cols.Count -ge 2 -and $cols[1].TrimStart('*') -eq $asset) { $expected = $cols[0].ToLower() }
        }
        if (-not $expected) { throw "checksums.txt has no entry for $asset" }
        $actual = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLower()
        if ($actual -ne $expected) { throw "Checksum mismatch for $asset (expected $expected, got $actual). Nothing was installed." }
        Write-Host 'Checksum OK.'

        # ---- install ---------------------------------------------------------
        $unzipped = Join-Path $work 'unzipped'
        Expand-Archive -LiteralPath $zip -DestinationPath $unzipped -Force
        $newExe = Join-Path $unzipped 'cleanusage.exe'
        if (-not (Test-Path -LiteralPath $newExe)) { throw 'cleanusage.exe is missing from the archive.' }

        New-Item -ItemType Directory -Force -Path $installDir | Out-Null
        $exe = Join-Path $installDir 'cleanusage.exe'
        $old = "$exe.old"
        if (Test-Path -LiteralPath $old) { Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue }
        if (Test-Path -LiteralPath $exe) {
            # A running exe cannot be overwritten, but it can be renamed.
            Move-Item -LiteralPath $exe -Destination $old -Force
        }
        Copy-Item -LiteralPath $newExe -Destination $exe -Force
        if (Test-Path -LiteralPath $old) { Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue }
    }
    finally {
        Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
    }

    # ---- PATH ----------------------------------------------------------------
    $pathNote = ''
    if ($env:CLEANUSAGE_NO_PATH -ne '1') {
        $parts = @()
        foreach ($p in ((Get-UserPathRaw) -split ';')) { if ($p -ne '') { $parts += $p } }
        $present = $false
        foreach ($p in $parts) { if (Same-Dir $p $installDir) { $present = $true } }
        if (-not $present) {
            Set-UserPathRaw (($parts + $installDir) -join ';')
            Send-EnvironmentChange
            $pathNote = ' (added to your PATH)'
        }
        $inSession = $false
        foreach ($p in ($env:Path -split ';')) { if ($p -ne '' -and (Same-Dir $p $installDir)) { $inSession = $true } }
        if (-not $inSession) { $env:Path = $env:Path.TrimEnd(';') + ';' + $installDir }
    }

    Write-Host ''
    Write-Host "cleanusage $tag installed to $installDir$pathNote" -ForegroundColor Green
    & $exe --version
    Write-Host ''
    Write-Host 'Run it with:  cleanusage'
    if ($pathNote) { Write-Host '(open a new terminal window first if the command is not found there)' }
}

Install-CleanUsage
