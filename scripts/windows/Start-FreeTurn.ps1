[CmdletBinding()]
param(
    [string]$ConfigPath = (Join-Path $PSScriptRoot 'tunnel.conf')
)

$ErrorActionPreference = 'Stop'
$exe = Join-Path $PSScriptRoot 'free-turn-proxy-windows-tunnel-amd64.exe'

if (!(Test-Path -LiteralPath $exe -PathType Leaf)) {
    throw "FreeTurn executable not found: $exe"
}
if (!(Test-Path -LiteralPath $ConfigPath -PathType Leaf)) {
    throw "Configuration file not found: $ConfigPath. Copy tunnel.conf.example to tunnel.conf and edit it first."
}

$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = [Security.Principal.WindowsPrincipal]::new($identity)
if (!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    $quotedConfig = '"' + $ConfigPath.Replace('"', '`"') + '"'
    $arguments = '-NoProfile -ExecutionPolicy Bypass -File "' + $PSCommandPath + '" -ConfigPath ' + $quotedConfig
    Start-Process -FilePath 'powershell.exe' -Verb RunAs -ArgumentList $arguments
    exit 0
}

& $exe -check
if ($LASTEXITCODE -ne 0) {
    throw 'Windows prerequisites check failed. Review the diagnostic output above.'
}

& $exe -config $ConfigPath
exit $LASTEXITCODE
