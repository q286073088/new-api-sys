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
import { beforeEach, describe, expect, it } from 'vitest'

import {
  resolveRouteSeoMeta,
  setStructuredData,
  updateDocumentSeo,
} from '../seo'

const identityT = ((key: string) => key) as unknown as TFunction

describe('resolveRouteSeoMeta', () => {
  it('returns indexable metadata for public routes', () => {
    const home = resolveRouteSeoMeta('/', 'FLYSTAR', identityT)
    expect(home.robots).toBe('index, follow')
    expect(home.canonicalPath).toBe('/')
    expect(home.title).toContain('FLYSTAR')

    const pricing = resolveRouteSeoMeta('/pricing/', 'FLYSTAR', identityT)
    expect(pricing.robots).toBe('index, follow')
    expect(pricing.canonicalPath).toBe('/pricing')
  })

  it('returns noindex metadata for auth and console routes', () => {
    const signIn = resolveRouteSeoMeta('/sign-in', 'FLYSTAR', identityT)
    expect(signIn.robots).toBe('noindex, nofollow')

    const dashboard = resolveRouteSeoMeta('/dashboard', 'FLYSTAR', identityT)
    expect(dashboard.robots).toBe('noindex, nofollow')
  })
})

describe('updateDocumentSeo and setStructuredData', () => {
  beforeEach(() => {
    document.head.innerHTML = ''
    document.documentElement.lang = 'en'
  })

  it('updates document title, lang, canonical, and meta tags', () => {
    updateDocumentSeo({
      title: 'Model Pricing - FLYSTAR',
      description: 'Live model pricing',
      canonicalPath: '/pricing',
      robots: 'index, follow',
      locale: 'zh-CN',
    })

    expect(document.title).toBe('Model Pricing - FLYSTAR')
    expect(document.documentElement.lang).toBe('zh-CN')
    expect(
      document
        .querySelector('meta[name="description"]')
        ?.getAttribute('content')
    ).toBe('Live model pricing')
    expect(
      document.querySelector('meta[name="robots"]')?.getAttribute('content')
    ).toBe('index, follow')
    expect(
      document.querySelector('link[rel="canonical"]')?.getAttribute('href')
    ).toMatch(/\/pricing$/)
    expect(
      document
        .querySelector('meta[property="og:locale"]')
        ?.getAttribute('content')
    ).toBe('zh_CN')
  })

  it('injects, updates, and removes JSON-LD script by id', () => {
    setStructuredData('home-faq', {
      '@context': 'https://schema.org',
      '@type': 'FAQPage',
    })
    const script = document.querySelector(
      'script[type="application/ld+json"][data-seo-id="home-faq"]'
    )
    expect(script).not.toBeNull()
    expect(script?.textContent).toContain('FAQPage')

    setStructuredData('home-faq', null)
    expect(
      document.querySelector(
        'script[type="application/ld+json"][data-seo-id="home-faq"]'
      )
    ).toBeNull()
  })
})
