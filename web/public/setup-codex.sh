#!/usr/bin/env bash
set -euo pipefail

# 飞心 (Flystar) Codex CLI / 桌面端一键安装与配置脚本 (macOS / Linux)
# 用法:
#   curl -fsSL https://api.flystarai.com/setup-codex.sh | bash -s -- --key 'sk-你的飞心密钥'
# 参数:
#   --key <KEY>         飞心 API Key (sk- 开头)
#   --model <MODEL_ID>  指定默认模型 ID (默认保留现有配置或写入 gpt-5.4)
#   --base-url <URL>    自定义接口地址 (默认 https://api.flystarai.com/v1)
#   --skip-install      跳过安装 Codex CLI，仅写入配置
#   --check             只读检查当前配置与环境
#   --uninstall         移除飞心写入的配置段

BASE_URL="https://api.flystarai.com/v1"
NPM_REGISTRY="https://registry.npmmirror.com"
API_KEY=""
MODEL_ID=""
SKIP_INSTALL=0
DO_CHECK=0
DO_UNINSTALL=0

info()  { printf '\033[36m[飞心]\033[0m %s\n' "$*"; }
ok()    { printf '\033[32m[完成]\033[0m %s\n' "$*"; }
warn()  { printf '\033[33m[提示]\033[0m %s\n' "$*"; }
err()   { printf '\033[31m[错误]\033[0m %s\n' "$*" >&2; }

while [ $# -gt 0 ]; do
  case "$1" in
    --key)
      API_KEY="${2:-}"; shift 2 ;;
    --model)
      MODEL_ID="${2:-}"; shift 2 ;;
    --base-url)
      BASE_URL="${2:-}"; shift 2 ;;
    --skip-install)
      SKIP_INSTALL=1; shift ;;
    --check)
      DO_CHECK=1; shift ;;
    --uninstall)
      DO_UNINSTALL=1; shift ;;
    -h|--help)
      sed -n '4,13p' "$0" 2>/dev/null || true
      exit 0 ;;
    *)
      err "未知参数: $1"; exit 1 ;;
  esac
done

BASE_URL="${BASE_URL%/}"
case "$BASE_URL" in
  */v1) ;;
  *) BASE_URL="$BASE_URL/v1" ;;
esac

CODEX_DIR="${CODEX_HOME:-$HOME/.codex}"
CONFIG_FILE="$CODEX_DIR/config.toml"

run_check() {
  info "正在检查 Codex 环境与飞心配置..."
  if command -v codex >/dev/null 2>&1; then
    ok "已检测到 Codex CLI: $(codex --version 2>/dev/null || command -v codex)"
  else
    warn "未检测到 codex 命令（若仅使用 Codex 桌面 App 可忽略）"
  fi
  if [ -f "$CONFIG_FILE" ]; then
    info "配置文件存在: $CONFIG_FILE"
    if grep -q 'model_provider = "feixin"' "$CONFIG_FILE" 2>/dev/null && grep -q "$BASE_URL" "$CONFIG_FILE" 2>/dev/null; then
      ok "已配置飞心 Provider ($BASE_URL)"
    else
      warn "配置文件中未检测到完整的飞心 Provider 配置"
    fi
  else
    warn "未找到配置文件: $CONFIG_FILE"
  fi
}

run_uninstall() {
  if [ ! -f "$CONFIG_FILE" ]; then
    warn "未找到 $CONFIG_FILE"
    return
  fi
  cp "$CONFIG_FILE" "$CONFIG_FILE.bak.$(date +%Y%m%d%H%M%S)"
  if command -v python3 >/dev/null 2>&1; then
    python3 - "$CONFIG_FILE" <<'PY'
import re, sys
p = sys.argv[1]
with open(p, "r", encoding="utf-8") as f:
    text = f.read()
text = re.sub(r'(?m)^model_provider\s*=\s*"feixin"\r?\n?', '', text)
text = re.sub(r'(?ms)^\[model_providers\.feixin\]\r?\n.*?(?=^\[|\Z)', '', text)
with open(p, "w", encoding="utf-8") as f:
    f.write(text.strip() + "\n" if text.strip() else "")
PY
    ok "已移除 $CONFIG_FILE 中的飞心配置（已自动备份原文件）"
  else
    warn "缺少 python3，请手动清理 $CONFIG_FILE 中的 feixin 配置段"
  fi
}

if [ "$DO_CHECK" -eq 1 ]; then
  run_check
  exit 0
fi

if [ "$DO_UNINSTALL" -eq 1 ]; then
  run_uninstall
  exit 0
fi

if [ -z "$API_KEY" ]; then
  if [ -t 0 ]; then
    printf "请输入飞心 API Key (sk- 开头): "
    read -r API_KEY
  fi
fi

if [ -z "$API_KEY" ]; then
  err "请通过 --key 'sk-你的飞心密钥' 传入飞心 API Key"
  exit 1
fi

if [ "$SKIP_INSTALL" -eq 0 ]; then
  if command -v codex >/dev/null 2>&1; then
    ok "已安装 Codex CLI: $(codex --version 2>/dev/null || echo 'ok')"
  elif command -v npm >/dev/null 2>&1; then
    info "正在通过国内 npm 镜像安装 @openai/codex（无需梯子）..."
    npm install -g @openai/codex --registry="$NPM_REGISTRY"
  else
    err "未检测到 npm，请先安装 Node.js (>=18) 后再执行本脚本。"
    exit 1
  fi
fi

mkdir -p "$CODEX_DIR"
if [ -f "$CONFIG_FILE" ]; then
  cp "$CONFIG_FILE" "$CONFIG_FILE.bak.$(date +%Y%m%d%H%M%S)"
fi

if command -v python3 >/dev/null 2>&1; then
  python3 - "$CONFIG_FILE" "$BASE_URL" "$API_KEY" "$MODEL_ID" <<'PY'
import os, re, sys
path, base_url, api_key, model_id = sys.argv[1:5]

def escape_toml_str(val):
    if any(c in val for c in ("\r", "\n", "\0")):
        raise ValueError("配置值不能包含换行或空字符")
    return val.replace("\\", "\\\\").replace('"', '\\"').replace("\t", "\\t")

base_url = escape_toml_str(base_url)
api_key = escape_toml_str(api_key)
model_id = escape_toml_str(model_id) if model_id else ""
text = ""
if os.path.exists(path):
    with open(path, "r", encoding="utf-8") as f:
        text = f.read()

# 拆分顶层键与节 ([section])
m = re.search(r'(?m)^\[', text)
top = text[:m.start()] if m else text
rest = text[m.start():] if m else ""

# 移除旧的 [model_providers.feixin]
rest = re.sub(r'(?ms)^\[model_providers\.feixin\]\r?\n.*?(?=^\[|\Z)', '', rest).strip()

if model_id:
    if re.search(r'(?m)^model\s*=', top):
        top = re.sub(r'(?m)^model\s*=.*$', f'model = "{model_id}"', top)
    else:
        top = f'model = "{model_id}"\n' + top
elif not re.search(r'(?m)^model\s*=', top):
    top = 'model = "gpt-5.4"\n' + top

if re.search(r'(?m)^model_provider\s*=', top):
    top = re.sub(r'(?m)^model_provider\s*=.*$', 'model_provider = "feixin"', top)
else:
    top = top.rstrip() + '\nmodel_provider = "feixin"\n'

if not re.search(r'(?m)^model_reasoning_effort\s*=', top):
    top = top.rstrip() + '\nmodel_reasoning_effort = "high"\n'

feixin_block = (
    '[model_providers.feixin]\n'
    'name = "飞心"\n'
    f'base_url = "{base_url}"\n'
    'wire_api = "responses"\n'
    'supports_websockets = false\n'
    f'experimental_bearer_token = "{api_key}"\n'
)

parts = [top.strip(), feixin_block.strip(), rest]
out = "\n\n".join(p for p in parts if p) + "\n"
with open(path, "w", encoding="utf-8") as f:
    f.write(out)
PY
else
  MODEL_TO_WRITE="${MODEL_ID:-gpt-5.4}"
  cat > "$CONFIG_FILE" <<EOF
model = "$MODEL_TO_WRITE"
model_provider = "feixin"
model_reasoning_effort = "high"

[model_providers.feixin]
name = "飞心"
base_url = "$BASE_URL"
wire_api = "responses"
supports_websockets = false
experimental_bearer_token = "$API_KEY"
EOF
fi

ok "已写入 Codex 配置: $CONFIG_FILE"
ok "配置完成！请完全退出 Codex CLI / 桌面客户端后重新打开，并新建会话测试使用。"
