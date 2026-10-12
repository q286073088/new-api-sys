#requires -Version 7.0
[CmdletBinding()]
param(
    [string]$OutputRoot,
    [string]$NodeDirectory
)

$ErrorActionPreference = 'Stop'
$workspace = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '../..')).Path
$defaultOutputRoot = Join-Path $workspace 'build/releases'
if (-not $OutputRoot) { $OutputRoot = $defaultOutputRoot }
$OutputRoot = [IO.Path]::GetFullPath($OutputRoot)
$stamp = Get-Date -Format 'yyyyMMdd-HHmmssfff'
$version = "features-$stamp"
$imageTag = "new-api-3011-features:$stamp"
$bundle = Join-Path $OutputRoot "aliyun-$version"
$buildRoot = Join-Path $workspace 'build'
$staging = Join-Path $buildRoot ".release-build-$stamp"
$savedEnvironment = @{}

foreach ($command in @('docker', 'bun', 'go')) {
    if (-not (Get-Command $command -ErrorAction SilentlyContinue)) { throw "Required command is missing: $command" }
}
$daemonPlatform = & docker info --format '{{.OSType}}'
if ($LASTEXITCODE -ne 0 -or $daemonPlatform.Trim() -ne 'linux') { throw 'Start Docker Desktop with Linux containers before building.' }
if (Test-Path -LiteralPath $bundle) { throw "Release directory already exists: $bundle" }
if (Test-Path -LiteralPath $staging) { throw "Build directory already exists: $staging" }
$null = New-Item -ItemType Directory -Path $OutputRoot -Force
$null = New-Item -ItemType Directory -Path $staging

try {
    foreach ($name in @('PATH', 'GOOS', 'GOARCH', 'CGO_ENABLED', 'GOWORK', 'VITE_REACT_APP_VERSION')) {
        $savedEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
    }
    if (-not $NodeDirectory) {
        $installedNode = Get-Command node -ErrorAction SilentlyContinue
        $installedVersion = if ($installedNode) { [version]((& node --version).TrimStart('v')) } else { [version]'0.0' }
        if ($installedVersion -lt [version]'20.19.0') {
            $bundledNode = Join-Path $env:USERPROFILE '.cache/codex-runtimes/codex-primary-runtime/dependencies/node/bin'
            if (Test-Path -LiteralPath (Join-Path $bundledNode 'node.exe')) { $NodeDirectory = $bundledNode }
        }
    }
    if ($NodeDirectory) {
        $NodeDirectory = (Resolve-Path -LiteralPath $NodeDirectory).Path
        $env:PATH = $NodeDirectory + [IO.Path]::PathSeparator + $env:PATH
    }
    if (-not (Get-Command node -ErrorAction SilentlyContinue)) { throw 'Node.js 20.19 or newer is required for the frontend build.' }
    $nodeVersion = & node --version
    if ($LASTEXITCODE -ne 0 -or [version]($nodeVersion.TrimStart('v')) -lt [version]'20.19.0') {
        throw 'Node.js is too old. Install a current Node.js LTS or pass -NodeDirectory.'
    }
    Write-Host "Release: $version (linux/amd64)"
    Write-Host "Node.js: $nodeVersion"
    $env:VITE_REACT_APP_VERSION = $version

    Write-Host '[1/5] Install locked dependencies and rebuild the frontend'
    Push-Location (Join-Path $workspace 'web')
    try {
        & bun install --frozen-lockfile
        if ($LASTEXITCODE -ne 0) { throw 'Frontend dependency installation failed; no release will be published.' }
        # Normalize locale files before embedding the frontend so a release cannot
        # accidentally omit newly added translation keys.
        & bun run i18n:sync
        if ($LASTEXITCODE -ne 0) { throw 'Frontend i18n synchronization failed; no release will be published.' }
        & bun run build
        if ($LASTEXITCODE -ne 0) { throw 'Frontend build failed; no release will be published.' }
    } finally { Pop-Location }

    Write-Host '[2/5] Rebuild the gateway from the current working tree'
    $env:GOOS = 'linux'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    $env:GOWORK = 'off'
    Push-Location $workspace
    try {
        & go build -trimpath -ldflags "-s -w -X github.com/QuantumNous/new-api/common.Version=$version" -o (Join-Path $staging 'new-api') .
        if ($LASTEXITCODE -ne 0) { throw 'Gateway build failed; no release will be published.' }
        Copy-Item -LiteralPath 'LICENSE', 'NOTICE', 'THIRD-PARTY-LICENSES.md' -Destination $staging
    } finally { Pop-Location }
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Dockerfile.runtime') -Destination (Join-Path $staging 'Dockerfile')

    Write-Host '[3/5] Build the application image'
    & docker build --pull=false --platform linux/amd64 --tag $imageTag $staging
    if ($LASTEXITCODE -ne 0) { throw 'Docker image build failed; no release will be published.' }

    Write-Host '[4/5] Verify the compiled version in an isolated, temporary container'
    $compiledVersion = & docker run --rm --network none $imageTag --version
    if ($LASTEXITCODE -ne 0 -or ($compiledVersion -join "`n").Trim() -ne $version) { throw 'The built image did not report the expected version.' }
    $roleManagementEnabled = & docker run --rm --network none --entrypoint printenv $imageTag AUTHZ_ROLE_MANAGEMENT_ENABLED
    if ($LASTEXITCODE -ne 0 -or ($roleManagementEnabled -join "`n").Trim() -ne 'true') {
        throw 'The built image must enable role management before it can be exported.'
    }

    Write-Host '[5/5] Export the image and server upgrade scripts'
    & (Join-Path $PSScriptRoot 'export.ps1') -ImageTag $imageTag -Version $version -OutputDirectory $bundle
    $metadataPath = Join-Path $bundle 'release.json'
    $metadata = Get-Content -LiteralPath $metadataPath -Raw | ConvertFrom-Json -AsHashtable
    $metadata.BuiltAt = [DateTimeOffset]::Now.ToString('o')
    if (Get-Command git -ErrorAction SilentlyContinue) {
        $commit = & git -C $workspace rev-parse HEAD
        if ($LASTEXITCODE -eq 0) {
            $metadata.SourceCommit = $commit.Trim()
            $sourceStatus = & git -C $workspace status --porcelain
            if ($LASTEXITCODE -eq 0) { $metadata.WorkingTreeDirty = [bool]$sourceStatus }
        }
    }
    $metadata | ConvertTo-Json | Set-Content -LiteralPath $metadataPath -Encoding utf8
    $null = New-Item -ItemType Directory -Path $defaultOutputRoot -Force
    $bundle | Set-Content -LiteralPath (Join-Path $defaultOutputRoot 'latest.txt') -Encoding utf8
    Write-Host "Build and export succeeded: $bundle"
    Write-Host "Server: cd /opt/new-api-releases/aliyun-$version"
    Write-Host 'Server: bash manage.sh upgrade'
    Write-Host ("Local, after the master upgrade: pwsh -NoProfile -File '" + (Join-Path $workspace 'deploy/local-3011/upgrade.ps1') + "'")
} finally {
    foreach ($entry in $savedEnvironment.GetEnumerator()) {
        [Environment]::SetEnvironmentVariable($entry.Key, $entry.Value, 'Process')
    }
    # Only remove the known files in this run's private build context.
    foreach ($filename in @('new-api', 'LICENSE', 'NOTICE', 'THIRD-PARTY-LICENSES.md', 'Dockerfile')) {
        $temporaryFile = Join-Path $staging $filename
        if (Test-Path -LiteralPath $temporaryFile -PathType Leaf) { Remove-Item -LiteralPath $temporaryFile }
    }
    if ((Get-ChildItem -LiteralPath $staging -Force | Measure-Object).Count -eq 0) { Remove-Item -LiteralPath $staging }
}
