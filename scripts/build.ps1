[CmdletBinding()]
param(
    [switch]$SkipTests
)

$ErrorActionPreference = "Stop"
$env:GOTOOLCHAIN = "go1.26.11"
$projectRoot = Split-Path -Parent $PSScriptRoot
& (Join-Path $PSScriptRoot 'prepare-runtime.ps1')
$buildTags = "with_utls with_grpc with_clash_api"
$wailsConfig = Get-Content -LiteralPath (Join-Path $projectRoot "wails.json") -Raw | ConvertFrom-Json
$artifactVersion = $wailsConfig.info.productVersion
if ($artifactVersion -notmatch '^\d+\.\d+\.\d+$') {
    throw "wails.json contains an invalid product version"
}
$executableName = "VlessVPN-v$artifactVersion.exe"
$wailsCommand = Get-Command wails.exe -ErrorAction SilentlyContinue
if (-not $wailsCommand) {
    $fallback = Join-Path (go env GOPATH) "bin\wails.exe"
    if (Test-Path -LiteralPath $fallback) {
        $wailsExecutable = $fallback
    } else {
        throw "Wails CLI not found. Run: go install github.com/wailsapp/wails/v2/cmd/wails@v2.13.0"
    }
} else {
    $wailsExecutable = $wailsCommand.Source
}

Push-Location $projectRoot
try {
    if (-not $SkipTests) {
        & go test -tags $buildTags ./...
        if ($LASTEXITCODE -ne 0) { throw "Go tests failed" }

        Push-Location (Join-Path $projectRoot "frontend")
        try {
            & npm ci
            if ($LASTEXITCODE -ne 0) { throw "npm install failed" }
            & npm run test
            if ($LASTEXITCODE -ne 0) { throw "Frontend tests failed" }
            & npm audit
            if ($LASTEXITCODE -ne 0) { throw "Frontend dependency audit failed" }
        } finally {
            Pop-Location
        }
    }

    $nsis = Get-Command makensis.exe -ErrorAction SilentlyContinue
    if (-not $nsis) {
        $nsisFallback = "C:\Program Files (x86)\NSIS\makensis.exe"
        if (Test-Path -LiteralPath $nsisFallback) {
            $env:PATH = "$(Split-Path -Parent $nsisFallback);$env:PATH"
            $nsis = Get-Item -LiteralPath $nsisFallback
        }
    }
    # Do not clean or overwrite VlessVPN.exe: it may be the active VPN that
    # keeps the current network session alive while a new version is built.
    $buildArguments = @("build", "-trimpath", "-webview2", "embed", "-tags", $buildTags, "-o", $executableName)
    if ($nsis) {
        $buildArguments += "-nsis"
    }
    & $wailsExecutable @buildArguments
    if ($LASTEXITCODE -ne 0) { throw "Application build failed" }
    if (-not $nsis) {
        Write-Warning "NSIS was not found; portable archive was built without the installer."
    } else {
        $generatedInstaller = Join-Path $projectRoot "build\bin\VlessVPN-Setup-x64.exe"
        $versionedInstaller = Join-Path $projectRoot "build\bin\VlessVPN-Setup-v$artifactVersion-x64.exe"
        Copy-Item -LiteralPath $generatedInstaller -Destination $versionedInstaller -Force
    }

    $binDirectory = Join-Path $projectRoot "build\bin"
    $packageDirectory = Join-Path $projectRoot "build\package\portable"
    $packageRoot = Join-Path $projectRoot "build\package"
    if (-not $packageDirectory.StartsWith($packageRoot, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw "Unsafe package directory"
    }
    if (Test-Path -LiteralPath $packageDirectory) {
        Remove-Item -LiteralPath $packageDirectory -Recurse -Force
    }
    New-Item -ItemType Directory -Path (Join-Path $packageDirectory "LICENSES") -Force | Out-Null
    Copy-Item -LiteralPath (Join-Path $binDirectory $executableName) -Destination (Join-Path $packageDirectory "VlessVPN.exe")
    Copy-Item -LiteralPath (Join-Path $projectRoot "build\portable-README.txt") -Destination (Join-Path $packageDirectory "README.txt")
    Copy-Item -LiteralPath (Join-Path $projectRoot "LICENSES\THIRD_PARTY_NOTICES.md") -Destination (Join-Path $packageDirectory "LICENSES")
    Copy-Item -LiteralPath (Join-Path $projectRoot "LICENSES\GPL-3.0.txt") -Destination (Join-Path $packageDirectory "LICENSES")
    Copy-Item -LiteralPath (Join-Path $projectRoot "LICENSES\sing-box-LICENSE.txt") -Destination (Join-Path $packageDirectory "LICENSES")
    Copy-Item -LiteralPath (Join-Path $projectRoot "LICENSES\wintun-LICENSE.txt") -Destination (Join-Path $packageDirectory "LICENSES")
    Copy-Item -LiteralPath (Join-Path $projectRoot "LICENSES\xray-LICENSE.txt") -Destination (Join-Path $packageDirectory "LICENSES")

    $portableArchive = Join-Path $binDirectory "VlessVPN-portable-v$artifactVersion-x64.zip"
    if (Test-Path -LiteralPath $portableArchive) {
        Remove-Item -LiteralPath $portableArchive -Force
    }
    Compress-Archive -Path (Join-Path $packageDirectory "*") -DestinationPath $portableArchive -CompressionLevel Optimal

    Write-Host "Artifacts: $binDirectory"
} finally {
    Pop-Location
}
