import React, { useState } from 'react'
import { TerminalIcon, CopyIcon, CheckIcon, CodeIcon } from './flystar-icons'

export function FlystarQuickstart() {
  const [activeTab, setActiveTab] = useState<'claude-code' | 'python' | 'curl' | 'clients'>('claude-code')
  const [copiedKey, setCopiedKey] = useState<string | null>(null)
  const [claudeEnvOS, setClaudeEnvOS] = useState<'bash' | 'powershell' | 'cmd'>('bash')

  const copyCode = (codeText: string, key: string) => {
    navigator.clipboard.writeText(codeText)
    setCopiedKey(key)
    setTimeout(() => {
      setCopiedKey(null)
    }, 2000)
  }

  const getClaudeCodeSnippet = () => {
    if (claudeEnvOS === 'bash') {
      return `export ANTHROPIC_BASE_URL="https://api.flystarglobal.com"
export ANTHROPIC_API_KEY="sk-your-flystar-key"

# 启动 Claude Code
claude`
    } else if (claudeEnvOS === 'powershell') {
      return `$env:ANTHROPIC_BASE_URL="https://api.flystarglobal.com"
$env:ANTHROPIC_API_KEY="sk-your-flystar-key"

# 启动 Claude Code
claude`
    } else {
      return `set ANTHROPIC_BASE_URL=https://api.flystarglobal.com
set ANTHROPIC_API_KEY=sk-your-flystar-key

:: 启动 Claude Code
claude`
    }
  }

  const pythonSnippet = `from openai import OpenAI

# 仅需修改 base_url 与 api_key
client = OpenAI(
    base_url="https://api.flystarglobal.com/v1",
    api_key="sk-your-flystar-key",
)

response = client.chat.completions.create(
    model="claude-sonnet-5-5",  # 或 gpt-6.1-sol / grok-4.7 等
    messages=[
        {"role": "user", "content": "你好，请写一个高性能并发网关设计方案"}
    ],
    stream=True,
)

for chunk in response:
    content = chunk.choices[0].delta.content or ""
    print(content, end="", flush=True)`

  const curlSnippet = `curl https://api.flystarglobal.com/v1/chat/completions \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer sk-your-flystar-key" \\
  -d '{
    "model": "claude-opus-5-5",
    "messages": [{"role": "user", "content": "Hello FLYSTAR!"}],
    "stream": false
  }'`

  return (
    <section id='quickstart' className='border-b border-[var(--fs-border)] py-16 sm:py-20'>
      <div className='mx-auto max-w-7xl px-4 sm:px-6 lg:px-8'>
        {/* 标题 */}
        <div className='flex flex-col items-center text-center'>
          <div className='mb-3 inline-flex items-center gap-1.5 rounded border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-2.5 py-1 text-xs font-mono text-[var(--fs-text-secondary)]'>
            <CodeIcon className='h-3.5 w-3.5 text-[var(--fs-accent)]' />
            <span>DEVELOPER QUICKSTART</span>
          </div>
          <h2 className='text-2xl font-bold tracking-tight text-[var(--fs-text-primary)] sm:text-3xl'>
            两分钟极速接入 · 改一行 base_url 就行
          </h2>
          <p className='mt-2 max-w-2xl text-sm text-[var(--fs-text-secondary)]'>
            其它代码原样保留。全面兼容 OpenAI SDK、Anthropic SDK、Claude Code 及各类主流客户端。
          </p>
        </div>

        {/* 快速接入卡片 (盒子感) */}
        <div className='mt-10 fs-box overflow-hidden'>
          {/* Tab 导航头 */}
          <div className='flex flex-wrap items-center justify-between border-b border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-4 py-3'>
            <div className='flex items-center gap-2'>
              <button
                type='button'
                onClick={() => setActiveTab('claude-code')}
                className={`flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded transition-colors ${
                  activeTab === 'claude-code'
                    ? 'bg-[var(--fs-surface)] text-[var(--fs-text-primary)] border border-[var(--fs-border)] font-semibold'
                    : 'text-[var(--fs-text-secondary)] hover:text-[var(--fs-text-primary)]'
                }`}
              >
                <TerminalIcon className='h-3.5 w-3.5' />
                <span>Claude Code</span>
                <span className='fs-badge text-[10px] px-1 py-0'>推荐</span>
              </button>

              <button
                type='button'
                onClick={() => setActiveTab('python')}
                className={`flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded transition-colors ${
                  activeTab === 'python'
                    ? 'bg-[var(--fs-surface)] text-[var(--fs-text-primary)] border border-[var(--fs-border)] font-semibold'
                    : 'text-[var(--fs-text-secondary)] hover:text-[var(--fs-text-primary)]'
                }`}
              >
                <span>OpenAI / Python SDK</span>
              </button>

              <button
                type='button'
                onClick={() => setActiveTab('curl')}
                className={`flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded transition-colors ${
                  activeTab === 'curl'
                    ? 'bg-[var(--fs-surface)] text-[var(--fs-text-primary)] border border-[var(--fs-border)] font-semibold'
                    : 'text-[var(--fs-text-secondary)] hover:text-[var(--fs-text-primary)]'
                }`}
              >
                <span>cURL / REST API</span>
              </button>

              <button
                type='button'
                onClick={() => setActiveTab('clients')}
                className={`flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded transition-colors ${
                  activeTab === 'clients'
                    ? 'bg-[var(--fs-surface)] text-[var(--fs-text-primary)] border border-[var(--fs-border)] font-semibold'
                    : 'text-[var(--fs-text-secondary)] hover:text-[var(--fs-text-primary)]'
                }`}
              >
                <span>桌面客户端 (Cherry/Cursor等)</span>
              </button>
            </div>

            {/* 如果是 Claude Code，显示系统切换 */}
            {activeTab === 'claude-code' && (
              <div className='flex items-center gap-1 text-[11px] font-mono text-[var(--fs-text-muted)]'>
                <span>系统环境：</span>
                <button
                  type='button'
                  onClick={() => setClaudeEnvOS('bash')}
                  className={`px-2 py-0.5 rounded ${claudeEnvOS === 'bash' ? 'bg-[var(--fs-surface)] text-[var(--fs-text-primary)] border border-[var(--fs-border)]' : 'hover:text-[var(--fs-text-primary)]'}`}
                >
                  macOS / Linux
                </button>
                <button
                  type='button'
                  onClick={() => setClaudeEnvOS('powershell')}
                  className={`px-2 py-0.5 rounded ${claudeEnvOS === 'powershell' ? 'bg-[var(--fs-surface)] text-[var(--fs-text-primary)] border border-[var(--fs-border)]' : 'hover:text-[var(--fs-text-primary)]'}`}
                >
                  PowerShell
                </button>
                <button
                  type='button'
                  onClick={() => setClaudeEnvOS('cmd')}
                  className={`px-2 py-0.5 rounded ${claudeEnvOS === 'cmd' ? 'bg-[var(--fs-surface)] text-[var(--fs-text-primary)] border border-[var(--fs-border)]' : 'hover:text-[var(--fs-text-primary)]'}`}
                >
                  CMD
                </button>
              </div>
            )}
          </div>

          {/* 代码展示与复制区 */}
          <div className='relative p-5 fs-code-wrapper rounded-none border-0 text-slate-200 font-mono text-xs leading-relaxed'>
            {activeTab === 'claude-code' && (
              <>
                <button
                  type='button'
                  onClick={() => copyCode(getClaudeCodeSnippet(), 'claude')}
                  className='absolute right-4 top-4 flex items-center gap-1.5 rounded border border-slate-700 bg-slate-800/80 px-2.5 py-1 text-[11px] text-slate-300 hover:text-white transition-colors'
                >
                  {copiedKey === 'claude' ? (
                    <>
                      <CheckIcon className='h-3.5 w-3.5 text-emerald-400' />
                      <span className='text-emerald-400'>已复制</span>
                    </>
                  ) : (
                    <>
                      <CopyIcon className='h-3.5 w-3.5' />
                      <span>复制代码</span>
                    </>
                  )}
                </button>
                <pre className='overflow-x-auto whitespace-pre'>{getClaudeCodeSnippet()}</pre>
                <div className='mt-4 pt-3 border-t border-slate-800 text-[11px] text-slate-400'>
                  提示：支持 Claude Code 原生 Extended Thinking、Tool Use 与 Prompt Cache 自动命中优化。
                </div>
              </>
            )}

            {activeTab === 'python' && (
              <>
                <button
                  type='button'
                  onClick={() => copyCode(pythonSnippet, 'python')}
                  className='absolute right-4 top-4 flex items-center gap-1.5 rounded border border-slate-700 bg-slate-800/80 px-2.5 py-1 text-[11px] text-slate-300 hover:text-white transition-colors'
                >
                  {copiedKey === 'python' ? (
                    <>
                      <CheckIcon className='h-3.5 w-3.5 text-emerald-400' />
                      <span className='text-emerald-400'>已复制</span>
                    </>
                  ) : (
                    <>
                      <CopyIcon className='h-3.5 w-3.5' />
                      <span>复制代码</span>
                    </>
                  )}
                </button>
                <pre className='overflow-x-auto whitespace-pre'>{pythonSnippet}</pre>
              </>
            )}

            {activeTab === 'curl' && (
              <>
                <button
                  type='button'
                  onClick={() => copyCode(curlSnippet, 'curl')}
                  className='absolute right-4 top-4 flex items-center gap-1.5 rounded border border-slate-700 bg-slate-800/80 px-2.5 py-1 text-[11px] text-slate-300 hover:text-white transition-colors'
                >
                  {copiedKey === 'curl' ? (
                    <>
                      <CheckIcon className='h-3.5 w-3.5 text-emerald-400' />
                      <span className='text-emerald-400'>已复制</span>
                    </>
                  ) : (
                    <>
                      <CopyIcon className='h-3.5 w-3.5' />
                      <span>复制代码</span>
                    </>
                  )}
                </button>
                <pre className='overflow-x-auto whitespace-pre'>{curlSnippet}</pre>
              </>
            )}

            {activeTab === 'clients' && (
              <div className='text-slate-300 space-y-4'>
                <div className='text-xs text-slate-400'>
                  适用于 Cherry Studio、Chatbox、NextChat、Cursor、Cline、Windsurf 等任意支持自定义 API Key 的工具：
                </div>
                <div className='grid grid-cols-1 md:grid-cols-2 gap-3 text-xs'>
                  <div className='border border-slate-800 rounded p-3 bg-slate-900/60'>
                    <div className='text-[11px] text-slate-400 font-bold'>OpenAI 兼容协议配置：</div>
                    <div className='mt-2 flex items-center justify-between'>
                      <span className='text-slate-400'>API 域名：</span>
                      <code className='text-emerald-400'>https://api.flystarglobal.com/v1</code>
                    </div>
                    <div className='mt-1 flex items-center justify-between'>
                      <span className='text-slate-400'>API Key：</span>
                      <code className='text-slate-300'>在控制台创建的令牌 (sk-...)</code>
                    </div>
                  </div>

                  <div className='border border-slate-800 rounded p-3 bg-slate-900/60'>
                    <div className='text-[11px] text-slate-400 font-bold'>Anthropic 兼容协议配置：</div>
                    <div className='mt-2 flex items-center justify-between'>
                      <span className='text-slate-400'>API 域名：</span>
                      <code className='text-emerald-400'>https://api.flystarglobal.com</code>
                    </div>
                    <div className='mt-1 flex items-center justify-between'>
                      <span className='text-slate-400'>请求头字段：</span>
                      <code className='text-slate-300'>x-api-key: sk-...</code>
                    </div>
                  </div>
                </div>
              </div>
            )}
          </div>
        </div>
      </div>
    </section>
  )
}
