# Build native single-file releases without a C compiler.
[CmdletBinding()]
param(
    [ValidateSet('windows/amd64', 'linux/amd64', 'linux/arm64', 'darwin/arm64', 'darwin/amd64')]
    [string[]]$Targets = @('windows/amd64', 'linux/amd64', 'linux/arm64')
)
$ErrorActionPreference = 'Stop'
$Saved = @{}
foreach ($Key in 'CGO_ENABLED', 'GOOS', 'GOARCH', 'GOAMD64') {
    $Saved[$Key] = [Environment]::GetEnvironmentVariable($Key)
}
Push-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)
try {
    $env:CGO_ENABLED = '0'
    $env:GOAMD64 = 'v2'
    foreach ($Target in $Targets) {
        $env:GOOS, $env:GOARCH = $Target.Split('/')
        $Name = "epg-go-$env:GOOS-$env:GOARCH"
        if ($env:GOARCH -eq 'amd64') { $Name += '-v2' }
        if ($env:GOOS -eq 'windows') { $Name += '.exe' }
        $Output = Join-Path 'bin' $Name
        Write-Output "Building $Output"
        go build -trimpath -ldflags="-s -w" -o $Output .
        if ($LASTEXITCODE -ne 0) { throw "Build failed for $Target" }
    }
} finally {
    Pop-Location
    foreach ($Key in $Saved.Keys) {
        [Environment]::SetEnvironmentVariable($Key, $Saved[$Key])
    }
}
