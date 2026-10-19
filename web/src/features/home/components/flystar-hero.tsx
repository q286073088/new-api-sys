import { Link } from '@tanstack/react-router'

import {
  ShieldCheckIcon,
  CpuIcon,
  ZapIcon,
  LockIcon,
  ArrowRightIcon,
  CodeIcon,
  LayersIcon,
} from './flystar-icons'

export function FlystarHero() {
  return (
    <section className='relative border-b border-[var(--fs-border)] py-16 sm:py-24'>
      <div className='mx-auto max-w-7xl px-4 sm:px-6 lg:px-8'>
        {/* 顶部标语与声明徽章 */}
        <div className='flex flex-col items-center text-center'>
          <div className='mb-6 inline-flex items-center gap-2 rounded-full border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-3.5 py-1.5 text-xs font-medium text-[var(--fs-text-secondary)]'>
            <span className='fs-status-dot' />
            <span className='font-mono tracking-wider text-[var(--fs-text-primary)] uppercase'>
              FLYSTAR AI Gateway
            </span>
            <span className='text-[var(--fs-border-subtle)]'>/</span>
            <span>数据主权优先 · 端到端原生透传</span>
          </div>

          {/* 主标题 */}
          <h1 className='text-4xl font-extrabold tracking-tight text-[var(--fs-text-primary)] sm:text-5xl md:text-6xl'>
            多元模型，<span className='text-[var(--fs-accent)]'>一处调用</span>
          </h1>

          {/* 核心价值宣示 */}
          <p className='mt-4 text-xl font-medium text-[var(--fs-text-primary)] sm:text-2xl'>
            数据属于用户，模型忠于选择。
          </p>

          <p className='mx-auto mt-4 max-w-3xl text-sm leading-relaxed text-[var(--fs-text-secondary)] sm:text-base'>
            <strong className='font-semibold text-[var(--fs-text-primary)]'>
              FLYSTAR飞心
            </strong>{' '}
            默认不保存聊天记录，不替换你选择的模型。所有调用链路均自主建设与维护——不让你的数据流经任何我们无法负责的环节，也不让你的请求在你看不见的地方被一次次转发。
            <br className='hidden sm:inline' />
            <span className='font-medium text-[var(--fs-text-primary)]'>
              透明，不是承诺，而是我们的默认方式。
            </span>
          </p>

          {/* 行动按钮群 */}
          <div className='mt-8 flex flex-wrap items-center justify-center gap-3'>
            <Link
              to='/dashboard'
              className='inline-flex items-center gap-2 rounded-md bg-[var(--fs-text-primary)] px-6 py-2.5 text-sm font-semibold text-[var(--fs-surface)] transition-opacity hover:opacity-90'
            >
              <span>进入控制台</span>
              <ArrowRightIcon className='h-4 w-4' />
            </Link>

            <a
              href='#quickstart'
              className='inline-flex items-center gap-2 rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface)] px-5 py-2.5 text-sm font-medium text-[var(--fs-text-primary)] transition-colors hover:bg-[var(--fs-surface-subtle)]'
            >
              <CodeIcon className='h-4 w-4 text-[var(--fs-text-muted)]' />
              <span>查看接入指南</span>
            </a>

            <a
              href='#models'
              className='inline-flex items-center gap-2 rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-5 py-2.5 text-sm font-medium text-[var(--fs-text-secondary)] transition-colors hover:text-[var(--fs-text-primary)]'
            >
              <LayersIcon className='h-4 w-4 text-[var(--fs-text-muted)]' />
              <span>浏览 42+ 最新模型</span>
            </a>
          </div>

          {/* 兼容性小标签 */}
          <div className='mt-6 flex flex-wrap items-center justify-center gap-2 text-xs text-[var(--fs-text-muted)]'>
            <span className='fs-badge'>兼容 Anthropic SDK</span>
            <span className='fs-badge'>兼容 OpenAI SDK</span>
            <span className='fs-badge'>Prompt Cache 原生支持</span>
            <span className='fs-badge'>Extended Thinking 原生透传</span>
            <span className='fs-badge'>Tool Use 全面支持</span>
          </div>
        </div>

        {/* 4 大核心安全承诺盒子 (Grid 布局，盒子感) */}
        <div className='mt-16 grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4'>
          <div className='fs-box p-5'>
            <div className='flex items-center gap-3'>
              <div className='flex h-10 w-10 shrink-0 items-center justify-center rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] text-[var(--fs-accent)]'>
                <ShieldCheckIcon className='h-5 w-5' />
              </div>
              <div>
                <h3 className='text-sm font-semibold text-[var(--fs-text-primary)]'>
                  请求只过内存
                </h3>
                <p className='text-xs text-[var(--fs-text-muted)]'>
                  不落盘 · 不留存
                </p>
              </div>
            </div>
            <p className='mt-3 text-xs leading-relaxed text-[var(--fs-text-secondary)]'>
              请求体在内存转发完成后即时销毁，数据库与磁盘中不落任何业务 Prompt
              与对话文本。
            </p>
          </div>

          <div className='fs-box p-5'>
            <div className='flex items-center gap-3'>
              <div className='flex h-10 w-10 shrink-0 items-center justify-center rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] text-[var(--fs-accent)]'>
                <CpuIcon className='h-5 w-5' />
              </div>
              <div>
                <h3 className='text-sm font-semibold text-[var(--fs-text-primary)]'>
                  不进模型训练
                </h3>
                <p className='text-xs text-[var(--fs-text-muted)]'>
                  Prompt 绝对零训练
                </p>
              </div>
            </div>
            <p className='mt-3 text-xs leading-relaxed text-[var(--fs-text-secondary)]'>
              上游采用官方商业企业协议通道，保障用户输入不被任何大模型作为预训练或微调语料。
            </p>
          </div>

          <div className='fs-box p-5'>
            <div className='flex items-center gap-3'>
              <div className='flex h-10 w-10 shrink-0 items-center justify-center rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] text-[var(--fs-accent)]'>
                <ZapIcon className='h-5 w-5' />
              </div>
              <div>
                <h3 className='text-sm font-semibold text-[var(--fs-text-primary)]'>
                  原样逐字节透传
                </h3>
                <p className='text-xs text-[var(--fs-text-muted)]'>
                  不裁剪 · 不注入
                </p>
              </div>
            </div>
            <p className='mt-3 text-xs leading-relaxed text-[var(--fs-text-secondary)]'>
              绝不静默注入任何系统前缀提示词，不私自截断上下文，上游输出字节逐帧原样传递给你的客户端。
            </p>
          </div>

          <div className='fs-box p-5'>
            <div className='flex items-center gap-3'>
              <div className='flex h-10 w-10 shrink-0 items-center justify-center rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] text-[var(--fs-accent)]'>
                <LockIcon className='h-5 w-5' />
              </div>
              <div>
                <h3 className='text-sm font-semibold text-[var(--fs-text-primary)]'>
                  全程传输加密
                </h3>
                <p className='text-xs text-[var(--fs-text-muted)]'>
                  TLS 1.3 端到端
                </p>
              </div>
            </div>
            <p className='mt-3 text-xs leading-relaxed text-[var(--fs-text-secondary)]'>
              客户端到网关、网关到上游均运行于高强度 TLS
              加密通道，杜绝中间人劫持与明文窃听风险。
            </p>
          </div>
        </div>
      </div>
    </section>
  )
}
