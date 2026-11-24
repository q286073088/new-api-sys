# 运行位置：Windows 本地
# 作用：上传 3 样东西到新主节点 106.53.41.85：
#       1) 迁移包 new-api-migration-<Stamp>.tar.gz 和已解压目录
#       2) 发布包（含 new-api-image.tar、release.json）
#       3) 新服务器脚本
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$Stamp,

    [Parameter(Mandatory = $true)]
    [string]$ReleaseDir,

    [string]$NewServer = '106.53.41.85',

    [string]$NewUser = 'ubuntu',

    [string]$SshKey = 'C:\Users\Administrator\.ssh\codex_106_53_41_85_ed25519',

    [string]$LocalBackupRoot = 'D:\AI\github\new-api\migration-backups',

    [string]$ScriptRoot = 'D:\AI\Antigravity\new-api-sys\部署20261124',

    [string]$RemoteAppDir = '/home/ubuntu/new-api'
)

$ErrorActionPreference = 'Stop'

function Write-Step { param([string]$Message) Write-Host "[upload] $Message" }

function Invoke-Scp {
    param([string[]]$Arguments)

    & scp -i $SshKey @Arguments
    if ($LASTEXITCODE -ne 0) { throw "scp 失败，退出码：$LASTEXITCODE" }
}

function Invoke-RemoteBash {
    param([string]$Script)

    $b64 = [Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes($Script))
    $output = & ssh -i $SshKey "$NewUser@$NewServer" "echo $b64 | base64 -d | bash" 2>&1
    if ($LASTEXITCODE -ne 0) {
        throw ("远端命令失败，退出码：$LASTEXITCODE`n" + ($output -join "`n"))
    }
    return $output
}

if ($Stamp -notmatch '^\d{8}_\d{6}$') {
    throw "时间戳格式应为 yyyyMMdd_HHmmss，实际：$Stamp"
}
if (-not (Test-Path -LiteralPath $SshKey -PathType Leaf)) {
    throw "找不到 SSH 密钥：$SshKey"
}

$localDir = Join-Path $LocalBackupRoot $Stamp
$archive = Join-Path $LocalBackupRoot "new-api-migration-$Stamp.tar.gz"
foreach ($path in @($localDir, $archive)) {
    if (-not (Test-Path -LiteralPath $path)) {
        throw "找不到本地备份：$path，请先执行 02-download-backup.ps1"
    }
}

$releaseDirFull = (Resolve-Path -LiteralPath $ReleaseDir).Path
foreach ($name in @('new-api-image.tar', 'release.json')) {
    if (-not (Test-Path -LiteralPath (Join-Path $releaseDirFull $name) -PathType Leaf)) {
        throw "发布包缺少文件：$name（目录 $releaseDirFull）"
    }
}
$releaseName = Split-Path -Leaf $releaseDirFull

$serverScripts = Join-Path $ScriptRoot 'new-server-106.53.41.85'
if (-not (Test-Path -LiteralPath $serverScripts -PathType Container)) {
    throw "找不到新服务器脚本目录：$serverScripts"
}

Write-Step '创建远端目录'
Invoke-RemoteBash @"
set -e
mkdir -p '$RemoteAppDir/migration-backups' '$RemoteAppDir/releases' '$RemoteAppDir/scripts'
"@ | Out-Null

Write-Step '上传迁移压缩包'
Invoke-Scp @("$archive", "$NewUser@${NewServer}:$RemoteAppDir/")

Write-Step '上传迁移目录'
Invoke-Scp @('-r', $localDir, "$NewUser@${NewServer}:$RemoteAppDir/migration-backups/")

Write-Step "上传发布包：$releaseName"
Invoke-Scp @('-r', $releaseDirFull, "$NewUser@${NewServer}:$RemoteAppDir/releases/")

Write-Step '上传新服务器脚本'
foreach ($file in Get-ChildItem -LiteralPath $serverScripts -File) {
    Invoke-Scp @($file.FullName, "$NewUser@${NewServer}:$RemoteAppDir/scripts/")
}

Write-Step '远端整理'
$listing = Invoke-RemoteBash @"
set -e
cd '$RemoteAppDir'
chmod +x scripts/*.sh
echo '--- app dir ---'
ls -lah
echo '--- migration backup ---'
ls -lah 'migration-backups/$Stamp'
echo '--- release ---'
ls -lah 'releases/$releaseName'
"@
$listing | ForEach-Object { Write-Host $_ }

Write-Host ''
Write-Host "远端迁移目录：$RemoteAppDir/migration-backups/$Stamp"
Write-Host "远端发布目录：$RemoteAppDir/releases/$releaseName"
Write-Host "下一步：ssh 到新服务器执行 scripts/02-restore-new-master.sh"