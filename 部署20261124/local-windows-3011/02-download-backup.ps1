# 运行位置：Windows 本地
# 作用：从旧主节点下载指定时间戳的迁移包，校验 SHA256 并解压
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$Stamp,

    [string]$OldServer = '47.107.87.180',

    [string]$OldUser = 'root',

    [string]$SshKey = 'C:\Users\Administrator\.ssh\codex_47_107_87_180_ed25519',

    [string]$LocalBackupRoot = 'D:\AI\github\new-api\migration-backups'
)

$ErrorActionPreference = 'Stop'

function Write-Step { param([string]$Message) Write-Host "[download] $Message" }

if ($Stamp -notmatch '^\d{8}_\d{6}$') {
    throw "时间戳格式应为 yyyyMMdd_HHmmss，实际：$Stamp"
}
if (-not (Test-Path -LiteralPath $SshKey -PathType Leaf)) {
    throw "找不到 SSH 密钥：$SshKey"
}

$remoteRoot = '/opt/new-api/migration-backups'
$archiveName = "new-api-migration-$Stamp.tar.gz"
$localArchive = Join-Path $LocalBackupRoot $archiveName
$localChecksum = "$localArchive.sha256"
$localDir = Join-Path $LocalBackupRoot $Stamp

New-Item -ItemType Directory -Force -Path $LocalBackupRoot | Out-Null

Write-Step "下载 $archiveName"
& scp -i $SshKey "$($OldUser)@$($OldServer):$remoteRoot/$archiveName" $localArchive
if ($LASTEXITCODE -ne 0) { throw "下载压缩包失败，退出码：$LASTEXITCODE" }

Write-Step '下载 SHA256'
& scp -i $SshKey "$($OldUser)@$($OldServer):$remoteRoot/$archiveName.sha256" $localChecksum
if ($LASTEXITCODE -ne 0) { throw "下载校验文件失败，退出码：$LASTEXITCODE" }

Write-Step '校验 SHA256'
$expected = ((Get-Content -LiteralPath $localChecksum -Raw).Trim() -split '\s+')[0].ToLowerInvariant()
$actual = (Get-FileHash -LiteralPath $localArchive -Algorithm SHA256).Hash.ToLowerInvariant()
if ($expected -ne $actual) {
    throw "SHA256 不一致：expected=$expected actual=$actual"
}

if (Test-Path -LiteralPath $localDir) {
    Remove-Item -LiteralPath $localDir -Recurse -Force
}

Write-Step "解压到 $LocalBackupRoot"
& tar -xzf $localArchive -C $LocalBackupRoot
if ($LASTEXITCODE -ne 0) { throw "解压失败，退出码：$LASTEXITCODE" }

foreach ($name in @('.env', 'docker-compose.yml', 'new-api.sql.gz', 'data.tar.gz', 'SHA256SUMS')) {
    $path = Join-Path $localDir $name
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
        throw "解压后缺少文件：$path"
    }
}

Write-Step '本地文件清单'
Get-ChildItem -LiteralPath $localDir | Select-Object Name, Length, LastWriteTime

Write-Host ''
Write-Host "备份目录：$localDir"
Write-Host "下一步：03-upload-to-new-server.ps1 -Stamp $Stamp -ReleaseDir <发布包目录>"