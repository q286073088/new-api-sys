import React, { useCallback, useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { RichContent } from '@/components/rich-content'
import { useTheme } from '@/context/theme-provider'
import { isLikelyHtml } from '@/lib/content-format'

import { FlystarHeader } from './components/flystar-header'
import { FlystarHero } from './components/flystar-hero'
import { FlystarArchitecture } from './components/flystar-architecture'
import { FlystarAdvantages } from './components/flystar-advantages'
import { FlystarModelCatalog } from './components/flystar-model-catalog'
import { FlystarQuickstart } from './components/flystar-quickstart'
import { FlystarBilling } from './components/flystar-billing'
import { FlystarFAQ } from './components/flystar-faq'
import { FlystarCTA } from './components/flystar-cta'
import { FlystarFooter } from './components/flystar-footer'
import { useHomePageContent } from './hooks'

import './flystar-home.css'

export function Home() {
  const { i18n, t } = useTranslation()
  const iframeRef = useRef<HTMLIFrameElement>(null)
  const { resolvedTheme } = useTheme()
  const { content, isLoaded, isUrl } = useHomePageContent()

  const syncIframePreferences = useCallback(() => {
    try {
      iframeRef.current?.contentWindow?.postMessage(
        { themeMode: resolvedTheme },
        '*'
      )
      iframeRef.current?.contentWindow?.postMessage(
        { lang: i18n.language },
        '*'
      )
    } catch {
      // Cross-origin frames may reject access while navigating.
    }
  }, [i18n.language, resolvedTheme])

  useEffect(() => {
    if (isUrl) {
      syncIframePreferences()
    }
  }, [isUrl, syncIframePreferences])

  if (!isLoaded) {
    return (
      <div className='flystar-home-root min-h-screen bg-[var(--fs-bg)] flex items-center justify-center text-sm text-[var(--fs-text-muted)]'>
        {t('Loading...')}
      </div>
    )
  }

  // 若管理员在系统后台明确配置了自定义外部 URL 或 HTML，则保持兼容
  if (content) {
    if (isUrl) {
      return (
        <div className='flystar-home-root min-h-screen bg-[var(--fs-bg)]'>
          <iframe
            ref={iframeRef}
            src={content}
            className='h-screen w-full border-none'
            title={t('Custom Home Page')}
            sandbox='allow-forms allow-popups allow-popups-to-escape-sandbox allow-scripts allow-top-navigation-by-user-activation'
            onLoad={syncIframePreferences}
          />
        </div>
      )
    }

    const contentIsHtml = isLikelyHtml(content)

    if (contentIsHtml) {
      return (
        <div className='flystar-home-root min-h-screen bg-[var(--fs-bg)]'>
          <RichContent
            mode='html'
            htmlVariant='isolated'
            content={content}
            className='custom-home-content'
          />
        </div>
      )
    }

    return (
      <div className='flystar-home-root min-h-screen bg-[var(--fs-bg)]'>
        <div className='mx-auto max-w-6xl px-4 py-8'>
          <RichContent
            mode='markdown'
            content={content}
            className='custom-home-content'
          />
        </div>
      </div>
    )
  }

  // 默认渲染全新的 FLYSTAR 飞心 独立首页
  return (
    <div className='flystar-home-root min-h-screen bg-[var(--fs-bg)] text-[var(--fs-text-primary)] flex flex-col font-sans selection:bg-[var(--fs-accent-bg)] selection:text-[var(--fs-accent)]'>
      <FlystarHeader />
      <main className='flex-1'>
        <FlystarHero />
        <FlystarAdvantages />
        <FlystarArchitecture />
        <FlystarModelCatalog />
        <FlystarQuickstart />
        <FlystarBilling />
        <FlystarFAQ />
        <FlystarCTA />
      </main>
      <FlystarFooter />
    </div>
  )
}
