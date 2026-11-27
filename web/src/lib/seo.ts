/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { TFunction } from 'i18next'

export interface PageSeoOptions {
  title: string
  description: string
  keywords?: string
  canonicalPath?: string
  robots?: 'index, follow' | 'noindex, nofollow'
  locale?: string
  ogType?: 'website' | 'article'
}

const DEFAULT_KEYWORDS =
  'AI API Gateway, OpenAI API, Anthropic Claude API, Gemini API, DeepSeek API, LLM Gateway, Unified AI API, Prompt Cache'

function upsertMetaTag(
  attrName: 'name' | 'property',
  attrValue: string,
  content: string
): void {
  if (typeof document === 'undefined') return
  let element = document.querySelector<HTMLMetaElement>(
    `meta[${attrName}="${attrValue}"]`
  )
  if (!element) {
    element = document.createElement('meta')
    element.setAttribute(attrName, attrValue)
    document.head.appendChild(element)
  }
  element.setAttribute('content', content)
}

function upsertLinkTag(rel: string, href: string): void {
  if (typeof document === 'undefined') return
  let element = document.querySelector<HTMLLinkElement>(`link[rel="${rel}"]`)
  if (!element) {
    element = document.createElement('link')
    element.setAttribute('rel', rel)
    document.head.appendChild(element)
  }
  element.setAttribute('href', href)
}

/**
 * 同步更新文档标题、Meta 描述、Canonical 链接、Open Graph/Twitter 标签以及语言属性。
 */
export function updateDocumentSeo(options: PageSeoOptions): void {
  if (typeof document === 'undefined' || typeof window === 'undefined') return

  document.title = options.title

  if (options.locale) {
    document.documentElement.lang = options.locale
    upsertMetaTag('property', 'og:locale', options.locale.replace('-', '_'))
  }

  upsertMetaTag('name', 'title', options.title)
  upsertMetaTag('name', 'description', options.description)
  upsertMetaTag('name', 'keywords', options.keywords || DEFAULT_KEYWORDS)
  upsertMetaTag('name', 'robots', options.robots || 'index, follow')

  const canonicalUrl = new URL(
    options.canonicalPath ?? window.location.pathname,
    window.location.origin
  ).toString()
  upsertLinkTag('canonical', canonicalUrl)

  upsertMetaTag('property', 'og:type', options.ogType || 'website')
  upsertMetaTag('property', 'og:title', options.title)
  upsertMetaTag('property', 'og:description', options.description)
  upsertMetaTag('property', 'og:url', canonicalUrl)

  upsertMetaTag('name', 'twitter:title', options.title)
  upsertMetaTag('name', 'twitter:description', options.description)
}

/**
 * 注入或移除指定 ID 的 Schema.org JSON-LD 结构化数据脚本。
 */
export function setStructuredData(
  id: string,
  data: Record<string, unknown> | null
): void {
  if (typeof document === 'undefined') return
  const selector = `script[type="application/ld+json"][data-seo-id="${id}"]`
  const existing = document.querySelector<HTMLScriptElement>(selector)

  if (!data) {
    existing?.remove()
    return
  }

  const script = existing ?? document.createElement('script')
  script.type = 'application/ld+json'
  script.dataset.seoId = id
  script.textContent = JSON.stringify(data)
  if (!existing) {
    document.head.appendChild(script)
  }
}

function normalizePathname(pathname: string): string {
  if (!pathname || pathname === '/') return '/'
  return pathname.endsWith('/') ? pathname.slice(0, -1) : pathname
}

/**
 * 根据当前路由路径生成对应的 SEO 元数据，区分可索引公开页面与不可索引私有后台。
 */
export function resolveRouteSeoMeta(
  pathname: string,
  systemName: string,
  t: TFunction
): PageSeoOptions {
  const brand = systemName.trim() || 'New API'
  const path = normalizePathname(pathname)

  if (path === '/') {
    return {
      title: `${brand} - ${t('Unified AI API Gateway')}`,
      description: t(
        'Unified AI API gateway supporting OpenAI, Anthropic Claude, Google Gemini, DeepSeek, and Grok with zero data retention and pay-as-you-go billing.'
      ),
      canonicalPath: '/',
      robots: 'index, follow',
    }
  }

  if (path === '/pricing' || path.startsWith('/pricing/')) {
    return {
      title: `${t('Model Pricing')} - ${brand}`,
      description: t(
        'Explore transparent per-token and per-request pricing for Claude, GPT, Gemini, DeepSeek, Grok, and multimodal AI models.'
      ),
      canonicalPath: path,
      robots: 'index, follow',
    }
  }

  if (path === '/rankings') {
    return {
      title: `${t('Model Rankings')} - ${brand}`,
      description: t(
        'Discover top-performing AI models ranked by usage and throughput across OpenAI, Anthropic, Google, and DeepSeek.'
      ),
      canonicalPath: '/rankings',
      robots: 'index, follow',
    }
  }

  if (path === '/about') {
    return {
      title: `${t('About')} - ${brand}`,
      description: t(
        'Learn about our unified AI API gateway architecture, supported protocols, and zero-data-retention commitment.'
      ),
      canonicalPath: '/about',
      robots: 'index, follow',
    }
  }

  if (path === '/privacy-policy') {
    return {
      title: `${t('Privacy Policy')} - ${brand}`,
      description: t(
        'Read our privacy policy and zero-payload-retention commitment for AI API gateway requests.'
      ),
      canonicalPath: '/privacy-policy',
      robots: 'index, follow',
    }
  }

  if (path === '/user-agreement') {
    return {
      title: `${t('User Agreement')} - ${brand}`,
      description: t(
        'Review the terms of service, billing rules, and acceptable use policy for the AI API gateway.'
      ),
      canonicalPath: '/user-agreement',
      robots: 'index, follow',
    }
  }

  if (
    path === '/sign-in' ||
    path === '/sign-up' ||
    path === '/register' ||
    path === '/forgot-password' ||
    path === '/reset' ||
    path === '/otp' ||
    path === '/user/reset' ||
    path.startsWith('/oauth') ||
    path === '/setup'
  ) {
    return {
      title: `${t('Account Access')} - ${brand}`,
      description: t(
        'Sign in or register to manage your AI API keys, usage logs, and billing.'
      ),
      canonicalPath: path,
      robots: 'noindex, nofollow',
    }
  }

  return {
    title: `${t('Console')} - ${brand}`,
    description: t(
      'Manage API tokens, model channels, usage analytics, and billing in the developer console.'
    ),
    canonicalPath: path,
    robots: 'noindex, nofollow',
  }
}
