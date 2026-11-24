#!/usr/bin/env bash
# 运行位置：新主节点 106.53.41.85（root / sudo）
# 用途：仅当你决定让旧服务器继续在线作为 slave 备用节点时执行。
# 作用：新建 wg1（10.67.0.0/24，UDP 51821），并把 MySQL 额外绑定到 10.67.0.1
# 流程：分两步执行，因为双方要先交换公钥
#   第 1 步：sudo bash 03-add-old-standby-peer.sh
#   第 2 步：sudo bash 03-add-old-standby-peer.sh --peer-public-key <旧服务器公钥>
set -Eeuo pipefail
umask 077

WG_IFACE="wg1"
WG_PORT="51821"
SERVER_VPN_IP="10.67.0.1"
OLD_SERVER_VPN_IP="10.67.0.3"
PEER_PUBLIC_KEY=""
APP_DIR="/home/ubuntu/new-api"
PROJECT_NAME="new-api"

log() { printf '[new-standby-peer] %s\n' "$*"; }
die() { printf '[new-standby-peer] ERROR: %s\n' "$*" >&2; exit 1; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    --peer-public-key) [[ $# -ge 2 ]] || die "缺少公钥"; PEER_PUBLIC_KEY="$2"; shift 2 ;;
    --app-dir) [[ $# -ge 2 ]] || die "缺少路径"; APP_DIR="$2"; shift 2 ;;
    -h|--help)
      cat <<'EOF'
用法：
  sudo bash 03-add-old-standby-peer.sh                              # 生成密钥并输出公钥
  sudo bash 03-add-old-standby-peer.sh --peer-public-key <公钥>      # 加入旧服务器并启动 wg1
EOF
      exit 0
      ;;
    *) die "未知参数：$1" ;;
  esac
done

[[ $EUID -eq 0 ]] || die "请使用 root 或 sudo 执行"
command -v wg >/dev/null 2>&1 || die "找不到 wg，请先安装 wireguard-tools"

mkdir -p /etc/wireguard
chmod 700 /etc/wireguard

PRIVATE_KEY_FILE="/etc/wireguard/${WG_IFACE}.server.key"
PUBLIC_KEY_FILE="/etc/wireguard/${WG_IFACE}.server.pub"
CONFIG_FILE="/etc/wireguard/${WG_IFACE}.conf"

if [[ ! -f "$PRIVATE_KEY_FILE" ]]; then
  wg genkey | tee "$PRIVATE_KEY_FILE" | wg pubkey > "$PUBLIC_KEY_FILE"
  chmod 600 "$PRIVATE_KEY_FILE"
  chmod 644 "$PUBLIC_KEY_FILE"
  log "已生成 wg1 服务端密钥"
fi

if [[ -z "$PEER_PUBLIC_KEY" ]]; then
  printf '\nNEW_STANDBY_SERVER_PUBLIC_KEY='
  cat "$PUBLIC_KEY_FILE"
  printf '\n把上面这行公钥填入旧服务器的 03-old-server-standby.sh --new-server-public-key\n\n'
  exit 0
fi

PRIVATE_KEY="$(cat "$PRIVATE_KEY_FILE")"

cp -a "$CONFIG_FILE" "${CONFIG_FILE}.bak.$(date +%Y%m%d_%H%M%S)" 2>/dev/null || true

cat > "$CONFIG_FILE" <<CONFIG
[Interface]
Address = ${SERVER_VPN_IP}/24
ListenPort = ${WG_PORT}
PrivateKey = ${PRIVATE_KEY}

[Peer]
# Old Alibaba new-api standby node
PublicKey = ${PEER_PUBLIC_KEY}
AllowedIPs = ${OLD_SERVER_VPN_IP}/32
CONFIG

chmod 600 "$CONFIG_FILE"

systemctl enable --now "wg-quick@${WG_IFACE}"
systemctl restart "wg-quick@${WG_IFACE}"

log "wg1 已启动：${SERVER_VPN_IP}/24，UDP ${WG_PORT}，peer ${OLD_SERVER_VPN_IP}"

OVERRIDE="$APP_DIR/docker-compose.override.yml"
[[ -f "$OVERRIDE" ]] || die "缺少 $OVERRIDE，请先执行 02-restore-new-master.sh"

if grep -q '10\.67\.0\.1:3306' "$OVERRIDE"; then
  log "MySQL 已绑定 10.67.0.1"
else
  cp -a "$OVERRIDE" "${OVERRIDE}.bak.$(date +%Y%m%d_%H%M%S)"
  cat > "$OVERRIDE" <<YAML
services:
  mysql:
    ports:
      - "10.66.0.1:3306:3306"
      - "10.67.0.1:3306:3306"

  redis:
    ports:
      - "10.66.0.1:6379:6379"
YAML
  chmod 600 "$OVERRIDE"
  cd "$APP_DIR"
  docker compose --project-name "$PROJECT_NAME" --env-file "$APP_DIR/.env" \
    -f "$APP_DIR/docker-compose.yml" -f "$APP_DIR/docker-compose.override.yml" \
    up -d mysql
  log "MySQL 已增加 10.67.0.1:3306 绑定"
fi

log "等待 wg1 握手后，再在旧服务器执行 03-old-server-standby.sh --new-server-public-key ..."
ss -lntp | grep -q '10.67.0.1:3306' || die "MySQL 未监听 10.67.0.1:3306"
log "检查通过"