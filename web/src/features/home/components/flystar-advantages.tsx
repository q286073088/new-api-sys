import {
  CpuIcon,
  LayersIcon,
  SlidersIcon,
  ActivityIcon,
  AlertCircleIcon,
  ShieldCheckIcon,
} from './flystar-icons'

export function FlystarAdvantages() {
  const items = [
    {
      title: '模型不替换',
      subtitle: '你点名哪个模型，就由哪个模型回答',
      desc: '绝不在高峰期或请求量暴增时悄悄把 Opus 降级为 Haiku，把 GPT-6 降级为轻量模型。发什么模型，上游真实执行的就是什么模型。',
      icon: CpuIcon,
      tag: '保真度 100%',
    },
    {
      title: '上下文不裁剪',
      subtitle: '长对话完整送达，不做静默切除',
      desc: '支持 128K、200K 乃至 1M 的超长上下文完整送达官方上游。不做自动截断，不做模糊摘要压缩，不丢弃用户的历史长消息。',
      icon: LayersIcon,
      tag: '完整上下文',
    },
    {
      title: '参数不篡改',
      subtitle: '高级控制参数原汁原味透传',
      desc: '客户端指定的 temperature、top_p、tools、tool_choice、extended_thinking 等高级字段原样透传，网关绝不做任何覆盖或静默改写。',
      icon: SlidersIcon,
      tag: '原样透传',
    },
    {
      title: '流式不重组',
      subtitle: 'SSE 事件逐帧直推，首包即达',
      desc: '收到官方返回的每一个 SSE 帧立即推给客户端，不缓冲整段、不整词合包，首包延迟（TTFT）就是官方机房的首包延迟。',
      icon: ActivityIcon,
      tag: '零缓存抖动',
    },
    {
      title: '错误不美化',
      subtitle: '排查问题时你看到的就是真相',
      desc: '上游报错原样返回，HTTP 状态码、官方错误代码与详情体完整保留，绝不掩饰、绝不伪造虚假的 200 成功响应。',
      icon: AlertCircleIcon,
      tag: '真实链路',
    },
  ]

  return (
    <section
      id='advantages'
      className='border-b border-[var(--fs-border)] py-16 sm:py-20'
    >
      <div className='mx-auto max-w-7xl px-4 sm:px-6 lg:px-8'>
        {/* 标题 */}
        <div className='flex flex-col items-center text-center'>
          <div className='mb-3 inline-flex items-center gap-1.5 rounded border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-2.5 py-1 font-mono text-xs text-[var(--fs-text-secondary)]'>
            <ShieldCheckIcon className='h-3.5 w-3.5 text-[var(--fs-accent)]' />
            <span>CORE COMMITMENTS</span>
          </div>
          <h2 className='text-2xl font-bold tracking-tight text-[var(--fs-text-primary)] sm:text-3xl'>
            为什么选择 FLYSTAR飞心
          </h2>
          <p className='mt-2 max-w-2xl text-sm text-[var(--fs-text-secondary)]'>
            不妥协的技术底线：不替换模型、不裁剪上下文、不注入隐藏
            Prompt，模型忠于选择。
          </p>
        </div>

        {/* 5 盒子感卡片布局 */}
        <div className='mt-12 grid grid-cols-1 gap-5 md:grid-cols-2 lg:grid-cols-3'>
          {items.map((item, idx) => {
            const Icon = item.icon
            return (
              <div
                key={item.title}
                className={`fs-box flex flex-col justify-between p-6 ${
                  idx === 0
                    ? 'border-[var(--fs-accent-border)] bg-[var(--fs-accent-bg)]/20'
                    : ''
                }`}
              >
                <div>
                  <div className='flex items-center justify-between'>
                    <div className='flex h-10 w-10 items-center justify-center rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] text-[var(--fs-accent)]'>
                      <Icon className='h-5 w-5' />
                    </div>
                    <span className='fs-badge text-[11px]'>{item.tag}</span>
                  </div>

                  <h3 className='mt-4 text-base font-bold text-[var(--fs-text-primary)]'>
                    {item.title}
                  </h3>
                  <p className='mt-1 text-xs font-medium text-[var(--fs-accent)]'>
                    {item.subtitle}
                  </p>

                  <p className='mt-3 text-xs leading-relaxed text-[var(--fs-text-secondary)]'>
                    {item.desc}
                  </p>
                </div>

                <div className='mt-5 flex items-center justify-between border-t border-[var(--fs-border)] pt-3 font-mono text-[11px] text-[var(--fs-text-muted)]'>
                  <span>CRITERIA #{idx + 1}</span>
                  <span className='font-semibold text-emerald-500'>
                    ENFORCED
                  </span>
                </div>
              </div>
            )
          })}

          {/* 补充第 6 个汇总保障卡片：数据主权 */}
          <div className='fs-box flex flex-col justify-between bg-[var(--fs-surface-subtle)] p-6'>
            <div>
              <div className='flex items-center justify-between'>
                <div className='flex h-10 w-10 items-center justify-center rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface)] text-[var(--fs-accent)]'>
                  <ShieldCheckIcon className='h-5 w-5' />
                </div>
                <span className='fs-badge fs-badge-featured text-[11px]'>
                  数据主权绝对优先
                </span>
              </div>

              <h3 className='mt-4 text-base font-bold text-[var(--fs-text-primary)]'>
                数据零留存与归属
              </h3>
              <p className='mt-1 text-xs font-medium text-[var(--fs-accent)]'>
                对话数据属于用户，绝不上云归档
              </p>

              <p className='mt-3 text-xs leading-relaxed text-[var(--fs-text-secondary)]'>
                FLYSTAR飞心
                坚守极客开发者敬畏之心。我们只负责高可用转发与记账，对话数据绝不进入训练池，也不向任何第三方转售或分享。
              </p>
            </div>

            <div className='mt-5 flex items-center justify-between border-t border-[var(--fs-border)] pt-3 font-mono text-[11px] text-[var(--fs-text-muted)]'>
              <span>ZERO LOG POLICY</span>
              <span className='font-semibold text-emerald-500'>ACTIVE</span>
            </div>
          </div>
        </div>
      </div>
    </section>
  )
}
