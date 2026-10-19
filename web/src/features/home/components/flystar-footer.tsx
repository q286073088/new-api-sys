import { Link } from '@tanstack/react-router'

import { FlystarLogoIcon } from './flystar-icons'

export function FlystarFooter() {
  const currentYear = new Date().getFullYear()

  return (
    <footer className='border-t border-[var(--fs-border)] bg-[var(--fs-surface)] py-12'>
      <div className='mx-auto max-w-7xl px-4 sm:px-6 lg:px-8'>
        <div className='grid grid-cols-1 gap-8 md:grid-cols-4'>
          {/* 品牌与定位 */}
          <div className='space-y-3 md:col-span-2'>
            <div className='flex items-center gap-2.5'>
              <div className='flex h-8 w-8 items-center justify-center rounded-lg border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] text-[var(--fs-accent)]'>
                <FlystarLogoIcon className='h-4.5 w-4.5' />
              </div>
              <span className='text-base font-bold text-[var(--fs-text-primary)]'>
                FLYSTAR 飞心
              </span>
              <span className='rounded border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--fs-text-secondary)]'>
                v2026.10
              </span>
            </div>
            <p className='max-w-md text-xs leading-relaxed text-[var(--fs-text-secondary)]'>
              统一 AI 模型网关 · 透明转发 · 按 Token 计费。
              全链路自主建设与维护，坚守数据主权优先与零留存承诺。
            </p>
            <div className='text-[11px] text-[var(--fs-text-muted)]'>
              API 端点：
              <code className='font-mono text-[var(--fs-text-primary)]'>
                https://api.flystarglobal.com/v1
              </code>
            </div>
          </div>

          {/* 产品与资源 */}
          <div className='space-y-2 text-xs'>
            <div className='text-[11px] font-bold tracking-wider text-[var(--fs-text-primary)] uppercase'>
              产品与接入
            </div>
            <ul className='space-y-1.5 text-[var(--fs-text-secondary)]'>
              <li>
                <a
                  href='#models'
                  className='transition-colors hover:text-[var(--fs-text-primary)]'
                >
                  42+ 最新模型广场
                </a>
              </li>
              <li>
                <a
                  href='#quickstart'
                  className='transition-colors hover:text-[var(--fs-text-primary)]'
                >
                  两分钟极速接入
                </a>
              </li>
              <li>
                <a
                  href='#advantages'
                  className='transition-colors hover:text-[var(--fs-text-primary)]'
                >
                  五大不妥协承诺
                </a>
              </li>
              <li>
                <a
                  href='#billing'
                  className='transition-colors hover:text-[var(--fs-text-primary)]'
                >
                  透明计费与账单
                </a>
              </li>
            </ul>
          </div>

          {/* 控制台与法律 */}
          <div className='space-y-2 text-xs'>
            <div className='text-[11px] font-bold tracking-wider text-[var(--fs-text-primary)] uppercase'>
              控制台与合规
            </div>
            <ul className='space-y-1.5 text-[var(--fs-text-secondary)]'>
              <li>
                <Link
                  to='/dashboard'
                  className='transition-colors hover:text-[var(--fs-text-primary)]'
                >
                  进入控制台
                </Link>
              </li>
              <li>
                <Link
                  to='/sign-in'
                  className='transition-colors hover:text-[var(--fs-text-primary)]'
                >
                  账号登录
                </Link>
              </li>
              <li>
                <Link
                  to='/sign-up'
                  className='transition-colors hover:text-[var(--fs-text-primary)]'
                >
                  免费注册
                </Link>
              </li>
              <li>
                <a
                  href='#faq'
                  className='transition-colors hover:text-[var(--fs-text-primary)]'
                >
                  常见问题解答
                </a>
              </li>
            </ul>
          </div>
        </div>

        {/* 底部免责声明与版权 */}
        <div className='mt-8 space-y-2 border-t border-[var(--fs-border)] pt-6 text-[11px] text-[var(--fs-text-muted)]'>
          <p>
            免责声明：FLYSTAR飞心 是本服务的独立运营方，与
            Anthropic、OpenAI、Google、xAI 等任何 AI
            模型厂商均无隶属、合作、代言或赞助关系。文中提及的所有产品名称与商标归各自所有者所有，仅用于描述协议兼容性与模型调用。
          </p>
          <div className='flex flex-wrap items-center justify-between gap-2 pt-2'>
            <span>
              © {currentYear} FLYSTAR飞心 (flystarglobal.com). 保留所有权利。
            </span>
            <span>本服务面向全球开发者，请求只过内存，逐字节保真透传。</span>
          </div>
        </div>
      </div>
    </footer>
  )
}
