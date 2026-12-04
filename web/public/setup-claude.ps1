<#
.SYNOPSIS
飞心 (Flystar) Claude Code 一键安装与配置脚本 (Windows PowerShell)

.EXAMPLE
$k='sk-你的飞心密钥'; & ([scriptblock]::Create((irm https://api.flystarai.com/setup-claude.ps1))) -Key $k
#>
param(
  [string]$Key = "",
  [string]$BaseUrl = "https://api.flystarai.com",
  [switch]$VsCode,
  [switch]$SkipInstall,
  [switch]$Official,
  [switch]$Check,
  [switch]$Uninstall
)

$ErrorActionPreference = "Stop"
$BaseUrl = $BaseUrl.TrimEnd("/")
if ($BaseUrl.EndsWith("/v1")) { $BaseUrl = $BaseUrl.Substring(0, $BaseUrl.Length - 3) }
$NpmRegistry = "https://registry.npmmirror.com"
$ClaudeDir = Join-Path $env:USERPROFILE ".claude"
$SettingsFile = Join-Path $ClaudeDir "settings.json"
$VsCodeFile = Join-Path $env:APPDATA "Code\User\settings.json"

function Write-Info($msg) { Write-Host "[飞心] $msg" -ForegroundColor Cyan }
function Write-Ok($msg)   { Write-Host "[完成] $msg" -ForegroundColor Green }
function Write-Warn($msg) { Write-Host "[提示] $msg" -ForegroundColor Yellow }

function Write-Utf8NoBom([string]$Path, [string]$Content) {
  [System.IO.File]::WriteAllText($Path, $Content, [System.Text.UTF8Encoding]::new($false))
}

# 安全解析 JSON / JSONC（剥离字符串外的注释与尾随逗号），防止覆盖已有配置
function ConvertFrom-Jsonc([string]$Raw) {
  if ([string]::IsNullOrWhiteSpace($Raw)) { return @{} }
  $sb = [System.Text.StringBuilder]::new($Raw.Length)
  $inString = $false
  $escape = $false
  $i = 0
  while ($i -lt $Raw.Length) {
    $ch = $Raw[$i]
    if ($inString) {
      [void]$sb.Append($ch)
      if ($escape) {
        $escape = $false
      } elseif ($ch -eq '\') {
        $escape = $true
      } elseif ($ch -eq '"') {
        $inString = $false
      }
      $i++
      continue
    }
    if ($ch -eq '"') {
      $inString = $true
      [void]$sb.Append($ch)
      $i++
      continue
    }
    if ($ch -eq '/' -and ($i + 1) -lt $Raw.Length) {
      $next = $Raw[$i + 1]
      if ($next -eq '/') {
        $i += 2
        while ($i -lt $Raw.Length -and $Raw[$i] -ne "`n") { $i++ }
        continue
      }
      if ($next -eq '*') {
        $i += 2
        while (($i + 1) -lt $Raw.Length -and -not ($Raw[$i] -eq '*' -and $Raw[$i + 1] -eq '/')) { $i++ }
        $i += 2
        continue
      }
    }
    [void]$sb.Append($ch)
    $i++
  }
  $cleaned = [regex]::Replace($sb.ToString(), ',(\s*[\}\]])', '$1')
  $parsed = $cleaned | ConvertFrom-Json
  if ($null -eq $parsed) { return @{} }
  $map = @{}
  foreach ($p in $parsed.PSObject.Properties) { $map[$p.Name] = $p.Value }
  return $map
}

if ($Check) {
  Write-Info "正在检查 Claude Code 环境与飞心配置..."
  $cmd = Get-Command claude.cmd, claude.exe, claude -ErrorAction SilentlyContinue | Select-Object -First 1
  if ($cmd) {
    Write-Ok "已检测到 Claude Code CLI: $($cmd.Source)"
  } else {
    Write-Warn "未检测到 claude 命令（若仅使用桌面 App 或 VS Code 可忽略）"
  }
  if ($env:ANTHROPIC_API_KEY) {
    Write-Warn "检测到环境变量 ANTHROPIC_API_KEY，建议移除，避免覆盖飞心鉴权导致 401"
  }
  if (Test-Path $SettingsFile) {
    $raw = Get-Content $SettingsFile -Raw -Encoding UTF8
    if ($raw -match [regex]::Escape($BaseUrl)) {
      Write-Ok "已配置飞心地址: $BaseUrl ($SettingsFile)"
    } else {
      Write-Warn "配置文件中未检测到 $BaseUrl ($SettingsFile)"
    }
  } else {
    Write-Warn "未找到配置文件: $SettingsFile"
  }
  if ((Test-Path $VsCodeFile) -and ((Get-Content $VsCodeFile -Raw -Encoding UTF8) -match "claudeCode\.environmentVariables")) {
    Write-Ok "检测到 VS Code Claude Code 配置: $VsCodeFile"
  }
  return
}

if ($Uninstall) {
  if (Test-Path $SettingsFile) {
    $bak = "$SettingsFile.bak.$(Get-Date -Format 'yyyyMMddHHmmss')"
    Copy-Item $SettingsFile $bak -Force
    $obj = Get-Content $SettingsFile -Raw -Encoding UTF8 | ConvertFrom-Json
    if ($obj.env) {
      $obj.env.PSObject.Properties.Remove("ANTHROPIC_BASE_URL")
      $obj.env.PSObject.Properties.Remove("ANTHROPIC_AUTH_TOKEN")
    }
    Write-Utf8NoBom $SettingsFile (($obj | ConvertTo-Json -Depth 10) + "`n")
    Write-Ok "已移除 $SettingsFile 中的飞心配置（原文件已备份至 $bak）"
  } else {
    Write-Warn "未找到 $SettingsFile"
  }
  return
}

if (-not $Key) {
  $Key = Read-Host "请输入飞心 API Key (sk- 开头)"
}
if (-not $Key) {
  throw "请通过 -Key 'sk-你的飞心密钥' 传入飞心 API Key"
}

if (-not $SkipInstall) {
  $claudeCmd = Get-Command claude.cmd, claude.exe, claude -ErrorAction SilentlyContinue | Select-Object -First 1
  $npmCmd = Get-Command npm.cmd, npm -ErrorAction SilentlyContinue | Select-Object -First 1
  if ($claudeCmd) {
    Write-Ok "已安装 Claude Code CLI"
  } elseif ($Official) {
    Write-Info "正在通过官方脚本安装 Claude Code..."
    irm https://claude.ai/install.ps1 | iex
  } elseif ($npmCmd) {
    Write-Info "正在通过国内 npm 镜像安装 @anthropic-ai/claude-code（无需梯子）..."
    & $npmCmd.Source install -g @anthropic-ai/claude-code --registry=$NpmRegistry
    if ($LASTEXITCODE -ne 0) {
      throw "npm 安装 @anthropic-ai/claude-code 失败 (exit=$LASTEXITCODE)"
    }
  } else {
    throw "未检测到 npm，无法通过国内镜像安装。请先安装 Node.js (>=18)，或添加 -Official 参数使用官方安装脚本。"
  }
}

if (-not (Test-Path $ClaudeDir)) {
  New-Item -ItemType Directory -Path $ClaudeDir -Force | Out-Null
}
$data = @{}
if (Test-Path $SettingsFile) {
  Copy-Item $SettingsFile "$SettingsFile.bak.$(Get-Date -Format 'yyyyMMddHHmmss')" -Force
  $rawSettings = Get-Content $SettingsFile -Raw -Encoding UTF8
  try {
    $data = ConvertFrom-Jsonc $rawSettings
  } catch {
    throw "无法解析现有配置文件 $SettingsFile（已保留原文件与备份），请检查 JSON 格式后重试。"
  }
}
$envObj = @{}
if ($data.ContainsKey("env") -and $data["env"]) {
  foreach ($p in $data["env"].PSObject.Properties) { $envObj[$p.Name] = $p.Value }
}
$envObj["ANTHROPIC_BASE_URL"] = $BaseUrl
$envObj["ANTHROPIC_AUTH_TOKEN"] = $Key
$data["env"] = $envObj
Write-Utf8NoBom $SettingsFile (($data | ConvertTo-Json -Depth 10) + "`n")
Write-Ok "已写入 Claude Code 配置: $SettingsFile"

if ($VsCode) {
  $vsDir = Split-Path $VsCodeFile -Parent
  if (-not (Test-Path $vsDir)) { New-Item -ItemType Directory -Path $vsDir -Force | Out-Null }
  $vsData = @{}
  $vsCanWrite = $true
  if (Test-Path $VsCodeFile) {
    Copy-Item $VsCodeFile "$VsCodeFile.bak.$(Get-Date -Format 'yyyyMMddHHmmss')" -Force
    $rawVs = Get-Content $VsCodeFile -Raw -Encoding UTF8
    try {
      $vsData = ConvertFrom-Jsonc $rawVs
    } catch {
      $vsCanWrite = $false
      Write-Warn "现有 VS Code 配置文件无法解析为 JSON（已保留原文件），请手动将 claudeCode.environmentVariables 添加到 $VsCodeFile"
    }
  }
  if ($vsCanWrite) {
    $vsData["claudeCode.environmentVariables"] = @(
      @{ name = "ANTHROPIC_BASE_URL"; value = $BaseUrl },
      @{ name = "ANTHROPIC_AUTH_TOKEN"; value = $Key }
    )
    Write-Utf8NoBom $VsCodeFile (($vsData | ConvertTo-Json -Depth 10) + "`n")
    Write-Ok "已写入 VS Code 配置: $VsCodeFile（请完全退出 VS Code 后重新打开）"
  }
}

if ($env:ANTHROPIC_API_KEY) {
  Write-Warn "当前会话存在 ANTHROPIC_API_KEY 环境变量，请移除后重开 PowerShell，以免触发 401。"
}
if ((Get-ExecutionPolicy) -in @("Restricted", "AllSigned")) {
  Write-Warn "当前 PowerShell 执行策略为 $(Get-ExecutionPolicy)，若直接运行 claude 提示未签名，请改用 claude.cmd 启动，或执行: Set-ExecutionPolicy -Scope CurrentUser RemoteSigned"
}

Write-Ok "配置完成！请关闭当前 PowerShell 并重新打开一个新窗口，输入 claude 启动（输入 /status 确认 Base URL 为 $BaseUrl）。"
