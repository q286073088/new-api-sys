#!/usr/bin/env bash
# 运行位置：新主节点 106.53.41.85（sudo）
# 作用：建立 WireGuard 服务端 wg0，固定地址 10.66.0.1，Windows 客户端 10.66.0.2
# 前置：腾讯云安全组已放行 UDP 51820
set -Eeuo pipefail
umask 077

WG_IFACE="wg0"
WG_PORT="51820"
SERVER_VPN_IP="10.66.0.1"
CLIENT_VPN_IP="10.66.0.2"
SERVER_PUBLIC_IP="106.53.41.85"
OUTPUT_DIR="/root/wireguard-new-api"
CLIENT_COPY="/home/ubuntu/client-windows.conf"

log() { printf '[wireguard] %s\n' "$*"; }
die() { printf '[wireguard] ERROR: %s\n' "$*" >&2; exit 1; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    --server-public-ip) [[ $# -ge 2 ]] || die "--server-public-ip 缺少参数"; SERVER_PUBLIC_IP="$2"; shift 2 ;;
    --port) [[ $# -ge 2 ]] || die "--port 缺少参数"; WG_PORT="$2"; shift 2 ;;
    -h|--help)
      printf '用法：sudo bash %s [--server-public-ip 106.53.41.85] [--port 51820]\n' "$0"
      exit 0 ;;
    *) die "未知参数：$1" ;;
  esac
done

[[ $EUID -eq 0 ]] || die "请使用 sudo 执行"
[[ "$WG_PORT" =~ ^[1-9][0-9]{0,4}$ ]] || die "端口不合法：$WG_PORT"
(( WG_PORT <= 65535 )) || die "端口超出范围：$WG_PORT"

if ! command -v wg >/dev/null 2>&1 || ! command -v wg-quick >/dev/null 2>&1; then
  if command -v apt-get >/dev/null 2>&1; then
    export DEBIAN_FRONTEND=noninteractive
    apt-get update
    apt-get install -y wireguard wireguard-tools curl
  elif command -v dnf >/dev/null 2>&1; then
    dnf install -y wireguard-tools curl
  elif command -v yum >/dev/null 2>&1; then
    yum install -y epel-release || true
    yum install -y wireguard-tools curl
  else
    die "无法自动安装 WireGuard，请先手动安装"
  fi
else
  log "WireGuard 已安装"
fi

mkdir -p "$OUTPUT_DIR" /etc/wireguard
chmod 700 "$OUTPUT_DIR" /etc/wireguard

SERVER_PRIVATE_KEY_FILE="/etc/wireguard/${WG_IFACE}.server.key"
SERVER_PUBLIC_KEY_FILE="/etc/wireguard/${WG_IFACE}.server.pub"
CLIENT_PRIVATE_KEY_FILE="$OUTPUT_DIR/client.key"
CLIENT_PUBLIC_KEY_FILE="$OUTPUT_DIR/client.pub"
CLIENT_CONFIG_FILE="$OUTPUT_DIR/client-windows.conf"
SERVER_CONFIG_FILE="/etc/wireguard/${WG_IFACE}.conf"

if [[ ! -f "$SERVER_PRIVATE_KEY_FILE" ]]; then
  wg genkey | tee "$SERVER_PRIVATE_KEY_FILE" | wg pubkey > "$SERVER_PUBLIC_KEY_FILE"
  chmod 600 "$SERVER_PRIVATE_KEY_FILE"
  chmod 644 "$SERVER_PUBLIC_KEY_FILE"
  log "已生成服务端密钥"
else
  log "保留已有服务端密钥"
fi

if [[ ! -f "$CLIENT_PRIVATE_KEY_FILE" ]]; then
  wg genkey | tee "$CLIENT_PRIVATE_KEY_FILE" | wg pubkey > "$CLIENT_PUBLIC_KEY_FILE"
  chmod 600 "$CLIENT_PRIVATE_KEY_FILE"
  chmod 644 "$CLIENT_PUBLIC_KEY_FILE"
  log "已生成 Windows 客户端密钥"
else
  log "保留已有 Windows 客户端密钥"
fi

SERVER_PRIVATE_KEY="$(cat "$SERVER_PRIVATE_KEY_FILE")"
SERVER_PUBLIC_KEY="$(cat "$SERVER_PUBLIC_KEY_FILE")"
CLIENT_PRIVATE_KEY="$(cat "$CLIENT_PRIVATE_KEY_FILE")"
CLIENT_PUBLIC_KEY="$(cat "$CLIENT_PUBLIC_KEY_FILE")"

if [[ -f "$SERVER_CONFIG_FILE" ]]; then
  cp -a "$SERVER_CONFIG_FILE" "${SERVER_CONFIG_FILE}.bak.$(date +%Y%m%d_%H%M%S)"
fi

cat > "$SERVER_CONFIG_FILE" <<CONFIG
[Interface]
Address = ${SERVER_VPN_IP}/24
ListenPort = ${WG_PORT}
PrivateKey = ${SERVER_PRIVATE_KEY}

[Peer]
# Windows local New-API node
PublicKey = ${CLIENT_PUBLIC_KEY}
AllowedIPs = ${CLIENT_VPN_IP}/32
CONFIG
chmod 600 "$SERVER_CONFIG_FILE"

cat > "$CLIENT_CONFIG_FILE" <<CONFIG
[Interface]
PrivateKey = ${CLIENT_PRIVATE_KEY}
Address = ${CLIENT_VPN_IP}/32

[Peer]
PublicKey = ${SERVER_PUBLIC_KEY}
Endpoint = ${SERVER_PUBLIC_IP}:${WG_PORT}
AllowedIPs = ${SERVER_VPN_IP}/32
PersistentKeepalive = 25
CONFIG
chmod 600 "$CLIENT_CONFIG_FILE"

systemctl enable --now "wg-quick@${WG_IFACE}"
systemctl restart "wg-quick@${WG_IFACE}"

if id ubuntu >/dev/null 2>&1; then
  install -o ubuntu -g ubuntu -m 600 "$CLIENT_CONFIG_FILE" "$CLIENT_COPY"
  log "客户端配置已复制到：${CLIENT_COPY}"
fi

log "服务端地址 ${SERVER_VPN_IP}/24，UDP ${WG_PORT}，客户端 ${CLIENT_VPN_IP}"
log "Windows 配置：${CLIENT_CONFIG_FILE}"
log "下一步在 Windows 执行：scp -i <新服务器密钥> ubuntu@106.53.41.85:${CLIENT_COPY} .\client-windows.new.conf"