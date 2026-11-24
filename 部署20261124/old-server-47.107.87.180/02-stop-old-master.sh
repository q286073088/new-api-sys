#!/usr/bin/env bash
# 运行位置：旧主节点 47.107.87.180（root）
# 作用：新主节点验证通过后，停掉旧主节点容器并取消自动重启；保留数据卷和 /data，方便回滚
set -Eeuo pipefail
umask 077

APP_DIR="${APP_DIR:-/opt/new-api}"
PROJECT_NAME="${PROJECT_NAME:-new-api}"

log() { printf '[old-stop] %s\n' "$*"; }
die() { printf '[old-stop] ERROR: %s\n' "$*" >&2; exit 1; }

[[ $EUID -eq 0 ]] || die "请使用 root 执行"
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

cd "$APP_DIR"

log "停止旧主节点容器（不动数据卷和 /data）"
docker compose "${COMPOSE_ARGS[@]}" stop new-api mysql redis

for service in new-api mysql redis; do
  id="$(docker compose "${COMPOSE_ARGS[@]}" ps -aq "$service" 2>/dev/null | head -n 1 || true)"
  if [[ -n "$id" ]]; then
    docker update --restart=no "$id" >/dev/null 2>&1 || true
    log "$service 已停止并取消自动重启"
  fi
done

log "旧 WireGuard（wg0）保留，回滚时还需要它"
log "确认新主节点长期稳定后，可执行：systemctl disable --now wg-quick@wg0"
docker compose "${COMPOSE_ARGS[@]}" ps