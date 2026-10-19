import { useState } from 'react'

import { ActivityIcon, ArrowRightIcon } from './flystar-icons'

export function FlystarArchitecture() {
  const [activeTab, setActiveTab] = useState<'stream' | 'json'>('stream')

  return (
    <section
      id='architecture'
      className='border-b border-[var(--fs-border)] py-16 sm:py-20'
    >
      <div className='mx-auto max-w-7xl px-4 sm:px-6 lg:px-8'>
        {/* 标题部分 */}
        <div className='flex flex-col items-center text-center'>
          <div className='mb-3 inline-flex items-center gap-1.5 rounded border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-2.5 py-1 font-mono text-xs text-[var(--fs-text-secondary)]'>
            <ActivityIcon className='h-3.5 w-3.5 text-[var(--fs-accent)]' />
            <span>TRANSPARENT ARCHITECTURE</span>
          </div>
          <h2 className='text-2xl font-bold tracking-tight text-[var(--fs-text-primary)] sm:text-3xl'>
            一跳直达 · 中间没有转售方
          </h2>
          <p className='mt-2 max-w-2xl text-sm text-[var(--fs-text-secondary)]'>
            一个字节都不改动。你发送的请求，上游收到的请求，完全一致。
          </p>
        </div>

        {/* 链路流向示意图 (明确的盒子感、无蓝紫渐变) */}
        <div className='fs-box mt-10 p-6 sm:p-8'>
          <div className='grid grid-cols-1 items-center gap-4 lg:grid-cols-7'>
            {/* 节点 1：客户端应用 */}
            <div className='fs-box-subtle rounded-md border border-[var(--fs-border)] p-4 text-left lg:col-span-2'>
              <div className='flex items-center justify-between'>
                <span className='font-mono text-xs font-medium text-[var(--fs-text-muted)]'>
                  CLIENT APP
                </span>
                <span className='fs-badge'>调用方</span>
              </div>
              <h4 className='mt-2 text-sm font-semibold text-[var(--fs-text-primary)]'>
                你的应用 / 客户端
              </h4>
              <p className='mt-1 text-xs text-[var(--fs-text-secondary)]'>
                Python SDK / Node / cURL / Claude Code / Cherry Studio
              </p>
              <div className='mt-3 flex items-center gap-1.5 font-mono text-[11px] text-[var(--fs-text-muted)]'>
                <span className='h-1.5 w-1.5 rounded-full bg-[var(--fs-accent)]' />
                <span>BaseURL 指向 FLYSTAR</span>
              </div>
            </div>

            {/* 连线与传输 1 */}
            <div className='hidden flex-col items-center justify-center text-center lg:col-span-1 lg:flex'>
              <span className='mb-1 font-mono text-[10px] text-[var(--fs-text-muted)]'>
                TLS 1.3
              </span>
              <div className='flex w-full items-center'>
                <div className='h-[1px] flex-1 bg-[var(--fs-border-subtle)]' />
                <ArrowRightIcon className='h-3.5 w-3.5 shrink-0 text-[var(--fs-accent)]' />
              </div>
              <span className='mt-1 font-mono text-[10px] text-[var(--fs-text-secondary)]'>
                一跳直通
              </span>
            </div>

            {/* 节点 2：FLYSTAR 飞心 网关 */}
            <div className='fs-box relative rounded-md border-2 border-[var(--fs-accent-border)] bg-[var(--fs-accent-bg)]/20 p-5 text-left lg:col-span-3'>
              <div className='flex items-center justify-between'>
                <div className='flex items-center gap-2'>
                  <span className='fs-status-dot' />
                  <span className='font-mono text-xs font-bold text-[var(--fs-text-primary)]'>
                    FLYSTAR 智能网关
                  </span>
                </div>
                <span className='fs-badge fs-badge-featured'>0 字节持久化</span>
              </div>
              <div className='mt-3 grid grid-cols-2 gap-2 text-xs'>
                <div className='fs-box-subtle rounded border border-[var(--fs-border)] p-2'>
                  <span className='block text-[10px] text-[var(--fs-text-muted)]'>
                    内存转发
                  </span>
                  <span className='font-medium text-[var(--fs-text-primary)]'>
                    处理完即时销毁
                  </span>
                </div>
                <div className='fs-box-subtle rounded border border-[var(--fs-border)] p-2'>
                  <span className='block text-[10px] text-[var(--fs-text-muted)]'>
                    模型保真
                  </span>
                  <span className='font-medium text-[var(--fs-text-primary)]'>
                    点名哪个调哪个
                  </span>
                </div>
                <div className='fs-box-subtle rounded border border-[var(--fs-border)] p-2'>
                  <span className='block text-[10px] text-[var(--fs-text-muted)]'>
                    参数透传
                  </span>
                  <span className='font-medium text-[var(--fs-text-primary)]'>
                    tools/thinking 原样
                  </span>
                </div>
                <div className='fs-box-subtle rounded border border-[var(--fs-border)] p-2'>
                  <span className='block text-[10px] text-[var(--fs-text-muted)]'>
                    流式逐帧
                  </span>
                  <span className='font-medium text-[var(--fs-text-primary)]'>
                    首包延迟即官方延迟
                  </span>
                </div>
              </div>
            </div>

            {/* 连线与传输 2 */}
            <div className='hidden flex-col items-center justify-center text-center lg:col-span-1 lg:flex'>
              <span className='mb-1 font-mono text-[10px] text-[var(--fs-text-muted)]'>
                原厂通道
              </span>
              <div className='flex w-full items-center'>
                <div className='h-[1px] flex-1 bg-[var(--fs-border-subtle)]' />
                <ArrowRightIcon className='h-3.5 w-3.5 shrink-0 text-[var(--fs-accent)]' />
              </div>
              <span className='mt-1 font-mono text-[10px] text-[var(--fs-text-secondary)]'>
                0 级转售
              </span>
            </div>

            {/* 节点 3：官方模型集群 */}
            <div className='fs-box-subtle rounded-md border border-[var(--fs-border)] p-4 text-left lg:col-span-2'>
              <div className='flex items-center justify-between'>
                <span className='font-mono text-xs font-medium text-[var(--fs-text-muted)]'>
                  UPSTREAM PROVIDER
                </span>
                <span className='fs-badge'>官方原厂</span>
              </div>
              <h4 className='mt-2 text-sm font-semibold text-[var(--fs-text-primary)]'>
                大模型官方基础设施
              </h4>
              <p className='mt-1 text-xs text-[var(--fs-text-secondary)]'>
                Anthropic / OpenAI / Google / xAI / DeepSeek / 智谱
              </p>
              <div className='mt-3 flex items-center gap-1.5 font-mono text-[11px] text-[var(--fs-text-muted)]'>
                <span className='h-1.5 w-1.5 rounded-full bg-emerald-500' />
                <span>商业企业保障协议</span>
              </div>
            </div>
          </div>

          {/* 实时比对切换演示盒子 */}
          <div className='mt-8 border-t border-[var(--fs-border)] pt-6'>
            <div className='mb-4 flex flex-wrap items-center justify-between gap-2'>
              <div className='flex items-center gap-2'>
                <span className='text-xs font-semibold text-[var(--fs-text-primary)]'>
                  链路一致性验证演示：
                </span>
                <button
                  type='button'
                  onClick={() => setActiveTab('stream')}
                  className={`rounded border px-2.5 py-1 text-xs transition-colors ${
                    activeTab === 'stream'
                      ? 'border-[var(--fs-accent-border)] bg-[var(--fs-accent-bg)] font-medium text-[var(--fs-accent)]'
                      : 'border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] text-[var(--fs-text-secondary)]'
                  }`}
                >
                  SSE 流式逐帧分发 (Stream)
                </button>
                <button
                  type='button'
                  onClick={() => setActiveTab('json')}
                  className={`rounded border px-2.5 py-1 text-xs transition-colors ${
                    activeTab === 'json'
                      ? 'border-[var(--fs-accent-border)] bg-[var(--fs-accent-bg)] font-medium text-[var(--fs-accent)]'
                      : 'border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] text-[var(--fs-text-secondary)]'
                  }`}
                >
                  请求体与参数逐字节透传 (Payload)
                </button>
              </div>

              <span className='font-mono text-[11px] text-[var(--fs-text-muted)]'>
                Diff: 0 bytes mismatch (100% 吻合)
              </span>
            </div>

            <div className='grid grid-cols-1 gap-3 text-left font-mono text-xs md:grid-cols-2'>
              {/* 左侧 */}
              <div className='fs-code-wrapper p-3.5 text-slate-300'>
                <div className='mb-2 flex items-center justify-between border-b border-slate-800 pb-2 text-[11px] text-slate-400'>
                  <span>你客户端发出的内容</span>
                  <span className='text-emerald-400'>Client Egress</span>
                </div>
                {activeTab === 'stream' ? (
                  <pre className='overflow-x-auto leading-relaxed whitespace-pre text-slate-200'>
                    {`POST /v1/chat/completions HTTP/1.1
Content-Type: application/json
Accept: text/event-stream

{
  "model": "claude-opus-5-5",
  "messages": [{"role": "user", "content": "你好"}],
  "stream": true,
  "temperature": 0.7
}`}
                  </pre>
                ) : (
                  <pre className='overflow-x-auto leading-relaxed whitespace-pre text-slate-200'>
                    {`{
  "model": "claude-sonnet-5-5",
  "stream": false,
  "tools": [{"type": "function", ...}],
  "extended_thinking": {"budget_tokens": 4096}
}`}
                  </pre>
                )}
              </div>

              {/* 右侧 */}
              <div className='fs-code-wrapper p-3.5 text-slate-300'>
                <div className='mb-2 flex items-center justify-between border-b border-slate-800 pb-2 text-[11px] text-slate-400'>
                  <span>上游官方接收与返回</span>
                  <span className='text-emerald-400'>Upstream Ingress</span>
                </div>
                {activeTab === 'stream' ? (
                  <pre className='overflow-x-auto leading-relaxed whitespace-pre text-slate-200'>
                    {`data: {"id":"chatcmpl-fs1","choices":[{"delta":{"content":"你好"}}]}
data: {"id":"chatcmpl-fs1","choices":[{"delta":{"content":"！有什么"}}]}
data: {"id":"chatcmpl-fs1","choices":[{"delta":{"content":"可以帮你的吗？"}}]}
data: [DONE]

// 逐帧直接送达，中间绝不拼凑缓冲`}
                  </pre>
                ) : (
                  <pre className='overflow-x-auto leading-relaxed whitespace-pre text-slate-200'>
                    {`{
  "model": "claude-sonnet-5-5",
  "stream": false,
  "tools": [{"type": "function", ...}],
  "extended_thinking": {"budget_tokens": 4096}
}
// 原样送达，绝无静默替换与截断`}
                  </pre>
                )}
              </div>
            </div>
          </div>
        </div>

        {/* 3 大硬核指标盒子 */}
        <div className='mt-6 grid grid-cols-1 gap-4 sm:grid-cols-3'>
          <div className='fs-box p-4 text-center'>
            <div className='font-mono text-2xl font-bold text-[var(--fs-text-primary)]'>
              0 字节留存
            </div>
            <div className='mt-1 text-xs text-[var(--fs-text-secondary)]'>
              请求体只过内存 · 绝不落盘保存
            </div>
          </div>
          <div className='fs-box p-4 text-center'>
            <div className='font-mono text-2xl font-bold text-[var(--fs-text-primary)]'>
              1 跳到达
            </div>
            <div className='mt-1 text-xs text-[var(--fs-text-secondary)]'>
              中间无任何转售与倒卖层 · 原厂链路
            </div>
          </div>
          <div className='fs-box p-4 text-center'>
            <div className='font-mono text-2xl font-bold text-[var(--fs-text-primary)]'>
              100% 逐字透传
            </div>
            <div className='mt-1 text-xs text-[var(--fs-text-secondary)]'>
              SSE 逐帧直推 · 首包延迟就是官方延迟
            </div>
          </div>
        </div>
      </div>
    </section>
  )
}
