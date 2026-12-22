# Windows PowerShell 5.1 and PowerShell 7. Keep preferences local to the installer.
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    $version = '1.0.0-rc.5'
    if ($env:OS -ne 'Windows_NT') { throw 'On macOS or Linux, use scripts/install.sh.' }

    try {
        $native = [Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
    } catch {
        $native = $env:PROCESSOR_ARCHITEW6432
        if (-not $native) { $native = $env:PROCESSOR_ARCHITECTURE }
    }
    $arch = switch ($native) {
        'X64'   { 'amd64' }
        'AMD64' { 'amd64' }
        'Arm64' { 'arm64' }
        default { throw "Unsupported Windows architecture: $native. Use x64 or ARM64." }
    }
    $base = "https://github.com/Hiverwin/codex-remote/releases/download/v$version"
    $archive = "codex-remote_${version}_windows_${arch}.zip"
    $dir = Join-Path $env:LOCALAPPDATA 'Programs\codex-remote'
    $dest = Join-Path $dir 'codex-remote.exe'
    $stage = Join-Path $dir ('.install-' + [guid]::NewGuid())
    $zip = Join-Path $stage $archive
    $checksums = Join-Path $stage 'checksums.txt'
    $binary = Join-Path $stage 'codex-remote.exe'

    [IO.Directory]::CreateDirectory($stage) | Out-Null
    try {
        Write-Host "Downloading codex-remote $version for Windows $arch..."
        Invoke-WebRequest -UseBasicParsing -Uri "$base/$archive" -OutFile $zip
        Invoke-WebRequest -UseBasicParsing -Uri "$base/checksums.txt" -OutFile $checksums
        $pattern = '^[0-9a-fA-F]{64}\s+' + [regex]::Escape($archive) + '$'
        $lines = @(Get-Content -LiteralPath $checksums | Where-Object { $_ -cmatch $pattern })
        if ($lines.Count -ne 1 -or (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash -ne $lines[0].Substring(0, 64)) {
            throw "SHA-256 verification failed for $archive. No executable was installed."
        }

        Add-Type -AssemblyName System.IO.Compression.FileSystem
        $package = [IO.Compression.ZipFile]::OpenRead($zip)
        try {
            if ($package.Entries.Count -ne 1 -or $package.Entries[0].FullName -cne 'codex-remote.exe') {
                throw "Unexpected contents in $archive."
            }
            [IO.Compression.ZipFileExtensions]::ExtractToFile($package.Entries[0], $binary)
        } finally {
            $package.Dispose()
        }
        $reported = & $binary --version
        if ($LASTEXITCODE -ne 0 -or $reported -ne "codex-remote $version") {
            throw "The downloaded program did not report version $version."
        }
        if ([IO.File]::Exists($dest)) {
            [IO.File]::Replace($binary, $dest, (Join-Path $stage 'previous.exe'))
        } else {
            [IO.File]::Move($binary, $dest)
        }
    } finally {
        Remove-Item -LiteralPath $stage -Recurse -Force
    }

    if ($env:Path.Split(';') -notcontains $dir) { $env:Path = "$dir;$env:Path" }
    # Preserve literal references such as %USERPROFILE% and the registry value type.
    $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
    try {
        $raw = $key.GetValue('Path', $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
        $changed = -not $raw -or [Environment]::ExpandEnvironmentVariables($raw).Split(';') -notcontains $dir
        if ($changed) {
            $kind = if ($null -eq $raw) { 'ExpandString' } else { $key.GetValueKind('Path') }
            $updated = if ($raw) { "$dir;$raw" } else { $dir }
            $key.SetValue('Path', $updated, $kind)
        }
    } finally {
        $key.Dispose()
    }
    if ($changed) {
        # Notify Explorer so new terminals see the updated user PATH.
        try {
            if (-not ('CodexRemote.EnvironmentChange' -as [type])) {
                Add-Type -Namespace CodexRemote -Name EnvironmentChange -MemberDefinition @'
[System.Runtime.InteropServices.DllImport("user32.dll", CharSet=System.Runtime.InteropServices.CharSet.Unicode)]
public static extern IntPtr SendMessageTimeout(IntPtr hwnd, uint msg, UIntPtr wParam,
    string lParam, uint flags, uint timeout, IntPtr result);
'@
            }
            [void][CodexRemote.EnvironmentChange]::SendMessageTimeout([IntPtr]65535, 26, [UIntPtr]::Zero, 'Environment', 2, 1000, [IntPtr]::Zero)
        } catch {
            Write-Warning 'PATH updated. Sign out and back in if a new terminal cannot find codex-remote.'
        }
    }

    Write-Host "Installed $reported at $dest"
    if (-not (Get-Command ssh.exe -CommandType Application -ErrorAction SilentlyContinue)) {
        Write-Warning 'Install OpenSSH Client from Windows Optional Features before setup.'
    }
    if (-not (Get-Command curl.exe -CommandType Application -ErrorAction SilentlyContinue)) {
        Write-Warning 'Install curl.exe and add it to PATH before setup.'
    }
    Write-Host 'Next: codex-remote setup'
}
