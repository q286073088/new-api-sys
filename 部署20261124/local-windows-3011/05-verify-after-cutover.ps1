# 运行位置：Windows 本地（管理员 PowerShell）
# 作用：迁移完成后一次性核对新主节点、WireGuard、本地 3011 与旧节点状态
#Requires -RunAsAdministrator
[CmdletBinding()]
param(
    [string]$NewServer = '106.53.41.85',
    [string]$NewUser = 'ubuntu',
    [string]$NewSshKey = 'C:\Users\Administrator\.ssh\codex_106_53_41_85_ed25519',
    [string]$OldServer = '47.107.87.180',
    [string]$OldUser = 'root',
    [string]$OldSshKey = 'C:\Users\Administrator\.ssh\codex_47_107_87_180_ed25519',
    [string]$ContainerName = 'new-api-remote-new-api-1',
    [string]$ExpectedVersion = 'features-20261124-175944481',
    [string]$PublicUrl = 'https://api.yunyoute.com/api/status',
    [switch]$SkipOldServer,
    [switch]$SkipPublicCheck
)

$ErrorActionPreference = 'Stop'

$results = [System.Collections.Generic.List[object]]::new()

function Add-Result {
    param([string]$Name, [bool]$Passed, [string]$Detail)

    $results.Add([pscustomobject]@{ Check = $Name; Passed = $Passed; Detail = $Detail })
    $label = if ($Passed) { 'PASS' } else { 'FAIL' }
    Write-Host ("[{0}] {1} - {2}" -f $label, $Name, $Detail)
}

function Invoke-Remote {
    param([string]$Key, [string]$Target, [string]$Script)

    $b64 = [Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes($Script))
    $output = & ssh -i $Key -o BatchMode=yes $Target "echo $b64 | base64 -d | bash" 2>&1
    return [pscustomobject]@{ ExitCode = $LASTEXITCODE; Output = ($output -join "`n") }
}

Write-Host '=== 1. 新主节点 ==='
$status = Invoke-Remote -Key $NewSshKey -Target "$NewUser@$NewServer" -Script 'curl -fsS --max-time 8 http://127.0.0.1:3011/api/status'
Add-Result -Name '新主节点 /api/status' -Passed ($status.ExitCode -eq 0) -Detail $status.Output.Substring(0, [Math]::Min(120, $status.Output.Length))

$containers = Invoke-Remote -Key $NewSshKey -Target "$NewUser@$NewServer" -Script @"
set -e
cd /home/ubuntu/new-api
sudo docker compose --project-name new-api --env-file .env -f docker-compose.yml -f docker-compose.override.yml ps --format '{{.Service}} {{.State}}'
"@
$containerText = $containers.Output
$appUp = $containerText -match 'new-api running'
$dbUp = $containerText -match 'mysql running'
$redisUp = $containerText -match 'redis running'
Add-Result -Name '新主节点三容器运行' -Passed ($containers.ExitCode -eq 0 -and $appUp -and $dbUp -and $redisUp) -Detail ($containerText -replace "`n", '; ')

$ports = Invoke-Remote -Key $NewSshKey -Target "$NewUser@$NewServer" -Script @"
set -e
sudo ss -lntp | grep -E ':3306|:6379|:3011' || true
"@
$portText = $ports.Output
Add-Result -Name 'MySQL/Redis 仅绑定 10.66.0.1' -Passed ($portText -match '10\.66\.0\.1:3306' -and $portText -match '10\.66\.0\.1:6379') -Detail (($portText -split "`n" | Where-Object { $_ -match ':3306|:6379' }) -join '; ')

$publicDb = Invoke-Remote -Key $NewSshKey -Target "$NewUser@$NewServer" -Script @"
sudo ss -lntp | grep -E '(0\.0\.0\.0|\[::\]):3306' || true
"@
Add-Result -Name '公网 3306 未监听' -Passed ([string]::IsNullOrWhiteSpace($publicDb.Output)) -Detail 'no 0.0.0.0:3306'

$nodeInfo = Invoke-Remote -Key $NewSshKey -Target "$NewUser@$NewServer" -Script @"
set -e
cd /home/ubuntu/new-api
sudo docker compose --project-name new-api --env-file .env -f docker-compose.yml -f docker-compose.override.yml exec -T new-api sh -c 'echo \$NODE_TYPE; echo \$NODE_NAME; echo \$VERSION'
"@
$nodeLines = @($nodeInfo.Output -split "`n" | ForEach-Object { $_.Trim() } | Where-Object { $_ })
$nodeType = if ($nodeLines.Count -ge 1) { $nodeLines[0] } else { "" }
$nodeName = if ($nodeLines.Count -ge 2) { $nodeLines[1] } else { "" }
$version = if ($nodeLines.Count -ge 3) { $nodeLines[2] } else { "" }
Add-Result -Name '新主节点角色' -Passed ($nodeType -eq 'master') -Detail "NODE_TYPE=$nodeType NODE_NAME=$nodeName VERSION=$version"

$counts = Invoke-Remote -Key $NewSshKey -Target "$NewUser@$NewServer" -Script @"
set -e
cd /home/ubuntu/new-api
set -a; . ./.env; set +a
sudo docker compose --project-name new-api --env-file .env -f docker-compose.yml -f docker-compose.override.yml exec -T -e MYSQL_PWD="\$MYSQL_APP_PASSWORD" mysql mysql -unewapi -hmysql -P3306 -Dnew-api -Nse "SELECT CONCAT('tables=',COUNT(*)) FROM information_schema.tables WHERE table_schema='new-api'; SELECT CONCAT('users=',COUNT(*)) FROM users; SELECT CONCAT('channels=',COUNT(*)) FROM channels; SELECT CONCAT('tokens=',COUNT(*)) FROM tokens;"
"@
$countText = (@($counts.Output -split "`n" | ForEach-Object { $_.Trim() } | Where-Object { $_ })) -join ' '
Add-Result -Name '数据库内容' -Passed ($counts.ExitCode -eq 0 -and $countText -match 'users=\d+' -and $countText -notmatch 'users=0') -Detail $countText

Write-Host '=== 2. 本地 WireGuard 与 3011 ==='
$wgText = (@(& 'C:\Program Files\WireGuard\wg.exe' show 2>&1) -join "`n")
$wgOk = $LASTEXITCODE -eq 0 -and $wgText -match '10\.66\.0\.2'
Add-Result -Name '本地 WireGuard 已建立' -Passed $wgOk -Detail ((@($wgText -split "`n" | Select-Object -First 4)) -join '; ')

$endpointOk = $wgText -match '106\.53\.41\.85:51820'
Add-Result -Name 'Endpoint 指向新主节点' -Passed $endpointOk -Detail '106.53.41.85:51820'

$dbReachable = Test-NetConnection -ComputerName '10.66.0.1' -Port 3306 -InformationLevel Quiet -WarningAction SilentlyContinue
Add-Result -Name '本地可连 10.66.0.1:3306' -Passed $dbReachable -Detail 'TCP 3306'

try {
    $response = Invoke-WebRequest -Uri 'http://127.0.0.1:3011/api/status' -UseBasicParsing -TimeoutSec 8
    Add-Result -Name '本地 3011 /api/status' -Passed ($response.StatusCode -eq 200) -Detail "HTTP $($response.StatusCode)"
}
catch {
    Add-Result -Name '本地 3011 /api/status' -Passed $false -Detail $_.Exception.Message
}

$localEnv = (@(& docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' $ContainerName 2>&1) -join "`n")
$localType = ([regex]::Match($localEnv, '(?m)^NODE_TYPE=(.+)$')).Groups[1].Value.Trim()
$dsn = ([regex]::Match($localEnv, '(?m)^SQL_DSN=(.+)$')).Groups[1].Value.Trim()
$dsnMasked = $dsn -replace ':[^:@]+@', ':***@'
$dsnOk = $dsn -match '10\.66\.0\.1:3306' -and $dsn -notmatch '47\.107\.87\.180'
Add-Result -Name '本地仍为 slave 且 DSN 指向新主库' -Passed ($localType -eq 'slave' -and $dsnOk) -Detail "NODE_TYPE=$localType SQL_DSN=$dsnMasked"

Write-Host '=== 3. 公网入口 ==='
if ($SkipPublicCheck) {
    Write-Host '[SKIP] 公网入口检查已跳过'
}
else {
    try {
        $public = Invoke-WebRequest -Uri $PublicUrl -UseBasicParsing -TimeoutSec 15
        $publicVersion = [string]$public.Headers['X-New-Api-Version']
        Add-Result -Name '公网 /api/status 返回 200' -Passed ($public.StatusCode -eq 200) -Detail "HTTP $($public.StatusCode) $PublicUrl"
        Add-Result -Name '公网版本为新镜像' -Passed ($publicVersion.Trim() -eq $ExpectedVersion) -Detail "X-New-Api-Version=$publicVersion 期望=$ExpectedVersion"
    }
    catch {
        Add-Result -Name '公网 /api/status 返回 200' -Passed $false -Detail $_.Exception.Message
    }
}

Write-Host '=== 4. 本地日志不含旧 IP ==='
$logs = (@(& docker logs --tail 300 $ContainerName 2>&1) -join "`n")
Add-Result -Name '最近 300 行无旧 IP' -Passed ($logs -notmatch '47\.107\.87\.180') -Detail 'docker logs --tail 300'

if (-not $SkipOldServer) {
    Write-Host '=== 5. 旧主节点 ==='
    $old = Invoke-Remote -Key $OldSshKey -Target "$OldUser@$OldServer" -Script @"
set -e
cd /opt/new-api
docker compose --project-name new-api --env-file .env -f docker-compose.yml -f docker-compose.override.yml ps --format '{{.Service}} {{.State}}' || true
"@
    $oldText = $old.Output
    Add-Result -Name '旧主节点应用已停止' -Passed ($oldText -notmatch 'new-api running') -Detail ($oldText -replace "`n", '; ')
}

Write-Host ''
Write-Host '=== 汇总 ==='
$passed = ($results | Where-Object { $_.Passed }).Count
$total = $results.Count
Write-Host "通过：$passed / $total"

$failed = @($results | Where-Object { -not $_.Passed })
if ($failed.Count -gt 0) {
    Write-Host '未通过：'
    foreach ($item in $failed) { Write-Host " - $($item.Check)：$($item.Detail)" }
    exit 1
}
Write-Host '全部检查通过'
