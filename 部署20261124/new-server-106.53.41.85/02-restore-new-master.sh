#!/usr/bin/env bash
# 运行位置：新主节点 106.53.41.85（sudo）
# 作用：不依赖旧 Compose 文件，建立新主节点：
#       校验备份 -> 恢复 .env 与 /data -> 建 Compose -> 启动 MySQL/Redis
#       -> 导入 SQL -> 启动 master -> 校验端口与数据 -> 安装每日备份
# 前置：
#   1. 已执行 01-setup-wireguard.sh，10.66.0.1 已生效
#   2. 迁移包已解压到 /home/ubuntu/new-api/migration-backups/<STAMP>/
#   3. 发布包已上传到 /home/ubuntu/new-api/releases/<RELEASE>/
set -Eeuo pipefail
umask 077

APP_DIR="/home/ubuntu/new-api"
BACKUP_DIR=""
RELEASE_DIR=""
NODE_NAME="tencent-master-185"
PROJECT_NAME="new-api"
SERVER_VPN_IP="10.66.0.1"
IMAGE_TAR=""
MYSQL_IMAGE="mysql:8.2"
REDIS_IMAGE="redis:7-alpine"

# 本地 3011 依赖这三个值：数据库密码必须一致，共享密钥必须一致
EXPECTED_APP_PASSWORD_SHA256="5b3de918da287c1e388c169b936713180ee8263004e9177681374d208a1b94ef"
EXPECTED_SESSION_SECRET_SHA256="35293291cc236be0cc218db2d52773e2f1b0e27e49c9665a532dbd2a8f02c2e4"
EXPECTED_CRYPTO_SECRET_SHA256="b1bd7d2e74d4353207507ff4bfc417bcb10d75d9d19912c9d93d13363adff262"

log() { printf '[restore] %s\n' "$*"; }
die() { printf '[restore] ERROR: %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
用法：
  sudo bash 02-restore-new-master.sh \
    --backup-dir /home/ubuntu/new-api/migration-backups/STAMP \
    --release-dir /home/ubuntu/new-api/releases/RELEASE

可选：
  --app-dir PATH     默认 /home/ubuntu/new-api
  --node-name NAME   默认 tencent-master-185
  --image-tar PATH   默认 <release-dir>/new-api-image.tar
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --backup-dir)  [[ $# -ge 2 ]] || die "--backup-dir 缺少参数";  BACKUP_DIR="$2";  shift 2 ;;
    --release-dir) [[ $# -ge 2 ]] || die "--release-dir 缺少参数"; RELEASE_DIR="$2"; shift 2 ;;
    --app-dir)     [[ $# -ge 2 ]] || die "--app-dir 缺少参数";     APP_DIR="$2";     shift 2 ;;
    --node-name)   [[ $# -ge 2 ]] || die "--node-name 缺少参数";   NODE_NAME="$2";   shift 2 ;;
    --image-tar)   [[ $# -ge 2 ]] || die "--image-tar 缺少参数";   IMAGE_TAR="$2";   shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) die "未知参数：$1" ;;
  esac
done

[[ $EUID -eq 0 ]] || die "请使用 sudo 执行"
[[ -n "$BACKUP_DIR" ]] || die "必须指定 --backup-dir"
[[ -n "$RELEASE_DIR" ]] || die "必须指定 --release-dir"
[[ -d "$BACKUP_DIR" ]] || die "备份目录不存在：$BACKUP_DIR"
[[ -d "$RELEASE_DIR" ]] || die "发布目录不存在：$RELEASE_DIR"
[[ -n "$IMAGE_TAR" ]] || IMAGE_TAR="$RELEASE_DIR/new-api-image.tar"
[[ -f "$IMAGE_TAR" ]] || die "镜像包不存在：$IMAGE_TAR"

for f in .env new-api.sql.gz data.tar.gz SHA256SUMS; do
  [[ -f "$BACKUP_DIR/$f" ]] || die "备份缺少文件：$f"
done

ip -4 addr show | grep -q "${SERVER_VPN_IP}/" || \
  die "WireGuard ${SERVER_VPN_IP} 未启用，请先执行 01-setup-wireguard.sh"

command -v docker >/dev/null 2>&1 || die "找不到 docker"
docker compose version >/dev/null 2>&1 || die "找不到 docker compose"
command -v python3 >/dev/null 2>&1 || die "找不到 python3"

log "校验备份 SHA256"
(
  cd "$BACKUP_DIR"
  sha256sum -c SHA256SUMS >/dev/null
)
log "备份校验通过"

STAMP="$(date +%Y%m%d_%H%M%S)"
mkdir -p "$APP_DIR/data" "$APP_DIR/logs" "$APP_DIR/backups/mysql" "$APP_DIR/bin"

if [[ -f "$APP_DIR/.env" ]]; then
  cp -a "$APP_DIR/.env" "$APP_DIR/.env.before-restore-$STAMP"
  log "已保留原 .env：$APP_DIR/.env.before-restore-$STAMP"
fi

log "恢复 .env"
install -m 600 "$BACKUP_DIR/.env" "$APP_DIR/.env"

set -a
# shellcheck disable=SC1091
source "$APP_DIR/.env"
set +a

for name in MYSQL_ROOT_PASSWORD MYSQL_APP_PASSWORD REDIS_PASSWORD SESSION_SECRET CRYPTO_SECRET; do
  [[ -n "${!name:-}" ]] || die ".env 缺少变量：$name"
done

for name in MYSQL_APP_PASSWORD REDIS_PASSWORD SESSION_SECRET CRYPTO_SECRET; do
  value="${!name}"
  [[ "$value" =~ ^[A-Za-z0-9._~-]+$ ]] || die "$name 含有不允许的特殊字符"
done

sha_of() { printf '%s' "$1" | sha256sum | cut -d' ' -f1; }

[[ "$(sha_of "$MYSQL_APP_PASSWORD")" == "$EXPECTED_APP_PASSWORD_SHA256" ]] || \
  die "备份中的 MYSQL_APP_PASSWORD 与本地 3011 的 .env.remote 不一致，本地将无法连接新库"
[[ "$(sha_of "$SESSION_SECRET")" == "$EXPECTED_SESSION_SECRET_SHA256" ]] || \
  die "备份中的 SESSION_SECRET 与本地 3011 不一致，登录会话会失效"
[[ "$(sha_of "$CRYPTO_SECRET")" == "$EXPECTED_CRYPTO_SECRET_SHA256" ]] || \
  die "备份中的 CRYPTO_SECRET 与本地 3011 不一致，加密数据会无法解密"
log "数据库密码与共享密钥与本地 3011 一致"

if [[ -f "$APP_DIR/data/new-api.db" ]]; then
  mv "$APP_DIR/data/new-api.db" "$APP_DIR/data/new-api.db.before-restore-$STAMP"
  log "已隔离原 SQLite 文件，避免与 MySQL 混用"
fi

log "恢复 /data"
tar -xzf "$BACKUP_DIR/data.tar.gz" -C "$APP_DIR"

log "写入 docker-compose.yml"
cat > "$APP_DIR/docker-compose.yml" <<YAML
services:
  new-api:
    image: \${NEW_API_IMAGE}
    pull_policy: never
    restart: unless-stopped
    command: --log-dir /app/logs
    ports:
      - "3011:3000"
    volumes:
      - ./data:/data
      - ./logs:/app/logs
    environment:
      SQL_DSN: newapi:\${MYSQL_APP_PASSWORD}@tcp(mysql:3306)/new-api?charset=utf8mb4&parseTime=true&loc=Local
      REDIS_CONN_STRING: redis://:\${REDIS_PASSWORD}@redis:6379/0
      SESSION_SECRET: \${SESSION_SECRET}
      CRYPTO_SECRET: \${CRYPTO_SECRET}
      NODE_TYPE: master
      NODE_NAME: "${NODE_NAME}"
      TZ: Asia/Shanghai
      ERROR_LOG_ENABLED: "true"
      BATCH_UPDATE_ENABLED: "true"
      SYNC_FREQUENCY: "60"
      SQL_MAX_OPEN_CONNS: "50"
      SQL_MAX_IDLE_CONNS: "10"
      REDIS_POOL_SIZE: "10"
      RELAY_TIMEOUT: "0"
      STREAMING_TIMEOUT: "600"
      AUTHZ_ROLE_MANAGEMENT_ENABLED: "true"
      MAX_REQUEST_BODY_MB: "32"
    depends_on:
      mysql:
        condition: service_healthy
      redis:
        condition: service_healthy

  mysql:
    image: MYSQL_IMAGE_PLACEHOLDER
    restart: unless-stopped
    environment:
      MYSQL_ROOT_PASSWORD: \${MYSQL_ROOT_PASSWORD}
      MYSQL_DATABASE: new-api
      MYSQL_USER: newapi
      MYSQL_PASSWORD: \${MYSQL_APP_PASSWORD}
      TZ: Asia/Shanghai
    volumes:
      - mysql_data:/var/lib/mysql
    healthcheck:
      test: ["CMD-SHELL", "mysqladmin ping -h 127.0.0.1 -uroot -p\$\${MYSQL_ROOT_PASSWORD} --silent"]
      interval: 5s
      timeout: 5s
      retries: 30

  redis:
    image: REDIS_IMAGE_PLACEHOLDER
    restart: unless-stopped
    command: ["redis-server", "--appendonly", "yes", "--requirepass", "\${REDIS_PASSWORD}"]
    volumes:
      - redis_data:/data
    healthcheck:
      test: ["CMD", "redis-cli", "-a", "\${REDIS_PASSWORD}", "ping"]
      interval: 5s
      timeout: 5s
      retries: 30

volumes:
  mysql_data:
  redis_data:
YAML
sed -i "s|MYSQL_IMAGE_PLACEHOLDER|${MYSQL_IMAGE}|; s|REDIS_IMAGE_PLACEHOLDER|${REDIS_IMAGE}|" \
  "$APP_DIR/docker-compose.yml"
chmod 600 "$APP_DIR/docker-compose.yml"

log "写入 WireGuard 端口绑定"
cat > "$APP_DIR/docker-compose.override.yml" <<YAML
services:
  mysql:
    ports:
      - "${SERVER_VPN_IP}:3306:3306"

  redis:
    ports:
      - "${SERVER_VPN_IP}:6379:6379"
YAML
chmod 600 "$APP_DIR/docker-compose.override.yml"

if ! grep -q '^NEW_API_IMAGE=' "$APP_DIR/.env"; then
  printf 'NEW_API_IMAGE=calciumion/new-api:latest\n' >> "$APP_DIR/.env"
fi

log "加载新主节点镜像"
docker load -i "$IMAGE_TAR" >/dev/null

loaded_image="$(tar -xOf "$IMAGE_TAR" manifest.json \
  | python3 -c 'import json,sys; d=json.load(sys.stdin); print((d[0].get("RepoTags") or [""])[0])')"
[[ -n "$loaded_image" ]] || die "无法从镜像包读取镜像标签"
sed -i -E "s|^NEW_API_IMAGE=.*|NEW_API_IMAGE=${loaded_image}|" "$APP_DIR/.env"
set -a
# shellcheck disable=SC1091
source "$APP_DIR/.env"
set +a
log "NEW_API_IMAGE=${NEW_API_IMAGE}"

EXPECTED_VERSION="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["Version"])' "$RELEASE_DIR/release.json")"
EXPECTED_IMAGE_ID="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["ImageID"])' "$RELEASE_DIR/release.json")"
ACTUAL_IMAGE_ID="$(docker image inspect "$NEW_API_IMAGE" --format '{{.Id}}')"
[[ "$ACTUAL_IMAGE_ID" == "$EXPECTED_IMAGE_ID" ]] || \
  die "镜像 ID 不匹配：release.json=$EXPECTED_IMAGE_ID 本机=$ACTUAL_IMAGE_ID"
log "镜像 ID 校验通过：$ACTUAL_IMAGE_ID"

for image in "$MYSQL_IMAGE" "$REDIS_IMAGE"; do
  if ! docker image inspect "$image" >/dev/null 2>&1; then
    docker pull "$image" || die "无法拉取 $image，请先手动导入"
  fi
done

cd "$APP_DIR"
COMPOSE=(docker compose --project-name "$PROJECT_NAME" --env-file "$APP_DIR/.env" \
  -f "$APP_DIR/docker-compose.yml" -f "$APP_DIR/docker-compose.override.yml")
dc() { "${COMPOSE[@]}" "$@"; }

log "启动 MySQL 与 Redis"
dc up -d mysql redis

mysql_ready=false
for _ in $(seq 1 90); do
  if dc exec -T -e "MYSQL_PWD=$MYSQL_APP_PASSWORD" mysql \
      mysqladmin -unewapi -hmysql -P3306 ping --silent >/dev/null 2>&1; then
    mysql_ready=true
    break
  fi
  sleep 2
done
[[ "$mysql_ready" == true ]] || die "MySQL 未就绪，检查：cd $APP_DIR && sudo docker compose logs mysql"

table_count="$(dc exec -T -e "MYSQL_PWD=$MYSQL_APP_PASSWORD" mysql \
  mysql -unewapi -hmysql -P3306 -Dnew-api -Nse \
  'SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE();' | tr -d '\r\n')"
[[ "$table_count" =~ ^[0-9]+$ ]] || die "无法读取新库表数量"
[[ "$table_count" -eq 0 ]] || die "新库已有 $table_count 张表，拒绝覆盖导入"

log "导入数据库备份"
gzip -dc "$BACKUP_DIR/new-api.sql.gz" | \
  dc exec -T -e "MYSQL_PWD=$MYSQL_APP_PASSWORD" mysql \
  mysql -unewapi -hmysql -P3306 --default-character-set=utf8mb4 new-api

imported_tables="$(dc exec -T -e "MYSQL_PWD=$MYSQL_APP_PASSWORD" mysql \
  mysql -unewapi -hmysql -P3306 -Dnew-api -Nse \
  'SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE();' | tr -d '\r\n')"
expected_tables="$(grep '^table_count=' "$BACKUP_DIR/manifest.txt" 2>/dev/null | cut -d= -f2 || true)"
[[ "$imported_tables" =~ ^[0-9]+$ ]] || die "无法读取导入后的表数量"
[[ "$imported_tables" -gt 0 ]] || die "导入后没有表"
if [[ -n "$expected_tables" && "$imported_tables" -lt "$expected_tables" ]]; then
  die "导入表数量 $imported_tables 少于备份记录 $expected_tables"
fi
log "表数量：$imported_tables（备份记录 ${expected_tables:-unknown}）"

user_count="$(dc exec -T -e "MYSQL_PWD=$MYSQL_APP_PASSWORD" mysql \
  mysql -unewapi -hmysql -P3306 -Dnew-api -Nse 'SELECT COUNT(*) FROM users;' | tr -d '\r\n')"
channel_count="$(dc exec -T -e "MYSQL_PWD=$MYSQL_APP_PASSWORD" mysql \
  mysql -unewapi -hmysql -P3306 -Dnew-api -Nse 'SELECT COUNT(*) FROM channels;' | tr -d '\r\n')"
token_count="$(dc exec -T -e "MYSQL_PWD=$MYSQL_APP_PASSWORD" mysql \
  mysql -unewapi -hmysql -P3306 -Dnew-api -Nse 'SELECT COUNT(*) FROM tokens;' | tr -d '\r\n')"

expected_users="$(grep '^row_counts=' "$BACKUP_DIR/manifest.txt" 2>/dev/null | sed -E 's/.*users=([0-9]+).*/\1/' || true)"
if [[ "$expected_users" =~ ^[0-9]+$ && "$user_count" -ne "$expected_users" ]]; then
  die "用户数量不一致：备份 $expected_users，新库 $user_count"
fi
log "users=$user_count channels=$channel_count tokens=$token_count"

log "启动新主节点"
dc up -d new-api

app_ready=false
for _ in $(seq 1 90); do
  if curl -fsS --max-time 5 http://127.0.0.1:3011/api/status >/dev/null 2>&1; then
    app_ready=true
    break
  fi
  sleep 2
done
if [[ "$app_ready" != true ]]; then
  dc logs --tail=100 new-api >&2 || true
  die "新主节点未就绪，检查：cd $APP_DIR && sudo docker compose logs -f new-api"
fi

node_type="$(dc exec -T new-api printenv NODE_TYPE | tr -d '\r\n')"
[[ "$node_type" == "master" ]] || die "NODE_TYPE 不是 master：${node_type:-unknown}"

served_version="$(curl -fsS -D - -o /dev/null --max-time 8 http://127.0.0.1:3011/api/status \
  | tr -d '\r' | awk -F': ' 'tolower($1)=="x-new-api-version"{print $2}' | tail -n 1)"
[[ "$served_version" == "$EXPECTED_VERSION" ]] || \
  die "运行版本不匹配：/api/status 返回 ${served_version:-unknown}，期望 $EXPECTED_VERSION"
log "运行版本校验通过：$served_version"

log "校验端口绑定"
ss -lntp | grep -q "${SERVER_VPN_IP}:3306" || die "MySQL 未监听 ${SERVER_VPN_IP}:3306"
ss -lntp | grep -q "${SERVER_VPN_IP}:6379" || die "Redis 未监听 ${SERVER_VPN_IP}:6379"
if ss -lntp | grep -qE '(^|[[:space:]])(0\.0\.0\.0|\[::\]):3306'; then
  die "MySQL 暴露到了公网 3306"
fi

log "安装每日备份（03:00，保留 14 天）"
cat > "$APP_DIR/bin/backup-mysql.sh" <<'BACKUP'
#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
APP_DIR="/home/ubuntu/new-api"
RETENTION_DAYS=14
BACKUP_DIR="$APP_DIR/backups/mysql"
mkdir -p "$BACKUP_DIR"
cd "$APP_DIR"
set -a
source "$APP_DIR/.env"
set +a

timestamp="$(date +%Y%m%d_%H%M%S)"
target="$BACKUP_DIR/new-api-$timestamp.sql.gz"
temporary="$target.tmp"
cleanup() { rm -f "$temporary"; }
trap cleanup EXIT

docker compose --project-name new-api --env-file "$APP_DIR/.env" \
  -f "$APP_DIR/docker-compose.yml" -f "$APP_DIR/docker-compose.override.yml" \
  exec -T -e "MYSQL_PWD=$MYSQL_APP_PASSWORD" mysql \
  mysqldump -unewapi -hmysql -P3306 \
  --single-transaction --routines --events --triggers \
  --no-tablespaces --set-gtid-purged=OFF \
  --default-character-set=utf8mb4 \
  new-api | gzip -1 > "$temporary"

[[ -s "$temporary" ]] || { printf 'backup is empty\n' >&2; exit 1; }
mv "$temporary" "$target"
find "$BACKUP_DIR" -maxdepth 1 -type f -name 'new-api-*.sql.gz' -mtime "+$RETENTION_DAYS" -delete
printf 'backup completed: %s\n' "$target"
BACKUP
chmod 700 "$APP_DIR/bin/backup-mysql.sh"
bash -n "$APP_DIR/bin/backup-mysql.sh"

{
  crontab -l 2>/dev/null | grep -vF "$APP_DIR/bin/backup-mysql.sh" || true
  printf '0 3 * * * %s >> %s/backups/mysql/backup.log 2>&1\n' \
    "$APP_DIR/bin/backup-mysql.sh" "$APP_DIR"
} | crontab -

printf '\n'
printf '==================== 新主节点就绪 ====================\n'
printf 'APP_DIR=%s\n' "$APP_DIR"
printf 'IMAGE=%s\n' "$NEW_API_IMAGE"
printf 'NODE_TYPE=%s  NODE_NAME=%s\n' "$node_type" "$NODE_NAME"
printf '表数量=%s  users=%s  channels=%s  tokens=%s\n' "$imported_tables" "$user_count" "$channel_count" "$token_count"
printf 'MySQL/Redis 只监听 %s\n' "$SERVER_VPN_IP"
printf 'API=http://127.0.0.1:3011/api/status\n'
printf '======================================================\n'