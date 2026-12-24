[CmdletBinding()]
param([switch]$SkipInstall, [switch]$Run)
$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
$oldRoot = $env:GOROOT
$oldPath = $env:GOPATH
try {
    # Allow Go to locate its own SDK if a version manager left stale paths.
    if ($env:GOROOT -and !(Test-Path -LiteralPath (Join-Path $env:GOROOT 'src/runtime'))) {
        Remove-Item Env:GOROOT, Env:GOPATH -ErrorAction SilentlyContinue
    }
    if (!$SkipInstall) {
        npm.cmd ci --no-audit --no-fund
        if ($LASTEXITCODE) { throw 'npm ci failed' }
    }
    npm.cmd run build
    if ($LASTEXITCODE) { throw 'UI build failed' }
    npm.cmd test
    if ($LASTEXITCODE) { throw 'Frontend tests failed' }
    go test ./...
    if ($LASTEXITCODE) { throw 'Tests failed' }
    go build -trimpath -o bin/RoutePilot.exe .
    if ($LASTEXITCODE) { throw 'Build failed' }
    Write-Host "Built $PSScriptRoot\bin\RoutePilot.exe"
    if ($Run) { & .\bin\RoutePilot.exe }
} finally {
    $env:GOROOT = $oldRoot
    $env:GOPATH = $oldPath
    Pop-Location
}
