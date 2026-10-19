import { useState } from 'react'

import { ChevronDownIcon, AlertCircleIcon } from './flystar-icons'

export function FlystarFAQ() {
  const [openIdx, setOpenIdx] = useState<number | null>(0)

  const faqs = [
    {
      q: '什么是 FLYSTAR飞心？',
      a: 'FLYSTAR飞心 是面向全球开发者与企业的高性能 AI 模型网关，提供高可用、超低延迟的多模型统一 API 接入服务。通过单个 API Key 与规范化协议，即可无缝调用全球 42+ 款顶尖主流大语言模型与多模态模型。',
    },
    {
      q: 'FLYSTAR飞心 支持哪些大模型？',
      a: '全面覆盖 Anthropic Claude（Opus 5.5、Sonnet 5.5、Haiku 4.5、Fable）、OpenAI（GPT-6.1-sol、GPT-6、GPT-5.6、DALL-E 图像生成、向量嵌入）、xAI Grok（Grok-4.7、Grok-4.6）、Google Gemini（Gemini 4 Argon、Gemini 3.8 Flash 百万上下文）、DeepSeek（V4 Pro、V4.1 Flash）、智谱 GLM 与字节豆包 SeaDance。所有模型均提供原生能力支持。',
    },
    {
      q: '价格是如何计算的？有月租或固定订阅吗？',
      a: '完全按量计费，无月费、无定期订阅费、无强制最低消费门槛。输入与输出 Token 实报实销，原生支持 Prompt Cache 降本。充值余额永久有效，每一笔请求明细均可在控制台可溯可查。',
    },
    {
      q: '如何将我的应用接入 FLYSTAR飞心？',
      a: '仅需三步：1) 注册并登录 FLYSTAR飞心；2) 在控制台的“令牌管理”中创建 API Key；3) 将代码或客户端中的 base_url 改为 https://api.flystarglobal.com/v1。原生兼容官方 OpenAI SDK 与 Anthropic SDK，无需重写任何业务代码。',
    },
    {
      q: '支持 Claude Code、Cursor、Cline 等代码助手吗？',
      a: '完全支持。FLYSTAR飞心 针对代码助手进行了专门优化，完美兼容 Claude Code 的 Extended Thinking（深度思考推理）、Tool Use（工具调用）与系统级 Prompt Cache。配置对应环境变量后即可一键启动。',
    },
    {
      q: '我的业务数据和代码安全吗？会不会被截留或训练？',
      a: '绝对安全。FLYSTAR飞心 严格遵守零日志留存策略。请求内容与回复流仅在内存中逐帧透传，处理完毕即刻释放，绝不写入任何数据库或磁盘文件。上游采用商业级企业通道，承诺用户输入绝不被用于任何模型训练或微调。',
    },
  ]

  const toggle = (idx: number) => {
    setOpenIdx(openIdx === idx ? null : idx)
  }

  return (
    <section
      id='faq'
      className='border-b border-[var(--fs-border)] py-16 sm:py-20'
    >
      <div className='mx-auto max-w-4xl px-4 sm:px-6 lg:px-8'>
        {/* 标题 */}
        <div className='flex flex-col items-center text-center'>
          <div className='mb-3 inline-flex items-center gap-1.5 rounded border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-2.5 py-1 font-mono text-xs text-[var(--fs-text-secondary)]'>
            <AlertCircleIcon className='h-3.5 w-3.5 text-[var(--fs-accent)]' />
            <span>FREQUENTLY ASKED QUESTIONS</span>
          </div>
          <h2 className='text-2xl font-bold tracking-tight text-[var(--fs-text-primary)] sm:text-3xl'>
            常见问题解答
          </h2>
          <p className='mt-2 text-sm text-[var(--fs-text-secondary)]'>
            了解关于接口协议、计费机制、数据主权与客户端接入的常见解答。
          </p>
        </div>

        {/* FAQ 列表 */}
        <div className='mt-10 space-y-3'>
          {faqs.map((faq, idx) => {
            const isOpen = openIdx === idx
            return (
              <div
                key={faq.q}
                className='fs-box overflow-hidden transition-colors'
              >
                <button
                  type='button'
                  onClick={() => toggle(idx)}
                  className='flex w-full items-center justify-between p-4 text-left transition-colors hover:bg-[var(--fs-surface-subtle)] sm:p-5'
                >
                  <span className='pr-4 text-sm font-semibold text-[var(--fs-text-primary)]'>
                    {faq.q}
                  </span>
                  <ChevronDownIcon
                    className={`h-4 w-4 shrink-0 text-[var(--fs-text-muted)] transition-transform duration-200 ${
                      isOpen ? 'rotate-180 text-[var(--fs-accent)]' : ''
                    }`}
                  />
                </button>

                {isOpen && (
                  <div className='border-t border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-4 py-4 text-xs leading-relaxed text-[var(--fs-text-secondary)] sm:px-5'>
                    {faq.a}
                  </div>
                )}
              </div>
            )
          })}
        </div>
      </div>
    </section>
  )
}
