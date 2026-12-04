<#
.SYNOPSIS
飞心 (Flystar) Codex CLI / 桌面端一键安装与配置脚本 (Windows PowerShell)

.EXAMPLE
$k='sk-你的飞心密钥'; & ([scriptblock]::Create((irm https://api.flystarai.com/setup-codex.ps1))) -Key $k
#>
param(
  [string]$Key = "",
  [string]$Model = "",
  [string]$BaseUrl = "https://api.flystarai.com/v1",
  [switch]$SkipInstall,
  [switch]$Check,
  [switch]$Uninstall
)

$ErrorActionPreference = "Stop"
$BaseUrl = $BaseUrl.TrimEnd("/")
if (-not $BaseUrl.EndsWith("/v1")) { $BaseUrl = "$BaseUrl/v1" }
$NpmRegistry = "https://registry.npmmirror.com"
$CodexDir = if ($env:CODEX_HOME) { $env:CODEX_HOME } else { Join-Path $env:USERPROFILE ".codex" }
$ConfigFile = Join-Path $CodexDir "config.toml"

function Write-Info($msg) { Write-Host "[飞心] $msg" -ForegroundColor Cyan }
function Write-Ok($msg)   { Write-Host "[完成] $msg" -ForegroundColor Green }
function Write-Warn($msg) { Write-Host "[提示] $msg" -ForegroundColor Yellow }

function Write-Utf8NoBom([string]$Path, [string]$Content) {
  [System.IO.File]::WriteAllText($Path, $Content, [System.Text.UTF8Encoding]::new($false))
}

function Escape-TomlBasicString([string]$Value) {
  if ($Value -match '[\r\n\0]') {
    throw "配置值不能包含换行或空字符"
  }
  return $Value.Replace('\', '\\').Replace('"', '\"').Replace("`t", '\t')
}

if ($Check) {
  Write-Info "正在检查 Codex 环境与飞心配置..."
  $cmd = Get-Command codex.cmd, codex.exe, codex -ErrorAction SilentlyContinue | Select-Object -First 1
  if ($cmd) {
    Write-Ok "已检测到 Codex CLI: $($cmd.Source)"
  } else {
    $desktopCli = Join-Path $env:LOCALAPPDATA "Programs\OpenAI\Codex\bin\codex.exe"
    if (Test-Path $desktopCli) {
      Write-Ok "已检测到 Codex 桌面版内置 CLI: $desktopCli"
    } else {
      Write-Warn "未检测到 codex 命令（若仅使用 Codex 桌面 App 可忽略）"
    }
  }
  if (Test-Path $ConfigFile) {
    $raw = Get-Content $ConfigFile -Raw -Encoding UTF8
    if (($raw -match 'model_provider\s*=\s*"feixin"') -and ($raw -match [regex]::Escape($BaseUrl))) {
      Write-Ok "已配置飞心 Provider ($BaseUrl): $ConfigFile"
    } else {
      Write-Warn "配置文件中未检测到完整的飞心 Provider 配置: $ConfigFile"
    }
  } else {
    Write-Warn "未找到配置文件: $ConfigFile"
  }
  return
}

if ($Uninstall) {
  if (Test-Path $ConfigFile) {
    $bak = "$ConfigFile.bak.$(Get-Date -Format 'yyyyMMddHHmmss')"
    Copy-Item $ConfigFile $bak -Force
    $text = Get-Content $ConfigFile -Raw -Encoding UTF8
    $text = [regex]::Replace($text, '(?m)^model_provider\s*=\s*"feixin"\r?\n?', '')
    $text = [regex]::Replace($text, '(?ms)^\[model_providers\.feixin\]\r?\n.*?(?=^\[|\z)', '')
    Write-Utf8NoBom $ConfigFile ($text.Trim() + "`n")
    Write-Ok "已移除 $ConfigFile 中的飞心配置（原文件已备份至 $bak）"
  } else {
    Write-Warn "未找到 $ConfigFile"
  }
  return
}

if (-not $Key) {
  $Key = Read-Host "请输入飞心 API Key (sk- 开头)"
}
if (-not $Key) {
  throw "请通过 -Key 'sk-你的飞心密钥' 传入飞心 API Key"
}

$EscapedKey = Escape-TomlBasicString $Key
$EscapedBaseUrl = Escape-TomlBasicString $BaseUrl
$EscapedModel = if ($Model) { Escape-TomlBasicString $Model } else { "" }

if (-not $SkipInstall) {
  $codexCmd = Get-Command codex.cmd, codex.exe, codex -ErrorAction SilentlyContinue | Select-Object -First 1
  $npmCmd = Get-Command npm.cmd, npm -ErrorAction SilentlyContinue | Select-Object -First 1
  if ($codexCmd) {
    Write-Ok "已安装 Codex CLI"
  } elseif ($npmCmd) {
    Write-Info "正在通过国内 npm 镜像安装 @openai/codex（无需梯子）..."
    & $npmCmd.Source install -g @openai/codex --registry=$NpmRegistry
    if ($LASTEXITCODE -ne 0) {
      throw "npm 安装 @openai/codex 失败 (exit=$LASTEXITCODE)"
    }
  } else {
    throw "未检测到 npm，请先安装 Node.js (>=18) 后再执行本脚本。"
  }
}

if (-not (Test-Path $CodexDir)) {
  New-Item -ItemType Directory -Path $CodexDir -Force | Out-Null
}

$text = ""
if (Test-Path $ConfigFile) {
  Copy-Item $ConfigFile "$ConfigFile.bak.$(Get-Date -Format 'yyyyMMddHHmmss')" -Force
  $text = Get-Content $ConfigFile -Raw -Encoding UTF8
}

$secMatch = [regex]::Match($text, '(?m)^\[')
$top = if ($secMatch.Success) { $text.Substring(0, $secMatch.Index) } else { $text }
$rest = if ($secMatch.Success) { $text.Substring($secMatch.Index) } else { "" }
$rest = [regex]::Replace($rest, '(?ms)^\[model_providers\.feixin\]\r?\n.*?(?=^\[|\z)', '').Trim()

if ($EscapedModel) {
  if ($top -match '(?m)^model\s*=') {
    $top = [regex]::Replace($top, '(?m)^model\s*=.*$', "model = `"$EscapedModel`"")
  } else {
    $top = "model = `"$EscapedModel`"`n" + $top
  }
} elseif (-not ($top -match '(?m)^model\s*=')) {
  $top = "model = `"gpt-5.4`"`n" + $top
}

if ($top -match '(?m)^model_provider\s*=') {
  $top = [regex]::Replace($top, '(?m)^model_provider\s*=.*$', 'model_provider = "feixin"')
} else {
  $top = $top.TrimEnd() + "`nmodel_provider = `"feixin`"`n"
}

if (-not ($top -match '(?m)^model_reasoning_effort\s*=')) {
  $top = $top.TrimEnd() + "`nmodel_reasoning_effort = `"high`"`n"
}

$feixinBlock = @"
[model_providers.feixin]
name = "飞心"
base_url = "$EscapedBaseUrl"
wire_api = "responses"
supports_websockets = false
experimental_bearer_token = "$EscapedKey"
"@

$parts = @($top.Trim(), $feixinBlock.Trim(), $rest) | Where-Object { $_ -and $_.Trim() -ne "" }
$out = ($parts -join "`n`n") + "`n"
Write-Utf8NoBom $ConfigFile $out

Write-Ok "已写入 Codex 配置: $ConfigFile"
if ((Get-ExecutionPolicy) -in @("Restricted", "AllSigned")) {
  Write-Warn "当前 PowerShell 执行策略为 $(Get-ExecutionPolicy)，若直接运行 codex 提示未签名，请改用 codex.cmd 启动，或执行: Set-ExecutionPolicy -Scope CurrentUser RemoteSigned"
}
Write-Ok "配置完成！请完全退出 Codex CLI / 桌面客户端后重新打开，并新建会话测试使用。"
