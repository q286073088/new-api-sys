#requires -Version 7.0
[CmdletBinding(DefaultParameterSetName = 'PreparedRelease')]
param(
    [Parameter(ParameterSetName = 'PreparedRelease')]
    [string]$ReleaseDirectory,
    [Parameter(Mandatory, ParameterSetName = 'Image')]
    [string]$ImageTag,
    [Parameter(Mandatory, ParameterSetName = 'Image')]
    [ValidatePattern('^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$')]
    [string]$Version,
    [Parameter(Mandatory, ParameterSetName = 'Image')]
    [string]$OutputDirectory
)

$ErrorActionPreference = 'Stop'
$workspace = (Resolve-Path (Join-Path $PSScriptRoot '../..')).Path
if ($PSCmdlet.ParameterSetName -eq 'PreparedRelease') {
    if (-not $ReleaseDirectory) {
        $ReleaseDirectory = (Get-Content -LiteralPath (Join-Path $workspace '.local-tests/deploy-3011/latest.txt') -Raw).Trim()
    }
    $releasePath = (Resolve-Path -LiteralPath $ReleaseDirectory).Path
    $manifest = Get-Content -LiteralPath (Join-Path $releasePath 'release.json') -Raw | ConvertFrom-Json
    $ImageTag = $manifest.FeatureTag
    $Version = $manifest.Version
    $bundle = Join-Path $releasePath "aliyun-$Version"
} else {
    $bundle = [IO.Path]::GetFullPath($OutputDirectory)
}
$imageJson = & docker image inspect $ImageTag
if ($LASTEXITCODE -ne 0) { throw 'The requested image is missing. Run build-export.ps1 to build the current source.' }
$image = @($imageJson | ConvertFrom-Json)[0]
if ($PSCmdlet.ParameterSetName -eq 'PreparedRelease' -and $image.Id -ne $manifest.FeatureImageID) { throw 'The release image tag changed after preparation.' }
if ($image.Os -ne 'linux' -or $image.Architecture -ne 'amd64') { throw 'The existing build pipeline prepares linux/amd64 images only.' }

$archivePath = Join-Path $bundle 'new-api-image.tar'
if (Test-Path -LiteralPath $bundle) {
    $existing = Get-Content -LiteralPath (Join-Path $bundle 'release.json') -Raw | ConvertFrom-Json
    if ($existing.ImageID -ne $image.Id -or $existing.Version -ne $Version -or (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant() -ne $existing.ArchiveSHA256) {
        throw 'The existing upload package does not match this release. It will not be overwritten.'
    }
} else {
    $null = New-Item -ItemType Directory -Path $bundle
    & docker image save --output $archivePath $ImageTag
    if ($LASTEXITCODE -ne 0) { throw 'Cannot export the feature image.' }
}

# Export an explicit allowlist. Local environment files and database backups stay local.
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'prepare-master.py') -Destination $bundle
$guide = [IO.File]::ReadAllText((Join-Path $PSScriptRoot 'README.md')).Replace('features-YYYYMMDD-HHMMSSfff', $Version)
[IO.File]::WriteAllText((Join-Path $bundle 'README.md'), $guide, [Text.UTF8Encoding]::new($false))
$manageScript = [IO.File]::ReadAllText((Join-Path $PSScriptRoot 'manage.sh')).Replace("`r`n", "`n")
[IO.File]::WriteAllText((Join-Path $bundle 'manage.sh'), $manageScript, [Text.UTF8Encoding]::new($false))
$release = @{
    ImageID = $image.Id
    ImageTag = $ImageTag
    Version = $Version
    OS = $image.Os
    Architecture = $image.Architecture
    ArchiveSHA256 = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
}
$release | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $bundle 'release.json') -Encoding utf8
if ($PSCmdlet.ParameterSetName -eq 'PreparedRelease') {
    $bundle | Set-Content -LiteralPath (Join-Path $workspace '.local-tests/deploy-3011/aliyun-bundle.txt') -Encoding utf8
}
Write-Host "Upload this folder only: $bundle"
Write-Host 'The package contains the feature image, public release metadata, manage.sh, the upgrade script, and guide. No service was restarted.'
