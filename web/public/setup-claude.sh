#!/usr/bin/env bash
set -euo pipefail

# 飞心 (Flystar) Claude Code 一键安装与配置脚本 (macOS / Linux)
# 用法:
#   curl -fsSL https://api.flystarai.com/setup-claude.sh | bash -s -- --key 'sk-你的飞心密钥'
# 参数:
#   --key <KEY>         飞心 API Key (sk- 开头)
#   --base-url <URL>    自定义接口地址 (默认 https://api.flystarai.com)
#   --vscode            同时配置 VS Code 用户设置
#   --skip-install      跳过安装 Claude Code CLI，仅写入配置
#   --official          使用官方安装脚本 (需要能访问 claude.ai 的网络)
#   --check             只读检查当前配置与环境
#   --uninstall         移除飞心写入的配置

BASE_URL="https://api.flystarai.com"
NPM_REGISTRY="https://registry.npmmirror.com"
API_KEY=""
DO_VSCODE=0
SKIP_INSTALL=0
USE_OFFICIAL=0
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
    --base-url)
      BASE_URL="${2:-}"; shift 2 ;;
    --vscode)
      DO_VSCODE=1; shift ;;
    --skip-install)
      SKIP_INSTALL=1; shift ;;
    --official)
      USE_OFFICIAL=1; shift ;;
    --check)
      DO_CHECK=1; shift ;;
    --uninstall)
      DO_UNINSTALL=1; shift ;;
    -h|--help)
      sed -n '4,14p' "$0" 2>/dev/null || true
      exit 0 ;;
    *)
      err "未知参数: $1"; exit 1 ;;
  esac
done

BASE_URL="${BASE_URL%/}"
BASE_URL="${BASE_URL%/v1}"
CLAUDE_DIR="$HOME/.claude"
SETTINGS_FILE="$CLAUDE_DIR/settings.json"

detect_vscode_settings() {
  case "$(uname -s)" in
    Darwin) echo "$HOME/Library/Application Support/Code/User/settings.json" ;;
    *)      echo "$HOME/.config/Code/User/settings.json" ;;
  esac
}

run_check() {
  info "正在检查 Claude Code 环境与飞心配置..."
  if command -v claude >/dev/null 2>&1; then
    ok "已检测到 Claude Code CLI: $(claude --version 2>/dev/null || command -v claude)"
  else
    warn "未检测到 claude 命令（若仅使用桌面 App 或 VS Code 可忽略）"
  fi
  if [ -n "${ANTHROPIC_API_KEY:-}" ]; then
    warn "检测到环境变量 ANTHROPIC_API_KEY，建议取消该变量，避免覆盖飞心鉴权导致 401"
  fi
  if [ -f "$SETTINGS_FILE" ]; then
    info "配置文件存在: $SETTINGS_FILE"
    if grep -q "$BASE_URL" "$SETTINGS_FILE" 2>/dev/null; then
      ok "已配置飞心地址: $BASE_URL"
    else
      warn "配置文件中未检测到 $BASE_URL"
    fi
  else
    warn "未找到配置文件: $SETTINGS_FILE"
  fi
  local vs_file
  vs_file="$(detect_vscode_settings)"
  if [ -f "$vs_file" ] && grep -q "claudeCode.environmentVariables" "$vs_file" 2>/dev/null; then
    ok "检测到 VS Code Claude Code 配置: $vs_file"
  fi
}

run_uninstall() {
  if [ -f "$SETTINGS_FILE" ] && command -v python3 >/dev/null 2>&1; then
    cp "$SETTINGS_FILE" "$SETTINGS_FILE.bak.$(date +%Y%m%d%H%M%S)"
    python3 - "$SETTINGS_FILE" <<'PY'
import json, sys
p = sys.argv[1]
with open(p, "r", encoding="utf-8") as f:
    data = json.load(f)
env = data.get("env")
if isinstance(env, dict):
    env.pop("ANTHROPIC_BASE_URL", None)
    env.pop("ANTHROPIC_AUTH_TOKEN", None)
    if not env:
        data.pop("env", None)
with open(p, "w", encoding="utf-8") as f:
    json.dump(data, f, indent=2, ensure_ascii=False)
    f.write("\n")
PY
    ok "已移除 $SETTINGS_FILE 中的飞心配置（已自动备份原文件）"
  else
    warn "未找到可清理的 $SETTINGS_FILE 或缺少 python3，请手动检查"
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
  if command -v claude >/dev/null 2>&1; then
    ok "已安装 Claude Code: $(claude --version 2>/dev/null || echo 'ok')"
  elif [ "$USE_OFFICIAL" -eq 1 ]; then
    info "正在通过官方脚本安装 Claude Code..."
    curl -fsSL https://claude.ai/install.sh | bash
  elif command -v npm >/dev/null 2>&1; then
    info "正在通过国内 npm 镜像安装 @anthropic-ai/claude-code（无需梯子）..."
    npm install -g @anthropic-ai/claude-code --registry="$NPM_REGISTRY"
  else
    err "未检测到 npm，无法通过国内镜像安装。请先安装 Node.js (>=18)，或添加 --official 使用官方安装脚本。"
    exit 1
  fi
fi

mkdir -p "$CLAUDE_DIR"
if [ -f "$SETTINGS_FILE" ]; then
  cp "$SETTINGS_FILE" "$SETTINGS_FILE.bak.$(date +%Y%m%d%H%M%S)"
fi

if command -v python3 >/dev/null 2>&1; then
  python3 - "$SETTINGS_FILE" "$BASE_URL" "$API_KEY" <<'PY'
import json, os, sys
path, base_url, api_key = sys.argv[1:4]
data = {}
if os.path.exists(path):
    try:
        with open(path, "r", encoding="utf-8") as f:
            data = json.load(f)
    except Exception:
        data = {}
if not isinstance(data, dict):
    data = {}
env = data.get("env")
if not isinstance(env, dict):
    env = {}
env["ANTHROPIC_BASE_URL"] = base_url
env["ANTHROPIC_AUTH_TOKEN"] = api_key
data["env"] = env
with open(path, "w", encoding="utf-8") as f:
    json.dump(data, f, indent=2, ensure_ascii=False)
    f.write("\n")
PY
elif command -v node >/dev/null 2>&1; then
  node - "$SETTINGS_FILE" "$BASE_URL" "$API_KEY" <<'JS'
const fs = require("fs");
const [path, baseUrl, apiKey] = process.argv.slice(2);
let data = {};
try { data = JSON.parse(fs.readFileSync(path, "utf8")); } catch {}
if (!data || typeof data !== "object") data = {};
if (!data.env || typeof data.env !== "object") data.env = {};
data.env.ANTHROPIC_BASE_URL = baseUrl;
data.env.ANTHROPIC_AUTH_TOKEN = apiKey;
fs.writeFileSync(path, JSON.stringify(data, null, 2) + "\n", "utf8");
JS
else
  cat > "$SETTINGS_FILE" <<EOF
{
  "env": {
    "ANTHROPIC_BASE_URL": "$BASE_URL",
    "ANTHROPIC_AUTH_TOKEN": "$API_KEY"
  }
}
EOF
fi
ok "已写入 Claude Code 配置: $SETTINGS_FILE"

if [ "$DO_VSCODE" -eq 1 ]; then
  VS_FILE="$(detect_vscode_settings)"
  mkdir -p "$(dirname "$VS_FILE")"
  if [ -f "$VS_FILE" ]; then
    cp "$VS_FILE" "$VS_FILE.bak.$(date +%Y%m%d%H%M%S)"
  fi
  if command -v python3 >/dev/null 2>&1; then
    if python3 - "$VS_FILE" "$BASE_URL" "$API_KEY" <<'PY'
import json, os, re, sys
path, base_url, api_key = sys.argv[1:4]

def strip_jsonc(raw):
    out, in_str, esc, i, n = [], False, False, 0, len(raw)
    while i < n:
        ch = raw[i]
        if in_str:
            out.append(ch)
            if esc: esc = False
            elif ch == "\\": esc = True
            elif ch == '"': in_str = False
            i += 1
        elif ch == '"':
            in_str = True
            out.append(ch)
            i += 1
        elif ch == "/" and i + 1 < n and raw[i + 1] == "/":
            i += 2
            while i < n and raw[i] != "\n": i += 1
        elif ch == "/" and i + 1 < n and raw[i + 1] == "*":
            i += 2
            while i + 1 < n and not (raw[i] == "*" and raw[i + 1] == "/"): i += 1
            i += 2
        else:
            out.append(ch)
            i += 1
    return re.sub(r",(\s*[}\]])", r"\1", "".join(out))

data = {}
if os.path.exists(path):
    with open(path, "r", encoding="utf-8") as f:
        raw = f.read()
    if raw.strip():
        data = json.loads(strip_jsonc(raw))
if not isinstance(data, dict):
    raise ValueError("VS Code settings root is not a JSON object")
data["claudeCode.environmentVariables"] = [
    {"name": "ANTHROPIC_BASE_URL", "value": base_url},
    {"name": "ANTHROPIC_AUTH_TOKEN", "value": api_key},
]
with open(path, "w", encoding="utf-8") as f:
    json.dump(data, f, indent=2, ensure_ascii=False)
    f.write("\n")
PY
    then
      ok "已写入 VS Code 配置: $VS_FILE（请完全退出 VS Code 后重新打开）"
    else
      warn "现有 VS Code 配置文件无法解析（已保留原文件），请手动将 claudeCode.environmentVariables 加入 $VS_FILE"
    fi
  else
    warn "缺少 python3，请手动将 claudeCode.environmentVariables 加入 $VS_FILE"
  fi
fi

if [ -n "${ANTHROPIC_API_KEY:-}" ]; then
  warn "当前终端存在 ANTHROPIC_API_KEY 环境变量，请执行 unset ANTHROPIC_API_KEY 或重开终端，以免触发 401。"
fi

ok "配置完成！请关闭当前终端并重新打开一个新窗口，输入 claude 启动（输入 /status 确认 Base URL 为 $BASE_URL）。"
