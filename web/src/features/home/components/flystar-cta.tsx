import { Link } from '@tanstack/react-router'

import { useAuthStore } from '@/stores/auth-store'

import { ArrowRightIcon, ZapIcon, ShieldCheckIcon } from './flystar-icons'

export function FlystarCTA() {
  const { auth } = useAuthStore()
  const isAuthenticated = !!auth.user

  return (
    <section className='border-b border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] py-16 sm:py-20'>
      <div className='mx-auto max-w-5xl px-4 text-center sm:px-6 lg:px-8'>
        <div className='fs-box relative overflow-hidden p-8 sm:p-12'>
          <div className='mb-4 inline-flex items-center gap-1.5 rounded-full border border-[var(--fs-accent-border)] bg-[var(--fs-accent-bg)] px-3 py-1 text-xs font-semibold text-[var(--fs-accent)]'>
            <ZapIcon className='h-3.5 w-3.5' />
            <span>极速起步 · 开箱即用</span>
          </div>

          <h2 className='text-2xl font-extrabold tracking-tight text-[var(--fs-text-primary)] sm:text-3xl md:text-4xl'>
            准备好开始构建你的 AI 应用了吗？
          </h2>

          <p className='mx-auto mt-4 max-w-2xl text-xs leading-relaxed text-[var(--fs-text-secondary)] sm:text-sm'>
            注册即可创建 API 令牌 · 一行代码切换 Base URL · 按 Token
            计费，无月费无门槛。
            <br />
            数据主权优先，模型忠于选择。
          </p>

          <div className='mt-8 flex flex-wrap items-center justify-center gap-3'>
            <Link
              to='/dashboard'
              className='inline-flex items-center gap-2 rounded-md bg-[var(--fs-text-primary)] px-6 py-2.5 text-sm font-semibold text-[var(--fs-surface)] transition-opacity hover:opacity-90'
            >
              <span>
                {isAuthenticated ? '进入控制台' : '进入控制台 / 立即体验'}
              </span>
              <ArrowRightIcon className='h-4 w-4' />
            </Link>

            {!isAuthenticated && (
              <Link
                to='/sign-up'
                className='inline-flex items-center gap-2 rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface)] px-5 py-2.5 text-sm font-medium text-[var(--fs-text-primary)] transition-colors hover:bg-[var(--fs-surface-subtle)]'
              >
                <span>免费注册账号</span>
              </Link>
            )}
          </div>

          <div className='mt-6 flex flex-wrap items-center justify-center gap-4 text-[11px] text-[var(--fs-text-muted)]'>
            <div className='flex items-center gap-1'>
              <ShieldCheckIcon className='h-3.5 w-3.5 text-emerald-500' />
              <span>零日志请求透传</span>
            </div>
            <span>•</span>
            <div>99.99% 高可用集群</div>
            <span>•</span>
            <div>官方商业企业授权链路</div>
          </div>
        </div>
      </div>
    </section>
  )
}
