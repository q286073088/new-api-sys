import { useEffect, useState } from 'react'

import { setStructuredData } from '@/lib/seo'

import { FLYSTAR_FAQS } from '../data/flystar-faqs'
import { ChevronDownIcon, AlertCircleIcon } from './flystar-icons'

export function FlystarFAQ() {
  const [openIdx, setOpenIdx] = useState<number | null>(0)

  useEffect(() => {
    setStructuredData('home-faq', {
      '@context': 'https://schema.org',
      '@type': 'FAQPage',
      mainEntity: FLYSTAR_FAQS.map((item) => ({
        '@type': 'Question',
        name: item.q,
        acceptedAnswer: {
          '@type': 'Answer',
          text: item.a,
        },
      })),
    })

    return () => {
      setStructuredData('home-faq', null)
    }
  }, [])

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
          {FLYSTAR_FAQS.map((faq, idx) => {
            const isOpen = openIdx === idx
            return (
              <div
                key={faq.q}
                className='fs-box overflow-hidden transition-colors'
              >
                <button
                  type='button'
                  aria-expanded={isOpen}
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
