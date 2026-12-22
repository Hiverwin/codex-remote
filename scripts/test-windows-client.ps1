param([Parameter(Mandatory)][string]$Exe)

$ErrorActionPreference = 'Stop'
if (-not $IsWindows) { throw 'This smoke test requires Windows and pwsh.' }
$client = (Resolve-Path -LiteralPath $Exe).Path
$root = Join-Path ([IO.Path]::GetTempPath()) "codex remote $([guid]::NewGuid())"
$oldProfile, $oldAppData = $env:USERPROFILE, $env:APPDATA

function Invoke-ClientJson([string[]]$Arguments) {
    $output = & $client --json @Arguments
    if ($LASTEXITCODE -ne 0) { throw "Client failed ($Arguments): $output" }
    $result = ($output -join "`n") | ConvertFrom-Json
    if (-not $result.ok -or $result.command -ne $Arguments[0]) { throw "Invalid response for $Arguments" }
    return $result.data
}

try {
    $env:USERPROFILE = $root
    $env:APPDATA = Join-Path $root 'AppData\Roaming'
    $config = Join-Path $env:APPDATA 'codex-remote\config.json'
    $sshConfig = Join-Path $root '.ssh\config'
    foreach ($path in @($config, $sshConfig)) {
        [IO.Directory]::CreateDirectory((Split-Path $path)) | Out-Null
    }
    # Preload a saved plan. Even setup --dry-run would perform live probes.
    @{
        version = 1
        target = @{ user = 'tester'; host = 'client.invalid'; port = 2222 }
        remote_dir = '/srv/project with spaces'
        plan = @{ mode = 'reverse-dynamic-socks' }
    } | ConvertTo-Json | Set-Content -LiteralPath $config -Encoding utf8NoBOM

    foreach ($command in 'open', 'app-server') {
        $plan = Invoke-ClientJson @($command, '--dry-run')
        $tty, $launch = if ($command -eq 'open') { '-t', 'codex --no-daemon' } else { '-T', 'codex app-server' }
        if ($plan.executed -ne $false -or $plan.executable -ne 'ssh' -or
            $plan.args -cnotcontains $tty -or $plan.args -cnotcontains '-R' -or
            $plan.args -notcontains '127.0.0.1:17890' -or
            $plan.args -match '^Control(Master|Persist|Path)=' -or
            -not $plan.args[-1].Contains("cd -- '/srv/project with spaces'") -or
            -not $plan.args[-1].EndsWith($launch)) { throw "Unexpected $command plan" }
    }

    $original = "Host existing`r`n    HostName existing.invalid`r`n"
    [IO.File]::WriteAllText($sshConfig, $original)
    $first = (Invoke-ClientJson @('vscode', '--alias', 'smoke')).ssh_config
    $before = [IO.File]::ReadAllText($sshConfig)
    $second = (Invoke-ClientJson @('vscode', '--alias', 'smoke')).ssh_config
    if (-not $first.changed -or $second.changed -ne $false -or
        [IO.File]::ReadAllText($first.backup_path) -cne $original -or
        -not $before.StartsWith($original) -or [IO.File]::ReadAllText($sshConfig) -cne $before -or
        $before -match '(?m)^\s*Control(Master|Persist|Path)\s') { throw 'SSH config or backup mismatch' }

    # Use the native Windows clients, even if Git for Windows comes first in PATH.
    $parsed = & "$env:SystemRoot\System32\OpenSSH\ssh.exe" -G -T -F $sshConfig smoke
    if ($LASTEXITCODE -ne 0 -or $parsed -notcontains 'hostname client.invalid' -or
        $parsed -notcontains 'port 2222' -or -not ($parsed -match '^remoteforward .*17890')) {
        throw 'Windows OpenSSH did not resolve the generated host and forward'
    }
    $size = & "$env:SystemRoot\System32\curl.exe" -q -sS --proto '=file' -o NUL -w '%{size_download}' ([uri]$config).AbsoluteUri
    if ($LASTEXITCODE -ne 0 -or $size -ne (Get-Item -LiteralPath $config).Length) { throw 'curl.exe NUL check failed' }
    Write-Host 'Windows client smoke test passed.'
} finally {
    $env:USERPROFILE, $env:APPDATA = $oldProfile, $oldAppData
    if (Test-Path -LiteralPath $root) { Remove-Item -LiteralPath $root -Recurse -Force }
}
