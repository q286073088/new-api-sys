import { Link } from '@tanstack/react-router'

import {
  DollarSignIcon,
  ZapIcon,
  LayersIcon,
  ShieldCheckIcon,
  ArrowRightIcon,
} from './flystar-icons'

export function FlystarBilling() {
  const points = [
    {
      title: '输入 / 输出 分开计价',
      desc: '不按“次”含糊收费。输入与输出各自按实际 Token 数精准结算，短 Prompt 不会被迫承担过高单次固定费用。',
      icon: DollarSignIcon,
      tag: '实报实销',
    },
    {
      title: '缓存读写单独定价',
      desc: '原生支持 Prompt Cache 特性。缓存写入与命中读取分别计费，高频重复前缀调用可节省高达 90% 的上下文成本。',
      icon: ZapIcon,
      tag: '降本优化',
    },
    {
      title: '分组倍率全公开',
      desc: '模型所属分组与倍率透明标注，无隐藏加价系数，不存在任何暗地里拔高倍率的潜规则。',
      icon: LayersIcon,
      tag: '透明倍率',
    },
    {
      title: '账单只含必要元数据',
      desc: '消费日志仅记录 Token 消耗数、模型名与调用耗时，绝不记录请求体与响应正文，账单本身杜绝任何数据泄露风险。',
      icon: ShieldCheckIcon,
      tag: '隐私安全',
    },
  ]

  return (
    <section
      id='billing'
      className='border-b border-[var(--fs-border)] py-16 sm:py-20'
    >
      <div className='mx-auto max-w-7xl px-4 sm:px-6 lg:px-8'>
        {/* 标题 */}
        <div className='flex flex-col items-center text-center'>
          <div className='mb-3 inline-flex items-center gap-1.5 rounded border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-2.5 py-1 font-mono text-xs text-[var(--fs-text-secondary)]'>
            <DollarSignIcon className='h-3.5 w-3.5 text-[var(--fs-accent)]' />
            <span>TRANSPARENT BILLING</span>
          </div>
          <h2 className='text-2xl font-bold tracking-tight text-[var(--fs-text-primary)] sm:text-3xl'>
            透明计费 · 用多少，付多少
          </h2>
          <p className='mt-2 max-w-2xl text-sm text-[var(--fs-text-secondary)]'>
            按 Token
            实时扣费，无月费、无强制套餐、无最低消费。价格随官方上游原样透传，不叠加任何倒卖层加价。
          </p>
        </div>

        {/* 4 盒子卡片 */}
        <div className='mt-12 grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-4'>
          {points.map((p) => {
            const Icon = p.icon
            return (
              <div
                key={p.title}
                className='fs-box flex flex-col justify-between p-5'
              >
                <div>
                  <div className='flex items-center justify-between'>
                    <div className='flex h-9 w-9 items-center justify-center rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] text-[var(--fs-accent)]'>
                      <Icon className='h-4 w-4' />
                    </div>
                    <span className='fs-badge text-[10px]'>{p.tag}</span>
                  </div>
                  <h3 className='mt-3 text-sm font-bold text-[var(--fs-text-primary)]'>
                    {p.title}
                  </h3>
                  <p className='mt-2 text-xs leading-relaxed text-[var(--fs-text-secondary)]'>
                    {p.desc}
                  </p>
                </div>
              </div>
            )
          })}
        </div>

        {/* 底部跳转进入控制台 */}
        <div className='mt-8 text-center'>
          <Link
            to='/dashboard'
            className='inline-flex items-center gap-1.5 text-xs font-semibold text-[var(--fs-accent)] hover:underline'
          >
            <span>在控制台查看个人钱包余额与详细消费流水</span>
            <ArrowRightIcon className='h-3.5 w-3.5' />
          </Link>
        </div>
      </div>
    </section>
  )
}
