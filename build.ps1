[CmdletBinding()]
param(
    [switch]$SkipInstall,
    [switch]$Run,
    [ValidateNotNullOrEmpty()][string]$ReleaseTag
)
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
        # The lockfile supplies esbuild's Windows binary without install-time scripts.
        npm.cmd ci --ignore-scripts --no-audit --no-fund
        if ($LASTEXITCODE) { throw 'npm ci failed' }
    }
    npm.cmd run build
    if ($LASTEXITCODE) { throw 'UI build failed' }
    npm.cmd test
    if ($LASTEXITCODE) { throw 'Frontend tests failed' }
    go run ./internal/buildres "-release-tag=$ReleaseTag"
    if ($LASTEXITCODE) { throw 'Windows resource generation failed' }
    go test -tags production ./...
    if ($LASTEXITCODE) { throw 'Tests failed' }
    # A source ZIP may be extracted inside another project. Do not stamp its parent's history.
    $vcs = if (Test-Path -LiteralPath .git) { 'auto' } else { 'false' }
    go build "-buildvcs=$vcs" -tags production -trimpath -ldflags '-H windowsgui -s -w' -o bin/RoutePane.exe .
    if ($LASTEXITCODE) { throw 'Build failed' }
    Write-Host "Built $PSScriptRoot\bin\RoutePane.exe"
    if ($Run) { & .\bin\RoutePane.exe }
} finally {
    $env:GOROOT = $oldRoot
    $env:GOPATH = $oldPath
    Pop-Location
}
