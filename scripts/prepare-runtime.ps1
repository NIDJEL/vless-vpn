[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$assetRoot = [IO.Path]::GetFullPath((Join-Path (Split-Path -Parent $PSScriptRoot) 'internal\core\assets'))
$archive = Join-Path $assetRoot 'xray-windows-amd64.zip'
$expectedHash = '1262522266337b824f07beb8e1375786b437683b3890105469088f8e17e0a69d'
if ((Test-Path -LiteralPath $archive) -and ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -eq $expectedHash)) {
    return
}
New-Item -ItemType Directory -Path $assetRoot -Force | Out-Null
$download = Join-Path $assetRoot 'xray-windows-amd64.zip.download'
Invoke-WebRequest -Uri 'https://github.com/XTLS/Xray-core/releases/download/v26.11.9/Xray-windows-64.zip' -OutFile $download
if ((Get-FileHash -LiteralPath $download -Algorithm SHA256).Hash -ne $expectedHash) {
    throw 'The Xray archive SHA256 does not match the pinned release.'
}
Move-Item -LiteralPath $download -Destination $archive -Force
Write-Host 'Prepared verified Xray 26.11.9 runtime.'
