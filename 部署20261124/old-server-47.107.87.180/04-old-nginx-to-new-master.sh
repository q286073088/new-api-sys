#!/usr/bin/env bash
# 运行位置：旧主节点 47.107.87.180（root）
# 作用：公网域名仍解析到旧服务器时，让旧服务器 nginx 把 / 转发到新主节点，
#       避免停掉旧应用后 api.yunyoute.com 直接 502。
# 只改白名单文件里的 upstream 地址，不动 server_name、证书、超时。
# 前置：腾讯云安全组已放行 106.53.41.85 的 TCP 3011，来源 47.107.87.180/32
set -Eeuo pipefail
umask 077

UPSTREAM="http://106.53.41.85:3011"
VERIFY_HOST="api.yunyoute.com"
BACKUP_ROOT="/opt/new-api/migration-backups"
DRY_RUN=0

TARGET_FILES=(
  /etc/nginx/conf.d/api.yunyoute.com.conf
  /etc/nginx/snippets/api-yunyoute-com-proxy.conf
)
# 说明：api.yunyoute.com.conf 里的 /health 也直接写 127.0.0.1:3011，
#       一并改掉，否则健康检查会打到已停止的旧容器。

log() { printf '[nginx-switch] %s\n' "$*"; }
die() { printf '[nginx-switch] ERROR: %s\n' "$*" >&2; exit 1; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    --upstream)    [[ $# -ge 2 ]] || die "--upstream 缺少参数";    UPSTREAM="$2";    shift 2 ;;
    --verify-host) [[ $# -ge 2 ]] || die "--verify-host 缺少参数"; VERIFY_HOST="$2"; shift 2 ;;
    --dry-run)     DRY_RUN=1; shift ;;
    -h|--help)
      cat <<'EOF'
用法：
  sudo bash 04-old-nginx-to-new-master.sh --dry-run
  sudo bash 04-old-nginx-to-new-master.sh
  sudo bash 04-old-nginx-to-new-master.sh --upstream http://10.67.0.1:3011

说明：默认只改 api.yunyoute.com.conf 与 api-yunyoute-com-proxy.conf。
      api.yunyoute.cn.conf 的 DNS 指向其它机器，本脚本不会改动它。
      api.yunyote.com.conf 为无 DNS 记录的残留配置，本脚本也不会改动它。
EOF
      exit 0 ;;
    *) die "未知参数：$1" ;;
  esac
done

[[ $EUID -eq 0 ]] || die "请使用 root 执行"
[[ "$UPSTREAM" =~ ^http://[A-Za-z0-9._:-]+$ ]] || die "upstream 格式不合法：$UPSTREAM"
command -v nginx >/dev/null 2>&1 || die "找不到 nginx"

files=()
for f in "${TARGET_FILES[@]}"; do
  [[ -f "$f" ]] || { log "跳过不存在的文件：$f"; continue; }
  grep -q 'http://127\.0\.0\.1:3011' "$f" || { log "跳过无匹配的文件：$f"; continue; }
  files+=("$f")
done
[[ ${#files[@]} -gt 0 ]] || die "白名单文件里没有指向 127.0.0.1:3011 的配置，无需修改"

log "将修改以下文件："
for f in "${files[@]}"; do
  printf '  %s\n' "$f"
  grep -n 'http://127\.0\.0\.1:3011' "$f" | sed 's/^/    /'
done

if [[ $DRY_RUN -eq 1 ]]; then
  log "dry-run 结束，未做任何修改"
  exit 0
fi

mkdir -p "$BACKUP_ROOT"
STAMP="$(date +%Y%m%d_%H%M%S)"
BACKUP="$BACKUP_ROOT/nginx-$STAMP.tar.gz"
tar -czf "$BACKUP" -C /etc nginx
log "nginx 配置已备份：$BACKUP"

for f in "${files[@]}"; do
  cp -a "$f" "${f}.bak.$STAMP"
  sed -i "s|http://127\.0\.0\.1:3011|$UPSTREAM|g" "$f"
done

log "校验 nginx 配置"
if ! nginx -t; then
  for f in "${files[@]}"; do
    [[ -f "${f}.bak.$STAMP" ]] && cp -a "${f}.bak.$STAMP" "$f"
  done
  nginx -t || true
  die "nginx 配置校验失败，已回滚；检查 $BACKUP"
fi

log "重载 nginx"
systemctl reload nginx

log "验证公网入口（Host: $VERIFY_HOST）"
ok=0
for _ in $(seq 1 10); do
  if curl -fsS --max-time 8 -H "Host: $VERIFY_HOST" http://127.0.0.1/api/status >/dev/null 2>&1; then
    ok=1
    break
  fi
  sleep 2
done
if [[ $ok -ne 1 ]]; then
  log "警告：经 nginx 访问 /api/status 失败"
  log "整体回滚：tar -xzf $BACKUP -C /etc && nginx -t && systemctl reload nginx"
  exit 1
fi

printf '\n'
printf '==================== 入口已指向新主节点 ====================\n'
printf 'UPSTREAM=%s\n' "$UPSTREAM"
printf 'BACKUP=%s\n' "$BACKUP"
printf '回滚：tar -xzf %s -C /etc && nginx -t && systemctl reload nginx\n' "$BACKUP"
printf '============================================================\n'