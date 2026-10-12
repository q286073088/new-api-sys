# 阿里云主节点自动备份与升级

每次修改代码后，在 Windows 执行 **`build-export.ps1`**，即可构建最新镜像并生成完整上传包。手动上传后，在服务器执行 **`bash manage.sh upgrade`**，保存旧镜像和主服务文件、升级主应用并检查版本。默认不备份数据库；需要自动备份 MySQL 时使用 **`bash manage.sh upgrade --backup`**。

阿里云是主节点，本地 3011 是从节点，共用 MySQL `new-api`。因此升级顺序是：**上传发布包 → 停本地从节点 → 云端自动备份并升级主节点 → 升级本地从节点**。新镜像保留 new-api / QuantumNous 的版权及项目标识。

## 已适配的服务器信息

| 项目 | 你的配置 |
| --- | --- |
| 系统 | Debian 13.6 64 位 |
| Docker Compose / Python | `5.4.0` / `3.13.5` |
| 主应用 | `new-api-new-api-1`，`3011:3000` |
| MySQL | `new-api-mysql-1`，`mysql:8.2`，`10.66.0.1:3306` |
| Redis | `new-api-redis-1`，`redis:7-alpine`，`10.66.0.1:6379` |

脚本使用现有 `docker compose` 和 Python 标准库，无需安装额外 Python 包。当前发布镜像是 Linux amd64；脚本会自动核对实际 CPU 架构，64 位系统本身并不代表一定是 amd64。

## 1. 每次更新代码后，一键构建并导出

在本地 **PowerShell 7** 执行：

```powershell
Set-Location 'D:\AI\Antigravity\new-api-sys'
pwsh -NoProfile -File '.\deploy\aliyun-master\build-export.ps1'
if ($LASTEXITCODE -ne 0) { throw '构建或导出失败' }

$bundle = (Get-Content -LiteralPath '.\build\releases\latest.txt' -Raw).Trim()
Write-Host $bundle
```

这一条脚本会安装锁定版本的前端依赖、重新编译前端和 Go 后端、构建 Linux amd64 镜像、校验编译版本，并导出镜像及升级脚本。使用当前工作区代码，包含已保存但未提交的修改；无需启动 3180 测试环境或连接生产数据库。

每次生成独立时间版本，默认输出到 `build/releases/aliyun-features-YYYYMMDD-HHMMSSfff/`。终端会打印完整路径和对应的服务器命令；最新一次成功输出的位置记录在 `build/releases/latest.txt`。构建失败时立即停止，保留上一份成功记录。

本机构建需要 Docker Desktop 的 Linux 容器模式、Go、Bun 和 Node.js 20.19 或更新版本。脚本会在需要时复用本机已有的新版 Node；也可通过 `-NodeDirectory 'D:\你的Node目录'` 指定。自定义输出位置使用 `-OutputRoot 'D:\new-api-releases'`。

生成后，手动上传终端输出的**整个发布目录**。下面是可选的 SCP 命令，也可以使用你常用的文件上传工具：

```powershell
$server = '你的SSH用户名@阿里云公网IP'
ssh $server 'mkdir -p /opt/new-api-releases'
if ($LASTEXITCODE -ne 0) { throw '服务器目录准备失败' }
scp -r "$bundle" "${server}:/opt/new-api-releases/"
if ($LASTEXITCODE -ne 0) { throw '上传失败' }
```

使用平时管理 Docker 的账号，确保能写入 `/opt/new-api-releases`；需要时使用 `sudo`。发布包按白名单生成，只包含 `new-api-image.tar`、`release.json`、`prepare-master.py`、`manage.sh` 和 `README.md`。

以后每次修改代码，重复本节同一条 `build-export.ps1` 命令即可。`export.ps1` 是打包已有镜像的底层脚本，不会重新编译源码；日常发布使用 `build-export.ps1`。

## 2. 停止本地 3011 从节点

安排维护时间，暂停新请求、充值和回调入口，等待已有请求及余额批量更新完成。服务器脚本只能停止云端主应用，共用数据库的本地从节点及其他写入进程需要先停止。

在上面的 **Windows PowerShell 7** 窗口继续执行：

```powershell
docker stop new-api-remote-new-api-1
if ($LASTEXITCODE -ne 0) { throw '停止从节点失败' }
```

本地不做备份，也无需运行 `prepare.ps1`。共享 MySQL 以及主节点 `/data` 由下一步在阿里云自动备份。云端成功后，固定的本地升级脚本会直接读取最新导出的镜像。

## 3. 在阿里云执行自动升级

SSH 登录阿里云，在本次上传目录中执行：

```bash
cd /opt/new-api-releases/aliyun-features-YYYYMMDD-HHMMSSfff
bash manage.sh upgrade
```

这里的 `manage.sh` 已经随包上传。使用 `bash` 执行，无需先 `chmod`。以上目录名以你本次生成的包为准；包内说明会自动填入对应版本。

脚本默认使用你提供的 `new-api-new-api-1` 和 `new-api-mysql-1`，自动完成：

1. 核对镜像校验值、架构、节点角色及 MySQL 目标；从现有容器的 Compose 标签读取真实项目、配置和环境文件，并比对运行中的配置。旧发布目录已不存在时，尝试从完整配置快照或项目原始 Compose、override 和 `.env` 恢复，并核对运行容器的配置指纹、挂载及网络。
2. 保存旧应用镜像及配置，加载本次定制镜像。沿用原数据库、Redis、密钥、数据挂载、项目名及端口。
3. 只重建并启动主应用，执行新版启动迁移；轮询 `/api/status`，最长等待 5 分钟，确认返回成功且版本与发布包一致。

以上为默认 `bash manage.sh upgrade` 的全部步骤。只有加上 `--backup` 时才在替换前插入下面 3 步：

4. 在 MySQL 容器内读取 `MYSQL_ROOT_PASSWORD` 或 `MYSQL_ROOT_PASSWORD_FILE` 并验证连接。无需手填密码，密码值不会放入宿主机命令参数或终端输出。
5. 只停止主应用，使用该 MySQL 8.2 容器自带的 `mysqldump` 备份完整 `new-api` 数据库，包含触发器、事件和存储过程。
6. 检查导出是否成功结束，记录 SHA256，核对四个钱包字段为 `BIGINT`，备份主应用 `/data`。

MySQL 和 Redis 容器继续使用原实例，不会被重建。主节点保留外部端口 **3011**。应用使用发布包内的精确镜像 ID，不会拉取官方 `latest`。升级覆盖配置只设置应用镜像、拉取策略、`NODE_TYPE=master` 和版本号，其他运行参数沿用线上配置。

实际运行所需的 Compose 配置保存在原项目目录下的 `.new-api-deployment/<准备编号>/`，你的服务器对应 `/opt/new-api/.new-api-deployment/`。这里使用已经解析变量的完整配置及独立的空环境文件，后续升级不再依赖旧发布目录中的环境文件。该目录由脚本管理；SQL、旧镜像及本次操作记录仍保存在发布目录中。

出现 `Upgrade succeeded: features-YYYYMMDD-HHMMSSfff` 才代表脚本完成。可以再查看：

```bash
bash manage.sh status
bash manage.sh logs
docker exec new-api-new-api-1 wget -qO- http://127.0.0.1:3000/api/status
```

通过原域名登录，检查用户、余额、渠道、充值记录和新增功能。使用原账号密码；连接原库成功时不会进入首次初始化向导。已成功运行同一镜像的情况下，重复执行 `upgrade` 只检查版本和状态，不会再次停机或备份。

如果想提前完成镜像加载和配置检查以缩短停机时间，可在第 2 步前执行 `bash manage.sh prepare`；之后仍执行同一条 `bash manage.sh upgrade`。

**备份开关：** 默认每次 `upgrade` **不备份数据库**，只保存旧应用镜像与配置快照，直接替换镜像。如果希望自动备份 MySQL 并复制 `/data`，在确认成功后才替换镜像，改用：

```bash
bash manage.sh upgrade --backup
```

使用 `--backup` 时，脚本会先停止主应用、导出完整 `new-api` 数据库并复制 `/data`，备份验证成功后才替换镜像。默认跳过备份时**不会**生成 SQL 和 `/data` 副本；升级前请自行确认已有最近一次可靠备份。该开关只影响接下来这一轮镜像替换，对后续 `stop` / `resume-existing` / `rollback` 无效。

## 4. 备份位置和失败处理

仅使用 `bash manage.sh upgrade --backup` 时才会生成数据库备份。备份保存在**阿里云服务器**的当前发布目录内：

```text
server-backup/<准备时间及编号>/
  previous-image.tar
  container.before.json
  compose-*.yml 或 compose-*.json
  environment-*.env（原配置有环境文件时）
  database-<备份时间及编号>/
    new-api.sql
    backup.json
    app-data/
```

成功后终端会打印 SQL 的完整路径，`deployment.json` 也记录实际路径。每次备份使用独立目录。配置和数据库备份包含私密信息，脚本将新建目录和文件权限限制为执行账号可访问。保留整个发布目录，它也是这个版本后续管理的入口。

镜像校验、数据库连接、目标匹配或配置检查失败时，不会停止主应用。数据库导出、钱包字段检查或 `/data` 备份失败时，不会切换镜像；若旧主应用原先在运行，脚本会尝试重新启动，并打印恢复结果。失败的 `.partial` 文件不算有效备份。

如果报 `couldn't find env file: ...旧发布目录.../environment-0.env`，说明容器的 Compose 标签仍指向已不存在的旧发布文件。将新版 `prepare-master.py` 覆盖到本次发布目录，再执行 `bash manage.sh upgrade`；镜像无需重新构建或上传。脚本会优先读取尚存的完整快照，否则读取原项目的 Compose、对应 override 和 `.env`。仅在配置与现有主容器匹配时继续，原配置已改变则停止并说明原因。

你当前保留的原始输入是 `/opt/new-api/docker-compose.yml`、`/opt/new-api/docker-compose.override.yml` 和 `/opt/new-api/.env`，正常情况下会自动找到。自定义文件名或需要明确指定时，可以执行：

```bash
bash manage.sh upgrade \
  --compose-file /opt/new-api/docker-compose.yml \
  --compose-file /opt/new-api/docker-compose.override.yml \
  --env-file /opt/new-api/.env
```

指定文件同样要通过一致性校验；这些参数只用于尚未生成 `deployment.json` 的准备阶段。后续使用普通 `bash manage.sh upgrade` 即可。

如果旧脚本在 Docker 29 上报 `Loaded image does not match the prepared release`，可能是 Docker 的 containerd 镜像存储返回 OCI 清单 ID，而发布信息记录的是配置 ID。本版会校验包内两者的哈希及引用关系，同时保存服务器实际使用的 ID，兼容后续重复执行。已确认的本次错误只需覆盖上传新版 `prepare-master.py` 后重试 `bash manage.sh upgrade`；无需修改 `release.json` 或重新上传镜像。

如果旧库的 `users.quota`、`used_quota`、`aff_quota`、`aff_history` 仍为 `INT`，脚本会保留 SQL 备份并停止升级，需要另外处理字段迁移。若主服务配置了独立 `LOG_SQL_DSN`，本脚本会停止准备，需要补充该日志库的备份方案。

新版已经启动后，迁移可能已经执行；此时如果健康检查失败，脚本会报错并保留现场，不自动恢复 SQL 或切回旧镜像。先执行 `bash manage.sh logs` 排查，并保持从节点停止。

只有**新版尚未启动**时，需要恢复原服务可执行：

```bash
bash manage.sh resume-existing
```

在 Windows 恢复原从节点使用 `docker start new-api-remote-new-api-1`。新版已经启动后，应先判断迁移状态。

## 5. 主节点成功后升级本地从节点

确认云端脚本成功，并且云端使用的版本就是本次导出的发布包。在本地 **PowerShell 7.4 或更新版本** 执行固定命令：

```powershell
pwsh -NoProfile -File 'D:\AI\Antigravity\new-api-sys\deploy\local-3011\upgrade.ps1'
```

脚本每次重新读取 `build/releases/latest.txt`，不使用旧终端变量或 `.local-tests/deploy-3011/latest.txt`。它不做本地备份，只更新应用并检查实际版本；已运行同一版本时直接返回。指定另一份已导出的包使用 `-BundleDirectory '发布包完整目录'`，只读检查使用 `-CheckOnly`。脚本无需随版本修改。

本地继续是 `NODE_TYPE=slave`，不重复执行主节点的数据库迁移及后台任务。主从确认正常后恢复业务入口。返利默认关闭，需要在生产后台设置比例和延期；「邀请返利结算」「邮件发送」在主节点执行，邮件还依赖已有 SMTP 配置。历史已成功充值不补发返利或通知，3180 测试库中的配置不会自动导入。

## 后续管理及回退

在阿里云发布目录使用 `bash manage.sh status`、`bash manage.sh logs`。后续应用更新继续使用该包或下一版本的覆盖配置，直接用原官方 `latest` 配置执行 `up` 会把镜像换回去。自定义容器名的用法为 `bash manage.sh upgrade 容器名 --mysql-container 数据库容器名`。

`bash manage.sh rollback` **只回退应用镜像，不恢复数据库**。本地镜像回退见源码目录的 `deploy/local-3011/README.md`。需要回退时先暂停主从写入，保留升级后的数据库备份，确认旧版本能使用当前数据库后再执行。原镜像备份位于本次快照的 `previous-image.tar`，可用 `docker image load --input <完整路径>` 重新加载。恢复旧 SQL 会覆盖备份后的充值和余额变动，应单独制定恢复步骤。

## 验证范围

一键构建导出已在 PowerShell **7.6.5**、Go **1.25.1**、Bun **1.3.14**、Node.js **24.19.0** 和 Docker **27.2.0** 下完整执行成功：前端与后端重新编译、Linux amd64 镜像构建、隔离容器版本检查及镜像导出均通过。已核对五文件发布包、镜像 SHA256、配置 ID 与 OCI 清单 ID 的关联、`manage.sh` 的 Linux 换行符及包内版本信息。本地从节点覆盖配置也已使用本次镜像完成只读 Compose 合并检查。记录保存在 `.local-tests/release-build-validation/`。

自动备份与镜像切换链路已使用 Python 3.12.4、Docker Compose **5.4.0**、MySQL **8.2.0** 验证。当前脚本的 19 项回归测试及其故障子场景通过，覆盖镜像配置 ID 与清单 ID 的校验、旧环境文件或整个发布目录缺失时的恢复、`--no-deps` 启动后的配置指纹、配置或数据挂载变化时停止、备份与切换顺序、备份失败时恢复旧主应用、健康检查失败时保留数据库、重复升级等行为。运行命令为 `python -B deploy/aliyun-master/test_prepare_master.py -v`。已对默认参数、自定义参数和本地从节点配置做只读合并校验，其他运行参数均与原配置一致。

旧发布目录缺失的问题还使用 Docker Compose **5.4.0**、Docker **27.2.0** 在独立测试容器中复现并修复。验证了完整快照恢复、原始 Compose 与 override 恢复、错误环境变量被拒绝、真实测试镜像替换后端口和卷内数据保留、含 `$`/`${...}` 的环境值不变，以及删除上一版上传目录后仍可继续准备升级。测试容器、网络和数据卷均已清理，记录位于 `.local-tests/aliyun-compose-recovery-validation/integration-results.json`。此项使用专用 Alpine 测试服务，不涉及生产服务或业务数据库迁移。

升级脚本此前已在独立 Docker **29.7.1** containerd 镜像存储中加载真实发布包 `features-20260914-151300`，确认清单 ID、创建后的容器镜像 ID 和镜像备份行为；同时验证旧 Docker 使用配置 ID 的兼容路径。相关记录保存在 `.local-tests/aliyun-deploy-validation/docker29-results.json`。

独立 Docker 测试已跑通准备、备份、替换测试应用、版本检查及重复执行；确认 MySQL、Redis 容器未重启或替换。实际导出并恢复了 MySQL 合成数据，验证大整数余额、中文、二进制数据、存储过程、事件及触发器，且含 `$` 的测试密码能正确处理。随包提供的 `manage.sh` 分发命令也通过验证。结果记录在本机 `.local-tests/aliyun-deploy-validation/`。测试应用是专用 HTTP 容器，这些检查不代表已在你的生产库演练业务迁移。

本次没有连接阿里云，也没有执行主服务或本地 3011 的备份、升级和回退。上述生产操作由你执行。
