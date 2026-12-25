# Installs the latest rig on Windows:
#   irm https://raw.githubusercontent.com/ewilazarus/rig/main/install.ps1 | iex
# It goes in %LOCALAPPDATA%\Programs\rig, which is added to your PATH.
# Set RIG_INSTALL_DIR to choose another folder, and RIG_NO_MODIFY_PATH=1 to
# leave PATH alone.

# The block keeps these settings out of your session. Errors use throw, since
# exit would close the window.
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # it makes downloads very slow in 5.1
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $releases = 'https://github.com/ewilazarus/rig/releases/latest'
    $machine = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    $arch = switch ($machine) {
        'AMD64' { 'amd64' }
        'ARM64' { 'arm64' }
        default { throw "rig: there is no download for $machine processors; build it with Go instead" }
    }
    $archive = "rig_windows_$arch.zip"
    $dir = if ($env:RIG_INSTALL_DIR) { $env:RIG_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\rig' }
    $dir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($dir)
    $exe = Join-Path $dir 'rig.exe'

    if (Test-Path -LiteralPath $exe) {
        $current = try { & $exe --version 2>$null } catch { '' }
        if ("$current" -cnotlike 'rig *') {
            throw "rig: $exe is a different program; set RIG_INSTALL_DIR to install somewhere else"
        }
    }

    $tmp = Join-Path ([IO.Path]::GetTempPath()) ('rig-' + [guid]::NewGuid())
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        foreach ($file in $archive, 'checksums.txt') {
            try {
                Invoke-WebRequest -UseBasicParsing -Uri "$releases/download/$file" -OutFile (Join-Path $tmp $file)
            } catch {
                throw "rig: could not download ${file}: $_"
            }
        }
        $want = Get-Content (Join-Path $tmp 'checksums.txt') |
            ForEach-Object { $sum, $name = -split $_; if ($name -eq $archive) { $sum } }
        $got = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $tmp $archive)).Hash
        if (-not $want -or $got -ne $want) {
            throw "rig: the checksum of $archive is wrong; nothing was installed"
        }
        Expand-Archive -LiteralPath (Join-Path $tmp $archive) -DestinationPath (Join-Path $tmp 'files')
        New-Item -ItemType Directory -Force -Path $dir | Out-Null
        Copy-Item -Force -LiteralPath (Join-Path $tmp 'files\rig.exe') -Destination $exe
    } finally {
        Remove-Item -Recurse -Force -LiteralPath $tmp
    }
    Write-Output "installed $(& $exe --version) in $dir"

    if (-not $env:RIG_NO_MODIFY_PATH) {
        # The registry is edited directly because SetEnvironmentVariable would
        # replace entries such as %USERPROFILE%\bin with their current value.
        $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
        try {
            $path = [string]$key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
            $entries = @($path -split ';' | Where-Object { $_ })
            $known = $entries | ForEach-Object { [Environment]::ExpandEnvironmentVariables($_).TrimEnd('\') }
            if ($known -notcontains $dir.TrimEnd('\')) {
                $key.SetValue('Path', (($entries + $dir) -join ';'), 'ExpandString')
                # Clearing a variable that doesn't exist tells Windows to reload.
                [Environment]::SetEnvironmentVariable('RIG_INSTALL_REFRESH', $null, 'User')
                Write-Output "added $dir to your PATH; other open terminals need a restart"
            }
        } finally {
            $key.Close()
        }
    }
    if (($env:Path -split ';' | ForEach-Object { $_.TrimEnd('\') }) -notcontains $dir.TrimEnd('\')) {
        $env:Path += ";$dir"
    }
    if (-not (Get-Command git -ErrorAction SilentlyContinue)) {
        Write-Output 'rig needs Git for Windows: https://gitforwindows.org'
    }
}
