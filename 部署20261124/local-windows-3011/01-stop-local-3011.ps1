# 运行位置：Windows 本地
# 作用：迁移前停止本地 3011 的 new-api 容器，确保旧库在最终备份后不再被写入
[CmdletBinding()]
param(
    [string]$ContainerName = 'new-api-remote-new-api-1'
)

$ErrorActionPreference = 'Stop'

function Write-Step { param([string]$Message) Write-Host "[stop-local] $Message" }

if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
    throw '找不到 docker，请先启动 Docker Desktop'
}

$state = & docker inspect --format '{{.State.Status}}' $ContainerName 2>$null
if ($LASTEXITCODE -ne 0) {
    throw "找不到容器：$ContainerName"
}

if ($state -eq 'running') {
    Write-Step "停止 $ContainerName"
    & docker stop $ContainerName | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "停止失败，退出码：$LASTEXITCODE" }
}
else {
    Write-Step "$ContainerName 当前状态为 $state，无需停止"
}

$finalState = & docker inspect --format '{{.State.Status}}' $ContainerName
Write-Step "当前状态：$finalState"
Write-Host '本地 Redis（new-api-remote-redis-1）保持运行，未做改动'