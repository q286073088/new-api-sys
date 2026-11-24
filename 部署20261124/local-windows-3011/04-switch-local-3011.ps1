# 运行位置：Windows 本地（管理员 PowerShell）
# 作用：切换本地 3011 使用的 WireGuard 隧道到新主节点 106.53.41.85
# 关键点：
#   - 本地 SQL_DSN 仍是 10.66.0.1:3306，不需要改配置文件
#   - 只替换 WireGuard 隧道（新服务器生成了新密钥），不重建容器镜像
#   - 只 docker restart 现有容器，保留当前运行镜像与全部环境变量
#Requires -RunAsAdministrator
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$Stamp,

    [string]$NewConfigPath = 'D:\AI\github\new-api\client-windows.new.conf',

    [string]$TunnelName = 'client-windows',

    [string]$ContainerName = 'new-api-remote-new-api-1',

    [string]$NewServerIp = '106.53.41.85',

    [int]$WireGuardPort = 51820,

    [string]$BackupEnvPath = '',

    [switch]$SkipSecretCheck
)

$ErrorActionPreference = 'Stop'

function Write-Step { param([string]$Message) Write-Host "[switch-local] $Message" }

function Get-DotEnvValue {
    param([string]$Path, [string]$Name)

    $pattern = '^\s*' + [regex]::Escape($Name) + '\s*=\s*(.*)$'
    foreach ($line in Get-Content -LiteralPath $Path) {
        if ($line -match $pattern) {
            $value = $Matches[1].Trim()
            if ($value.Length -ge 2 -and (
                ($value.StartsWith('"') -and $value.EndsWith('"')) -or
                ($value.StartsWith("'") -and $value.EndsWith("'"))
            )) {
                $value = $value.Substring(1, $value.Length - 2)
            }
            return $value
        }
    }
    throw "文件 $Path 中缺少变量 $Name"
}

if ($Stamp -notmatch '^\d{8}_\d{6}$') {
    throw "时间戳格式应为 yyyyMMdd_HHmmss，实际：$Stamp"
}

if ([string]::IsNullOrWhiteSpace($BackupEnvPath)) {
    $BackupEnvPath = Join-Path 'D:\AI\github\new-api\migration-backups' "$Stamp\.env"
}

$envFile = 'D:\AI\github\new-api\.env.remote'
$canonicalConfig = 'D:\AI\github\new-api\client-windows.conf'

foreach ($path in @($envFile, $NewConfigPath)) {
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
        throw "找不到文件：$path"
    }
}

if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
    throw '找不到 docker，请先启动 Docker Desktop'
}

$wireGuardExe = 'C:\Program Files\WireGuard\wireguard.exe'
if (-not (Test-Path -LiteralPath $wireGuardExe -PathType Leaf)) {
    $cmd = Get-Command wireguard.exe -ErrorAction SilentlyContinue
    if ($null -eq $cmd) { throw "找不到 WireGuard：$wireGuardExe" }
    $wireGuardExe = $cmd.Source
}

Write-Step '校验新 WireGuard 配置'
$configText = Get-Content -LiteralPath $NewConfigPath -Raw
$expectedEndpoint = '{0}:{1}' -f $NewServerIp, $WireGuardPort

if ($configText -notmatch '\[Interface\]') { throw '配置缺少 [Interface]' }
if ($configText -notmatch '\[Peer\]') { throw '配置缺少 [Peer]' }
if ($configText -notmatch '(?m)^\s*Address\s*=\s*10\.66\.0\.2/32') {
    throw '客户端地址不是 10.66.0.2/32'
}
if ($configText -notmatch '(?m)^\s*AllowedIPs\s*=\s*10\.66\.0\.1/32') {
    throw 'AllowedIPs 不是 10.66.0.1/32'
}
if ($configText -notmatch ('(?m)^\s*Endpoint\s*=\s*' + [regex]::Escape($expectedEndpoint))) {
    throw "Endpoint 不是 $expectedEndpoint"
}
if ($configText -match '47\.107\.87\.180') {
    throw '新配置仍包含旧服务器地址'
}

Write-Step '校验本地运行配置仍指向 10.66.0.1:3306'
$runtimeCompose = 'D:\AI\github\new-api\.new-api-deployment\slave-new-api\current.compose.json'
if (Test-Path -LiteralPath $runtimeCompose -PathType Leaf) {
    $runtimeText = Get-Content -LiteralPath $runtimeCompose -Raw
    if ($runtimeText -notmatch '10\.66\.0\.1:3306') {
        throw 'current.compose.json 中 SQL_DSN 不是 10.66.0.1:3306'
    }
    if ($runtimeText -match '47\.107\.87\.180') {
        throw 'current.compose.json 仍包含旧服务器地址'
    }
}
else {
    $composeText = Get-Content -LiteralPath 'D:\AI\github\new-api\docker-compose.remote.yml' -Raw
    if ($composeText -notmatch '10\.66\.0\.1:3306') {
        throw 'docker-compose.remote.yml 中 SQL_DSN 不是 10.66.0.1:3306'
    }
}

if (-not $SkipSecretCheck) {
    if (-not (Test-Path -LiteralPath $BackupEnvPath -PathType Leaf)) {
        throw "找不到旧主节点备份 .env：$BackupEnvPath（确认无误可加 -SkipSecretCheck）"
    }
    foreach ($name in @('MYSQL_APP_PASSWORD', 'SESSION_SECRET', 'CRYPTO_SECRET')) {
        $localValue = Get-DotEnvValue -Path $envFile -Name $name
        $oldValue = Get-DotEnvValue -Path $BackupEnvPath -Name $name
        if ($localValue -cne $oldValue) {
            throw "$name 与旧主节点备份不一致，已停止切换"
        }
    }
    Write-Step '数据库密码与共享密钥校验通过'
}

$state = & docker inspect --format '{{.State.Status}}' $ContainerName 2>$null
if ($LASTEXITCODE -ne 0) { throw "找不到本地容器：$ContainerName" }

$stampNow = Get-Date -Format 'yyyyMMdd_HHmmss'
if (Test-Path -LiteralPath $canonicalConfig -PathType Leaf) {
    $oldConfigBackup = '{0}.bak.{1}' -f $canonicalConfig, $stampNow
    Copy-Item -LiteralPath $canonicalConfig -Destination $oldConfigBackup -Force
    Write-Step "旧 WireGuard 配置已备份：$oldConfigBackup"
}

Copy-Item -LiteralPath $NewConfigPath -Destination $canonicalConfig -Force

$serviceName = 'WireGuardTunnel$' + $TunnelName
Write-Step "卸载旧隧道 $TunnelName"
$service = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
if ($null -ne $service) {
    if ($service.Status -ne 'Stopped') { Stop-Service -Name $serviceName -Force }
}
& $wireGuardExe /uninstalltunnelservice $TunnelName *> $null

Write-Step "安装新隧道 $TunnelName"
& $wireGuardExe /installtunnelservice $canonicalConfig
if ($LASTEXITCODE -ne 0) {
    throw "安装新 WireGuard 隧道失败；旧配置备份在 $canonicalConfig.bak.$stampNow"
}

Start-Sleep -Seconds 3
$running = $false
for ($attempt = 1; $attempt -le 20; $attempt++) {
    $service = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
    if ($null -ne $service -and $service.Status -eq 'Running') { $running = $true; break }
    Start-Sleep -Seconds 1
}
if (-not $running) { throw 'WireGuard 隧道未运行' }

Write-Step '测试新主节点 10.66.0.1:3306'
$reachable = $false
for ($attempt = 1; $attempt -le 15; $attempt++) {
    $reachable = Test-NetConnection -ComputerName '10.66.0.1' -Port 3306 -InformationLevel Quiet -WarningAction SilentlyContinue
    if ($reachable) { break }
    Start-Sleep -Seconds 2
}
if (-not $reachable) {
    throw '10.66.0.1:3306 不可达；先确认新服务器 MySQL 已启动并绑定 10.66.0.1'
}

Write-Step "重启本地容器 $ContainerName（不重建、不换镜像）"
& docker restart $ContainerName | Out-Null
if ($LASTEXITCODE -ne 0) { throw "docker restart 失败，退出码：$LASTEXITCODE" }

Write-Step '等待本地 3011 就绪'
$ready = $false
for ($attempt = 1; $attempt -le 60; $attempt++) {
    try {
        $response = Invoke-WebRequest -Uri 'http://127.0.0.1:3011/api/status' -UseBasicParsing -TimeoutSec 5
        if ($response.StatusCode -ge 200 -and $response.StatusCode -lt 300) { $ready = $true; break }
    }
    catch { Start-Sleep -Seconds 2 }
}
if (-not $ready) {
    & docker logs --tail=100 $ContainerName
    throw '本地 3011 未就绪'
}

Write-Step '本地 3011 已切到新主节点'
& docker inspect --format '{{.State.Status}} {{.Config.Image}}' $ContainerName