#!/usr/bin/env bash
# 运行位置：旧主节点 47.107.87.180（root）
# 用途：可选。仅当你需要旧服务器继续在线，作为连接新主库的 slave 备用节点时执行。
# 前置：新主节点已恢复并稳定；旧服务器已执行 01-backup-old-master.sh；
#       新服务器已执行 03-add-old-standby-peer.sh 并给出公钥。
# 安全约束：旧服务器本地 MySQL 必须停止，绝不允许出现两个可写主库。
set -Eeuo pipefail
umask 077

APP_DIR="/opt/new-api"
PROJECT_NAME="new-api"
WG_IFACE="wg1"
OLD_VPN_IP="10.67.0.3"
NEW_SERVER_PUBLIC_IP="106.53.41.85"
NEW_SERVER_WG_PORT="51821"
NEW_SERVER_VPN_IP="10.67.0.1"
NEW_SERVER_PUBLIC_KEY=""

log() { printf '[old-standby] %s\n' "$*"; }
die() { printf '[old-standby] ERROR: %s\n' "$*" >&2; exit 1; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    --new-server-public-key)
      [[ $# -ge 2 ]] || die "--new-server-public-key 缺少参数"
      NEW_SERVER_PUBLIC_KEY="$2"; shift 2 ;;
    --app-dir) [[ $# -ge 2 ]] || die "--app-dir 缺少参数"; APP_DIR="$2"; shift 2 ;;
    --project-name) [[ $# -ge 2 ]] || die "--project-name 缺少参数"; PROJECT_NAME="$2"; shift 2 ;;
    -h|--help)
      printf '用法：sudo bash %s --new-server-public-key NEW_WG_PUBLIC_KEY\n' "$0"
      exit 0 ;;
    *) die "未知参数：$1" ;;
  esac
done

[[ $EUID -eq 0 ]] || die "请使用 root 执行"
[[ -n "$NEW_SERVER_PUBLIC_KEY" ]] || die "缺少 --new-server-public-key"
[[ -f "$APP_DIR/.env" ]] || die "缺少 $APP_DIR/.env"
[[ -f "$APP_DIR/docker-compose.yml" ]] || die "缺少 $APP_DIR/docker-compose.yml"
command -v wg >/dev/null 2>&1 || die "找不到 wg，请先安装 wireguard-tools"

install -d -m 700 /etc/wireguard

PRIVATE_KEY_FILE="/etc/wireguard/new-api-standby.key"
CONFIG_FILE="/etc/wireguard/${WG_IFACE}.conf"

if [[ ! -f "$PRIVATE_KEY_FILE" ]]; then
  wg genkey > "$PRIVATE_KEY_FILE"
  chmod 600 "$PRIVATE_KEY_FILE"
  log "已生成备用节点 WireGuard 私钥"
fi

if [[ ! -f "$CONFIG_FILE" ]]; then
  {
    printf '[Interface]\n'
    printf 'Address = %s/32\n' "$OLD_VPN_IP"
    printf 'PrivateKey = %s\n\n' "$(cat "$PRIVATE_KEY_FILE")"
    printf '[Peer]\n'
    printf 'PublicKey = %s\n' "$NEW_SERVER_PUBLIC_KEY"
    printf 'Endpoint = %s:%s\n' "$NEW_SERVER_PUBLIC_IP" "$NEW_SERVER_WG_PORT"
    printf 'AllowedIPs = %s/32\n' "$NEW_SERVER_VPN_IP"
    printf 'PersistentKeepalive = 25\n'
  } > "$CONFIG_FILE"
  chmod 600 "$CONFIG_FILE"
else
  log "保留已有 $CONFIG_FILE"
fi

systemctl enable --now "wg-quick@${WG_IFACE}"
systemctl restart "wg-quick@${WG_IFACE}"

if ! ping -c 2 -W 2 "$NEW_SERVER_VPN_IP" >/dev/null 2>&1; then
  log "警告：ping ${NEW_SERVER_VPN_IP} 失败；先确认新服务器 wg1 已启动且安全组放行 UDP ${NEW_SERVER_WG_PORT}"
fi

COMPOSE_ARGS=(
  --project-name "$PROJECT_NAME"
  --env-file "$APP_DIR/.env"
  -f "$APP_DIR/docker-compose.yml"
)
if [[ -f "$APP_DIR/docker-compose.override.yml" ]]; then
  COMPOSE_ARGS+=(-f "$APP_DIR/docker-compose.override.yml")
fi

cd "$APP_DIR"

log "停止旧服务器本地 MySQL 和应用"
docker compose "${COMPOSE_ARGS[@]}" stop new-api mysql >/dev/null 2>&1 || true

mysql_id="$(docker compose "${COMPOSE_ARGS[@]}" ps -aq mysql 2>/dev/null | head -n 1 || true)"
if [[ -n "$mysql_id" ]]; then
  docker update --restart=no "$mysql_id" >/dev/null 2>&1 || true
  log "旧 MySQL 已停止并禁止自动重启"
fi

log "写入 slave 覆盖配置"
cat > "$APP_DIR/docker-compose.standby.override.yml" <<OVERRIDE
services:
  new-api:
    environment:
      NODE_TYPE: "slave"
      NODE_NAME: "aliyun-standby-180"
      SQL_DSN: "newapi:\${MYSQL_APP_PASSWORD:?MYSQL_APP_PASSWORD must be set}@tcp(${NEW_SERVER_VPN_IP}:3306)/new-api?charset=utf8mb4&parseTime=true&loc=Local"
OVERRIDE
chmod 600 "$APP_DIR/docker-compose.standby.override.yml"

log "确保旧 Redis 在运行"
docker compose "${COMPOSE_ARGS[@]}" up -d redis >/dev/null

log "以 slave 模式启动旧服务器应用"
docker compose \
  --project-name "$PROJECT_NAME" \
  --env-file "$APP_DIR/.env" \
  -f "$APP_DIR/docker-compose.yml" \
  -f "$APP_DIR/docker-compose.override.yml" \
  -f "$APP_DIR/docker-compose.standby.override.yml" \
  up -d --no-deps new-api

sleep 5

container_id="$(docker compose \
  --project-name "$PROJECT_NAME" \
  --env-file "$APP_DIR/.env" \
  -f "$APP_DIR/docker-compose.yml" \
  -f "$APP_DIR/docker-compose.override.yml" \
  -f "$APP_DIR/docker-compose.standby.override.yml" \
  ps -q new-api | head -n 1)"

node_type="$(docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$container_id" \
  | grep '^NODE_TYPE=' | cut -d= -f2- || true)"

sql_dsn="$(docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$container_id" \
  | grep '^SQL_DSN=' | cut -d= -f2- || true)"
sql_dsn_masked="$(printf '%s' "$sql_dsn" | sed -E 's#^([^:]+):[^@]*@#\1:***@#')"

log "NODE_TYPE=${node_type:-unknown}"
log "SQL_DSN=${sql_dsn_masked:-unknown}"

if [[ "$node_type" != "slave" ]]; then
  die "旧服务器应用没有以 slave 启动"
fi

log "旧服务器备用节点已启动，数据库指向 ${NEW_SERVER_VPN_IP}:3306"
log "回滚方式：docker compose ... down 后，重新启用本地 MySQL 与 master 配置"