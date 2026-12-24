#Requires -Version 7.0
[CmdletBinding()]
param([ValidateNotNullOrEmpty()][string]$ReleaseTag)

$ErrorActionPreference = 'Stop'
Push-Location (Join-Path $PSScriptRoot '..')
$oldRoot = $env:GOROOT
$oldPath = $env:GOPATH
$oldExe = $env:ROUTEPANE_EXE
$oldCgo = $env:CGO_ENABLED
try {
    if ($env:GOROOT -and !(Test-Path -LiteralPath (Join-Path $env:GOROOT 'src/runtime'))) {
        Remove-Item Env:GOROOT, Env:GOPATH -ErrorAction SilentlyContinue
    }

    $env:CGO_ENABLED = '0'
    & .\build.ps1 @PSBoundParameters
    go mod verify
    if ($LASTEXITCODE) { throw 'Go module verification failed' }
    go vet -tags production ./...
    if ($LASTEXITCODE) { throw 'Go vet failed' }
    npm.cmd run check:docs
    if ($LASTEXITCODE) { throw 'Documentation check failed' }
    node scripts/check-notices.mjs
    if ($LASTEXITCODE) { throw 'Third-party notices need review' }

    $exe = Get-Item -LiteralPath bin/RoutePane.exe
    $version = $exe.VersionInfo
    $metadata = go version -m -json $exe.FullName | ConvertFrom-Json
    if ($LASTEXITCODE) { throw 'Cannot read Go build metadata' }
    $settings = @{}
    foreach ($item in $metadata.Settings) { $settings[$item.Key] = $item.Value }
    if ($settings.GOOS -ne 'windows' -or $settings.GOARCH -ne 'amd64' -or
        $version.ProductName -cne 'RoutePane' -or $version.OriginalFilename -cne $exe.Name) {
        throw 'Unexpected platform or Windows version metadata'
    }
    $env:ROUTEPANE_EXE = $exe.FullName
    npm.cmd run test:e2e
    if ($LASTEXITCODE) { throw 'Browser smoke tests failed' }

    $label = 'dev'
    if ($ReleaseTag) {
        $commit = git rev-parse --verify HEAD
        if ($LASTEXITCODE -or $version.ProductVersion -cne $ReleaseTag -or
            $version.Comments -cne "Git commit $commit" -or
            $settings.'vcs.revision' -cne $commit -or $settings.'vcs.modified' -ne 'false') {
            throw 'Release metadata does not match a clean build of HEAD'
        }
        $status = git status --porcelain=v1 --untracked-files=normal
        if ($LASTEXITCODE -or $status) { throw 'Working tree changed during verification' }
        $label = $ReleaseTag
    } elseif ($version.ProductVersion -notlike 'v0.0.0-dev*') {
        throw 'Expected a development build'
    }

    # Only these four files are distributed. Do not recursively archive the working tree.
    $files = [ordered]@{
        'RoutePane.exe' = $exe.FullName
        'LICENSE' = 'LICENSE'
        'THIRD_PARTY_NOTICES.md' = 'THIRD_PARTY_NOTICES.md'
        'README.txt' = 'docs/portable.txt'
    }
    $dir = New-Item -ItemType Directory -Path dist -Force
    $name = "RoutePane-$label-windows-amd64.zip"
    $destination = Join-Path $dir.FullName $name
    $temp = Join-Path $dir.FullName ([IO.Path]::GetRandomFileName())
    try {
        $zip = [IO.Compression.ZipFile]::Open($temp, 'Create')
        try {
            foreach ($entry in $files.GetEnumerator()) {
                $path = (Get-Item -LiteralPath $entry.Value).FullName
                [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, $path, $entry.Key)
            }
        } finally {
            $zip.Dispose()
        }
        $hash = (Get-FileHash -LiteralPath $temp -Algorithm SHA256).Hash.ToLowerInvariant()
        [IO.File]::Move($temp, $destination, $true)
        # Keep the checksum portable between the Windows build and Linux draft jobs.
        [IO.File]::WriteAllText("$destination.sha256", "$hash  $name`n", [Text.Encoding]::ASCII)
        Write-Host "$destination ($($version.ProductVersion))"
        Write-Host "SHA-256 $hash"
    } finally {
        if (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp }
    }
} finally {
    $env:GOROOT = $oldRoot
    $env:GOPATH = $oldPath
    $env:ROUTEPANE_EXE = $oldExe
    $env:CGO_ENABLED = $oldCgo
    Pop-Location
}
