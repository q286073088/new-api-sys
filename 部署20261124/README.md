# new-api 主节点迁移：47.107.87.180 → 106.53.41.85

本目录只服务这一套部署：旧阿里云主节点 `47.107.87.180`、新腾讯云主节点 `106.53.41.85`、本地 3011 从节点。
不涉及另一套 new-api，也不涉及 `D:\AI\Antigravity\new-api-sys` 的 3180 预览环境。

## 0. 迁移后的结构

| 角色 | 位置 | 说明 |
| --- | --- | --- |
| 公网入口 | 旧服务器 nginx（保留） | `api.yunyoute.com` 仍解析到 `47.107.87.180`，只把 upstream 从 `127.0.0.1:3011` 改为 `106.53.41.85:3011` |
| 主节点 | 新服务器 `106.53.41.85` | `/home/ubuntu/new-api`，容器 `new-api-new-api-1`，`master`，端口 `3011` |
| 数据库 | 新服务器 MySQL 容器 | 只监听 WireGuard `10.66.0.1:3306`，不暴露公网 |
| WireGuard | 新服务器 `wg0` | 服务端 `10.66.0.1/24`，UDP `51820`，Windows 客户端 `10.66.0.2/32` |
| 本地 3011 | Windows `D:\AI\github\new-api` | `slave`，`SQL_DSN` 仍是 `10.66.0.1:3306`，配置文件不用改，只换隧道 |

关键结论：

- 本地 `SQL_DSN` 不变，因为新主节点继续使用 `10.66.0.1`。
- 旧服务器不恢复旧 Compose 文件，新主节点由脚本重新生成标准 Compose。
- 新主节点使用最新发布包镜像 `new-api-3011-features:20261124-175944481`，不拉官方 `latest`。
- 旧服务器默认停机，不做备用节点。

## 1. 迁移前必须确认

1. 腾讯云安全组放行：
   - `UDP 51820`，来源为 Windows 公网出口（当前 `14.155.96.31`；宽带换 IP 后要同步改，不确定时先放 `0.0.0.0/0`，迁移完收紧）。
   - `TCP 3011`，来源至少包含 `47.107.87.180/32`（旧 nginx 回源）和办公 IP。
   - 不要对公网放行 `3306`、`6379`。
2. 新服务器 SSH：`ubuntu@106.53.41.85`，密钥 `C:\Users\Administrator\.ssh\codex_106_53_41_85_ed25519`，可免密 `sudo`。
3. 旧服务器 SSH：`root@47.107.87.180`，密钥 `C:\Users\Administrator\.ssh\codex_47_107_87_180_ed25519`。
4. 发布包已生成：`D:\AI\Antigravity\new-api-sys\build\releases\aliyun-features-20261124-175944481`。
5. 选择维护窗口：迁移期间主站不可用，支付/充值回调可能失败。

## 2. 执行顺序

除标注旧服务器/新服务器外，命令都在 Windows PowerShell 7 执行。

### 步骤 1：停止本地 3011 从节点

```powershell
cd 'D:\AI\Antigravity\new-api-sys\部署20261124\local-windows-3011'
pwsh -NoProfile -File .\01-stop-local-3011.ps1
```

只停应用容器，本地 Redis 不动。

### 步骤 2：旧服务器备份（会停掉旧主节点应用）

上传脚本到旧服务器：

```powershell
scp -i C:\Users\Administrator\.ssh\codex_47_107_87_180_ed25519 `
  -r 'D:\AI\Antigravity\new-api-sys\部署20261124\old-server-47.107.87.180' `
  root@47.107.87.180:/root/
```

旧服务器执行：

```bash
bash /root/old-server-47.107.87.180/01-backup-old-master.sh
```

脚本会：停止 new-api 并取消自动重启 → 用 root 导出 new-api 库 → 打包 /opt/new-api/data → 复制 .env、Compose、部署配置快照 → 生成 manifest.txt、SHA256SUMS。

备份目录（手动下载这里）：

```
/opt/new-api/migration-backups/<YYYYMMDD_HHMMSS>/
```

| 文件 | 说明 |
| --- | --- |
| `new-api.sql.gz` | 完整数据库（63 张表，含 routines/events/triggers） |
| `data.tar.gz` | `/opt/new-api/data` |
| `.env` | 生产环境变量（含密码，注意保管） |
| `docker-compose.yml` / `docker-compose.override.yml` | 旧 Compose |
| `deployment-snapshot/` | `.new-api-deployment/<id>/` 冻结配置 |
| `container-env.txt` | 容器环境变量，敏感值已打码 |
| `manifest.txt` | 表数、users/channels/tokens 行数 |
| `SHA256SUMS` | 目录内文件校验值 |

同级整包：

```
/opt/new-api/migration-backups/new-api-migration-<YYYYMMDD_HHMMSS>.tar.gz
/opt/new-api/migration-backups/new-api-migration-<YYYYMMDD_HHMMSS>.tar.gz.sha256
```

### 步骤 3：下载备份到本地并校验

把上一步输出的时间戳填进 `-Stamp`（格式 `yyyyMMdd_HHmmss`）：

```powershell
cd 'D:\AI\Antigravity\new-api-sys\部署20261124\local-windows-3011'
pwsh -NoProfile -File .\02-download-backup.ps1 -Stamp 20261124_201500
```

结果：

- 压缩包：`D:\AI\github\new-api\migration-backups\new-api-migration-<Stamp>.tar.gz`
- 解压目录：`D:\AI\github\new-api\migration-backups\<Stamp>\`

脚本会校验 .sha256，并检查 .env、new-api.sql.gz、data.tar.gz、SHA256SUMS 是否存在。

### 步骤 4：上传到新服务器

```powershell
cd 'D:\AI\Antigravity\new-api-sys\部署20261124\local-windows-3011'
pwsh -NoProfile -File .\03-upload-to-new-server.ps1 `
  -Stamp 20261124_201500 `
  -ReleaseDir 'D:\AI\Antigravity\new-api-sys\build\releases\aliyun-features-20261124-175944481'
```

远端布局：

```
/home/ubuntu/new-api/
├── migration-backups/<Stamp>/
├── migration-backups/new-api-migration-<Stamp>.tar.gz
├── releases/aliyun-features-20261124-175944481/
└── scripts/
```

手动上传也必须保持这个布局。

### 步骤 5：新服务器建立 WireGuard

新服务器执行：

```bash
sudo bash /home/ubuntu/new-api/scripts/01-setup-wireguard.sh
```

生成 wg0：10.66.0.1/24、UDP 51820、Windows peer 10.66.0.2/32。
Windows 客户端配置复制到 /home/ubuntu/client-windows.conf（属主 ubuntu，权限 600）。

### 步骤 6：新服务器恢复主节点

新服务器执行：

```bash
sudo bash /home/ubuntu/new-api/scripts/02-restore-new-master.sh \
  --backup-dir /home/ubuntu/new-api/migration-backups/20261124_201500 \
  --release-dir /home/ubuntu/new-api/releases/aliyun-features-20261124-175944481
```

脚本按顺序做：

1. 校验备份 SHA256SUMS。
2. 校验 MYSQL_APP_PASSWORD、SESSION_SECRET、CRYPTO_SECRET 与本地 3011 一致（只比 SHA256，不打印明文）。
3. 恢复 .env 和 /data，生成 docker-compose.yml 与 docker-compose.override.yml。
4. docker load 发布包镜像，核对 release.json 的 ImageID，设置 pull_policy: never。
5. 启动 MySQL/Redis，确认新库为空后导入 SQL，核对表数与 users 行数。
6. 启动 master，轮询 /api/status，核对 NODE_TYPE=master 与 X-New-Api-Version。
7. 检查 10.66.0.1:3306、10.66.0.1:6379 已监听，公网 3306 未监听。
8. 安装每日 03:00 备份 cron，保留 14 天：/home/ubuntu/new-api/bin/backup-mysql.sh。

成功标志：最后输出"新主节点就绪"，并给出表数、users/channels/tokens。

### 步骤 7：取回新的 WireGuard 客户端配置

```powershell
scp -i C:\Users\Administrator\.ssh\codex_106_53_41_85_ed25519 `
  ubuntu@106.53.41.85:/home/ubuntu/client-windows.conf `
  'D:\AI\github\new-api\client-windows.new.conf'
```

应为：Address = 10.66.0.2/32、Endpoint = 106.53.41.85:51820、AllowedIPs = 10.66.0.1/32。

### 步骤 8：旧服务器 nginx 入口切到新主节点

先试运行：

```bash
bash /root/old-server-47.107.87.180/04-old-nginx-to-new-master.sh --dry-run
```

确认只包含 api.yunyoute.com.conf 和 api-yunyoute-com-proxy.conf，再执行：

```bash
bash /root/old-server-47.107.87.180/04-old-nginx-to-new-master.sh
```

脚本会备份 /etc/nginx 到 /opt/new-api/migration-backups/nginx-<时间戳>.tar.gz，把 upstream 改为 http://106.53.41.85:3011，nginx -t 通过后 reload，并请求 /api/status 验证。

注意：api.yunyoute.cn.conf 也写了 127.0.0.1:3011，但该域名解析到别的机器，本脚本不改它。

### 步骤 9：本地 3011 切换到新隧道

管理员 PowerShell：

```powershell
cd 'D:\AI\Antigravity\new-api-sys\部署20261124\local-windows-3011'
pwsh -NoProfile -File .\04-switch-local-3011.ps1 -Stamp 20261124_201500
```

脚本会：

- 校验新配置是 10.66.0.2/32、Endpoint=106.53.41.85:51820、不含旧 IP。
- 校验 current.compose.json 的 SQL_DSN 仍是 10.66.0.1:3306。
- 校验本地 .env.remote 三个密钥与备份 .env 一致。
- 备份旧 client-windows.conf，安装新隧道，测试 10.66.0.1:3306。
- docker restart new-api-remote-new-api-1（不重建、不换镜像）。

### 步骤 10：统一验证

```powershell
cd 'D:\AI\Antigravity\new-api-sys\部署20261124\local-windows-3011'
pwsh -NoProfile -File .\05-verify-after-cutover.ps1
```

检查：新主节点三容器、端口绑定、master 角色、库表数与 users、WireGuard 端点、本地 3011、公网 /api/status 与版本、本地日志无旧 IP、旧主节点应用已停。全部通过才返回 0。

## 3. 回滚

1. 只回滚本地 3011：把 D:\AI\github\new-api\client-windows.conf.bak.<时间戳> 复制回 client-windows.conf，用 wireguard.exe /uninstalltunnelservice client-windows 后 /installtunnelservice 重装，再 docker restart new-api-remote-new-api-1。
2. 回滚公网入口：tar -xzf /opt/new-api/migration-backups/nginx-<时间戳>.tar.gz -C /etc && nginx -t && systemctl reload nginx。
3. 回滚整套主节点（旧库未被改动，可直接用）：

   ```bash
   cd /opt/new-api
   docker update --restart=unless-stopped new-api-new-api-1 new-api-mysql-1 new-api-redis-1
   docker compose --project-name new-api --env-file .env -f docker-compose.yml -f docker-compose.override.yml up -d
   tar -xzf /opt/new-api/migration-backups/nginx-<时间戳>.tar.gz -C /etc && nginx -t && systemctl reload nginx
   ```

   然后 Windows 装回旧隧道配置，docker restart new-api-remote-new-api-1。

4. 新服务器重来：cd /home/ubuntu/new-api && sudo docker compose down -v（会删新库，确认后再做），再重跑 02-restore-new-master.sh。

## 4. 可选，不默认执行

- 旧服务器继续在线做 slave 备用：先跑新服务器 03-add-old-standby-peer.sh 取公钥，再跑旧服务器 03-old-server-standby.sh --new-server-public-key <公钥>。会新建 wg1（10.67.0.0/24，UDP 51821），旧机本地 MySQL 必须保持停止。
- 以后把 DNS 直接指向 106.53.41.85：需在新服务器装 nginx，迁移 /etc/nginx/conf.d、snippets、/etc/letsencrypt、/etc/nginx/ssl，再改 A 记录；本次不包含。
- 旧服务器稳定后不再需要旧 wg0：systemctl disable --now wg-quick@wg0。

## 5. 脚本清单

| 文件 | 运行位置 | 作用 |
| --- | --- | --- |
| `old-server-47.107.87.180/01-backup-old-master.sh` | 旧服务器 root | 停应用、导库、打包 data、生成校验 |
| `old-server-47.107.87.180/02-stop-old-master.sh` | 旧服务器 root | 停旧主节点三容器并取消自动重启 |
| `old-server-47.107.87.180/03-old-server-standby.sh` | 旧服务器 root | 可选：旧机做 slave 备用 |
| `old-server-47.107.87.180/04-old-nginx-to-new-master.sh` | 旧服务器 root | nginx 入口改指新主节点，可 --dry-run |
| `new-server-106.53.41.85/01-setup-wireguard.sh` | 新服务器 sudo | 建 wg0 与 Windows 客户端配置 |
| `new-server-106.53.41.85/02-restore-new-master.sh` | 新服务器 sudo | 恢复数据、建 Compose、导库、启动 master、装备份 cron |
| `new-server-106.53.41.85/03-add-old-standby-peer.sh` | 新服务器 sudo | 可选：wg1 与旧机备用 peer |
| `local-windows-3011/01-stop-local-3011.ps1` | Windows | 停本地 3011 |
| `local-windows-3011/02-download-backup.ps1` | Windows | 下载并校验备份 |
| `local-windows-3011/03-upload-to-new-server.ps1` | Windows | 上传备份、发布包、脚本 |
| `local-windows-3011/04-switch-local-3011.ps1` | Windows 管理员 | 换隧道并重启本地容器 |
| `local-windows-3011/05-verify-after-cutover.ps1` | Windows 管理员 | 一次性验证并汇总 |