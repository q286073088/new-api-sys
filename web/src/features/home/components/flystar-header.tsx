import { Link } from '@tanstack/react-router'

import { useTheme } from '@/context/theme-provider'
import { useAuthStore } from '@/stores/auth-store'

import { FlystarLogoIcon, ArrowRightIcon } from './flystar-icons'

export function FlystarHeader() {
  const { auth } = useAuthStore()
  const { resolvedTheme, setTheme } = useTheme()
  const isAuthenticated = !!auth.user

  const toggleTheme = () => {
    setTheme(resolvedTheme === 'dark' ? 'light' : 'dark')
  }

  return (
    <header className='sticky top-0 z-50 w-full border-b border-[var(--fs-border)] bg-[var(--fs-surface)]/95 backdrop-blur-none'>
      <div className='mx-auto flex h-16 max-w-7xl items-center justify-between px-4 sm:px-6 lg:px-8'>
        {/* 左侧：Logo 与品牌 */}
        <div className='flex items-center gap-6'>
          <a
            href='#'
            className='flex items-center gap-2.5 transition-opacity hover:opacity-90'
          >
            <div className='flex h-9 w-9 items-center justify-center rounded-lg border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] text-[var(--fs-accent)]'>
              <FlystarLogoIcon className='h-5 w-5' />
            </div>
            <div className='flex flex-col'>
              <div className='flex items-center gap-2'>
                <span className='text-base font-bold tracking-tight text-[var(--fs-text-primary)]'>
                  FLYSTAR
                </span>
                <span className='py-0.2 rounded border border-[var(--fs-accent-border)] bg-[var(--fs-accent-bg)] px-1.5 text-[10px] font-semibold text-[var(--fs-accent)]'>
                  飞心
                </span>
              </div>
              <span className='font-mono text-[10px] tracking-wider text-[var(--fs-text-muted)] uppercase'>
                AI Gateway
              </span>
            </div>
          </a>

          {/* 运行状态指示器 */}
          <div className='hidden items-center gap-2 rounded-full border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-2.5 py-1 text-xs text-[var(--fs-text-secondary)] md:flex'>
            <span className='fs-status-dot' />
            <span className='font-mono text-[11px] font-medium'>
              99.99% 节点在线
            </span>
            <span className='text-[var(--fs-border-subtle)]'>|</span>
            <span className='text-[11px]'>逐字节透传</span>
          </div>
        </div>

        {/* 中间：导航链接 */}
        <nav className='hidden items-center gap-7 lg:flex'>
          <a
            href='#models'
            className='text-sm font-medium text-[var(--fs-text-secondary)] transition-colors hover:text-[var(--fs-text-primary)]'
          >
            模型广场
          </a>
          <a
            href='#advantages'
            className='text-sm font-medium text-[var(--fs-text-secondary)] transition-colors hover:text-[var(--fs-text-primary)]'
          >
            五大承诺
          </a>
          <a
            href='#architecture'
            className='text-sm font-medium text-[var(--fs-text-secondary)] transition-colors hover:text-[var(--fs-text-primary)]'
          >
            透明架构
          </a>
          <a
            href='#quickstart'
            className='text-sm font-medium text-[var(--fs-text-secondary)] transition-colors hover:text-[var(--fs-text-primary)]'
          >
            极速接入
          </a>
          <a
            href='#billing'
            className='text-sm font-medium text-[var(--fs-text-secondary)] transition-colors hover:text-[var(--fs-text-primary)]'
          >
            透明计费
          </a>
          <a
            href='#faq'
            className='text-sm font-medium text-[var(--fs-text-secondary)] transition-colors hover:text-[var(--fs-text-primary)]'
          >
            常见问题
          </a>
        </nav>

        {/* 右侧：主题切换与进入控制台 */}
        <div className='flex items-center gap-3'>
          <button
            type='button'
            onClick={toggleTheme}
            className='flex h-8 w-8 items-center justify-center rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] text-[var(--fs-text-muted)] transition-colors hover:text-[var(--fs-text-primary)]'
            title={resolvedTheme === 'dark' ? '切换为亮色' : '切换为暗色'}
          >
            {resolvedTheme === 'dark' ? (
              <svg
                className='h-4 w-4'
                viewBox='0 0 24 24'
                fill='none'
                stroke='currentColor'
                strokeWidth='2'
              >
                <circle cx='12' cy='12' r='5' />
                <path d='M12 1v2M12 21v2M4.22 4.22l1.42 1.42M18.36 18.36l1.42 1.42M1 12h2M21 12h2M4.22 19.78l1.42-1.42M18.36 5.64l1.42-1.42' />
              </svg>
            ) : (
              <svg
                className='h-4 w-4'
                viewBox='0 0 24 24'
                fill='none'
                stroke='currentColor'
                strokeWidth='2'
              >
                <path d='M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z' />
              </svg>
            )}
          </button>

          {isAuthenticated ? (
            <Link
              to='/dashboard'
              className='flex items-center gap-1.5 rounded-md bg-[var(--fs-text-primary)] px-3.5 py-1.5 text-xs font-semibold text-[var(--fs-surface)] transition-opacity hover:opacity-90'
            >
              <span>进入控制台</span>
              <ArrowRightIcon className='h-3.5 w-3.5' />
            </Link>
          ) : (
            <>
              <Link
                to='/sign-in'
                className='px-2 py-1 text-xs font-medium text-[var(--fs-text-secondary)] transition-colors hover:text-[var(--fs-text-primary)]'
              >
                登录
              </Link>
              <Link
                to='/dashboard'
                className='flex items-center gap-1.5 rounded-md bg-[var(--fs-text-primary)] px-3.5 py-1.5 text-xs font-semibold text-[var(--fs-surface)] transition-opacity hover:opacity-90'
              >
                <span>进入控制台</span>
                <ArrowRightIcon className='h-3.5 w-3.5' />
              </Link>
            </>
          )}
        </div>
      </div>
    </header>
  )
}
