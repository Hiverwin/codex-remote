# Use a real Windows binary with offline copies of the two release assets.
param([Parameter(Mandatory)][string]$Exe)

$ErrorActionPreference = 'Stop'
$exePath = (Resolve-Path -LiteralPath $Exe).Path
$versionText = & $exePath --version
if ($LASTEXITCODE -ne 0 -or $versionText -notmatch '^codex-remote (.+)$') { throw 'Invalid test binary' }
$version = $Matches[1]
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or $env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') { 'arm64' } else { 'amd64' }
$asset = "codex-remote_${version}_windows_${arch}.zip"
$baseUrl = "https://github.com/Hiverwin/codex-remote/releases/download/v$version"
$installer = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'install.ps1') -Raw
$fixture = Join-Path ([IO.Path]::GetTempPath()) "install test $([guid]::NewGuid())"
$oldLocal, $oldPath = $env:LOCALAPPDATA, $env:Path
$userEnv = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
$rawOption = [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames
$oldUserPath = $userEnv.GetValue('Path', $null, $rawOption)
if ($null -ne $oldUserPath) { $oldKind = $userEnv.GetValueKind('Path') }

function Invoke-WebRequest {
    param([string]$Uri, [string]$OutFile, [switch]$UseBasicParsing)
    if ($Uri -notin @("$baseUrl/checksums.txt", "$baseUrl/$asset")) { throw "Unexpected download $Uri" }
    Copy-Item -LiteralPath (Join-Path $fixture ($Uri.Split('/')[-1])) -Destination $OutFile
}

try {
    [IO.Directory]::CreateDirectory($fixture) | Out-Null
    $env:LOCALAPPDATA = $fixture
    $samplePath = '%USERPROFILE%\sample path;' + $oldUserPath
    $userEnv.SetValue('Path', $samplePath, 'ExpandString')
    $expectedDir = Join-Path $fixture 'Programs\codex-remote'
    $target = Join-Path $expectedDir 'codex-remote.exe'
    $zip = Join-Path $fixture $asset
    $manifest = Join-Path $fixture 'checksums.txt'
    Compress-Archive -LiteralPath $exePath -DestinationPath $zip
    $hash = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLowerInvariant()
    "$hash  $asset" | Set-Content -LiteralPath $manifest -Encoding ASCII

    foreach ($attempt in 1, 2) {
        $installer | Invoke-Expression
        if ((Get-Command codex-remote -CommandType Application).Source -ne $target -or
            (codex-remote --version) -ne $versionText -or $LASTEXITCODE -ne 0) { throw 'Installed binary not usable' }
        foreach ($paths in $env:Path, ([Environment]::GetEnvironmentVariable('Path', 'User'))) {
            if (@($paths.Split(';') | Where-Object { $_ -eq $expectedDir }).Count -ne 1) { throw 'Missing or duplicate PATH entry' }
        }
        if ($userEnv.GetValue('Path', $null, $rawOption) -cne "$expectedDir;$samplePath" -or
            $userEnv.GetValueKind('Path') -ne 'ExpandString') { throw 'Existing user PATH was altered' }
    }

    $before = (Get-FileHash -LiteralPath $target).Hash
    foreach ($bad in @('missing', ('0' * 64 + "  $asset"))) {
        $bad | Set-Content -LiteralPath $manifest -Encoding ASCII
        try {
            $installer | Invoke-Expression
            throw 'Invalid release was accepted'
        } catch {
            if ($_.Exception.Message -notmatch 'SHA-256') { throw }
        }
        if ((Get-FileHash -LiteralPath $target).Hash -ne $before) { throw 'Existing installation changed' }
    }
    Write-Host "Installer tests passed on PowerShell $($PSVersionTable.PSVersion)."
} finally {
    if ($null -eq $oldUserPath) { $userEnv.DeleteValue('Path', $false) }
    else { $userEnv.SetValue('Path', $oldUserPath, $oldKind) }
    $userEnv.Dispose()
    $env:LOCALAPPDATA, $env:Path = $oldLocal, $oldPath
    if (Test-Path -LiteralPath $fixture) { Remove-Item -LiteralPath $fixture -Recurse -Force }
}
