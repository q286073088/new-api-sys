#!/usr/bin/env bash
# 运行位置：旧主节点 47.107.87.180
# 作用：停止旧主节点应用 -> 导出 MySQL -> 打包 data 和部署配置 -> 生成校验文件
set -Eeuo pipefail
umask 077

APP_DIR="${APP_DIR:-/opt/new-api}"
PROJECT_NAME="${PROJECT_NAME:-new-api}"

TIMESTAMP="$(date +%Y%m%d_%H%M%S)"
BACKUP_ROOT="$APP_DIR/migration-backups"
BACKUP_DIR="$BACKUP_ROOT/$TIMESTAMP"
ARCHIVE="$BACKUP_ROOT/new-api-migration-$TIMESTAMP.tar.gz"

log() { printf '[backup] %s\n' "$*"; }
die() { printf '[backup] ERROR: %s\n' "$*" >&2; exit 1; }

[[ $EUID -eq 0 ]] || die "请使用 root 执行"
command -v docker >/dev/null 2>&1 || die "找不到 docker"
docker compose version >/dev/null 2>&1 || die "找不到 docker compose"
[[ -d "$APP_DIR" ]] || die "目录不存在：$APP_DIR"
[[ -f "$APP_DIR/.env" ]] || die "缺少 $APP_DIR/.env"
[[ -f "$APP_DIR/docker-compose.yml" ]] || die "缺少 $APP_DIR/docker-compose.yml"

COMPOSE_ARGS=(
  --project-name "$PROJECT_NAME"
  --env-file "$APP_DIR/.env"
  -f "$APP_DIR/docker-compose.yml"
)

if [[ -f "$APP_DIR/docker-compose.override.yml" ]]; then
  COMPOSE_ARGS+=(-f "$APP_DIR/docker-compose.override.yml")
fi

dc() { docker compose "${COMPOSE_ARGS[@]}" "$@"; }

log "校验 Compose 配置"
dc config -q

set -a
# shellcheck disable=SC1091
source "$APP_DIR/.env"
set +a

[[ -n "${MYSQL_APP_PASSWORD:-}" ]] || die ".env 中缺少 MYSQL_APP_PASSWORD"
[[ -n "${MYSQL_ROOT_PASSWORD:-}" ]] || die ".env 中缺少 MYSQL_ROOT_PASSWORD"

dc config --services | grep -qx mysql || die "Compose 中没有名为 mysql 的服务"

mkdir -p "$BACKUP_DIR"

log "停止旧主节点应用，避免备份后继续写入"
app_id="$(dc ps -q new-api 2>/dev/null | head -n 1 || true)"

if [[ -n "$app_id" ]]; then
  dc stop new-api >/dev/null
  docker update --restart=no "$app_id" >/dev/null 2>&1 || true
  log "已停止应用容器并取消其自动重启"
else
  log "应用容器当前未运行"
fi

log "确保 MySQL 正在运行"
dc up -d mysql >/dev/null

mysql_ready=false
for _ in $(seq 1 60); do
  if dc exec -T -e "MYSQL_PWD=$MYSQL_APP_PASSWORD" mysql \
    mysqladmin -unewapi -hmysql -P3306 ping --silent >/dev/null 2>&1; then
    mysql_ready=true
    break
  fi
  sleep 2
done
[[ "$mysql_ready" == true ]] || die "MySQL 未就绪，检查：cd $APP_DIR && docker compose logs mysql"

log "导出数据库 new-api"
dc exec -T -e "MYSQL_PWD=$MYSQL_ROOT_PASSWORD" mysql \
  mysqldump \
    -uroot \
    -hmysql \
    -P3306 \
    --single-transaction \
    --quick \
    --routines \
    --events \
    --triggers \
    --no-tablespaces \
    --set-gtid-purged=OFF \
    --hex-blob \
    --default-character-set=utf8mb4 \
    new-api | gzip -1 > "$BACKUP_DIR/new-api.sql.gz"

[[ -s "$BACKUP_DIR/new-api.sql.gz" ]] || die "数据库导出文件为空"
gzip -t "$BACKUP_DIR/new-api.sql.gz" || die "数据库压缩文件损坏"

table_count="$(gzip -dc "$BACKUP_DIR/new-api.sql.gz" | grep -c '^CREATE TABLE' || true)"
[[ "${table_count:-0}" -gt 0 ]] || die "导出文件中没有建表语句，备份不可用"
log "导出表数量：$table_count"

log "保存当前运行部署配置快照"
if [[ -d "$APP_DIR/.new-api-deployment" ]]; then
  latest_deployment="$(find "$APP_DIR/.new-api-deployment" -mindepth 1 -maxdepth 1 -type d -printf '%T@ %p\n' | sort -nr | head -n 1 | cut -d' ' -f2-)"
  if [[ -n "$latest_deployment" ]]; then
    cp -a "$latest_deployment" "$BACKUP_DIR/deployment-snapshot"
    log "已保存部署配置：$latest_deployment"
  fi
fi

log "打包 /data 目录"
tar --numeric-owner -czf "$BACKUP_DIR/data.tar.gz" -C "$APP_DIR" data

log "保存部署配置"
cp -a "$APP_DIR/.env" "$BACKUP_DIR/.env"
cp -a "$APP_DIR/docker-compose.yml" "$BACKUP_DIR/docker-compose.yml"

if [[ -f "$APP_DIR/docker-compose.override.yml" ]]; then
  cp -a "$APP_DIR/docker-compose.override.yml" "$BACKUP_DIR/docker-compose.override.yml"
fi

dc ps > "$BACKUP_DIR/compose-ps.txt" 2>/dev/null || true
dc images > "$BACKUP_DIR/compose-images.txt" 2>/dev/null || true

if [[ -n "$app_id" ]]; then
  docker inspect "$app_id" --format '{{range .Config.Env}}{{println .}}{{end}}' 2>/dev/null \
    | sed -E 's/^([A-Za-z0-9_]*(PASSWORD|SECRET|KEY|TOKEN|DSN|CONN_STRING)[A-Za-z0-9_]*)=.*/\1=***/' \
    > "$BACKUP_DIR/container-env.txt" || true
fi

row_counts="$(dc exec -T -e "MYSQL_PWD=$MYSQL_ROOT_PASSWORD" mysql \
  mysql -uroot -hmysql -P3306 -Dnew-api -Nse \
  "SELECT CONCAT('users=',COUNT(*)) FROM users; SELECT CONCAT('channels=',COUNT(*)) FROM channels; SELECT CONCAT('tokens=',COUNT(*)) FROM tokens;" \
  | tr -d '\r' | paste -sd' ' - || true)"
log "行数：${row_counts:-unknown}"

cat > "$BACKUP_DIR/manifest.txt" <<EOF
source_server=47.107.87.180
source_app_dir=$APP_DIR
project_name=$PROJECT_NAME
generated_at=$(date -Is)
database=new-api
table_count=${table_count}
row_counts=${row_counts:-unknown}
EOF

log "生成 SHA256 校验文件"
(
  cd "$BACKUP_DIR"
  find . -type f ! -name SHA256SUMS -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS
)

log "生成迁移压缩包"
tar -czf "$ARCHIVE" -C "$BACKUP_ROOT" "$TIMESTAMP"
sha256sum "$ARCHIVE" > "$ARCHIVE.sha256"

printf '\n'
printf '==================== 备份完成 ====================\n'
printf 'BACKUP_DIR=%s\n' "$BACKUP_DIR"
printf 'ARCHIVE=%s\n' "$ARCHIVE"
printf 'ARCHIVE_SHA256=%s\n' "$ARCHIVE.sha256"
printf 'TABLE_COUNT=%s\n' "$table_count"
printf '旧主节点应用已停止，且已取消自动重启\n'
printf '==================================================\n'