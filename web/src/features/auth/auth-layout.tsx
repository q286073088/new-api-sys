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
import { Link } from '@tanstack/react-router'
import { Activity, Cpu, Layers, Lock, ShieldCheck, Zap } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { LanguageSwitcher } from '@/components/language-switcher'
import { ThemeSwitch } from '@/components/theme-switch'
import { Skeleton } from '@/components/ui/skeleton'
import { useSystemConfig } from '@/hooks/use-system-config'
import { getLobeIcon } from '@/lib/lobe-icon'

type AuthLayoutProps = {
  children: React.ReactNode
}

type ProviderMarqueeItem = {
  name: string
  iconKey: string
}

const PROVIDER_MARQUEE_ITEMS: ProviderMarqueeItem[] = [
  { name: 'OpenAI', iconKey: 'OpenAI' },
  { name: 'Claude', iconKey: 'Claude.Color' },
  { name: 'Gemini', iconKey: 'Gemini.Color' },
  { name: 'DeepSeek', iconKey: 'DeepSeek.Color' },
  { name: 'Qwen', iconKey: 'Qwen.Color' },
  { name: 'Grok', iconKey: 'Grok' },
  { name: 'Kimi', iconKey: 'Kimi.Color' },
  { name: 'Doubao', iconKey: 'Doubao.Color' },
  { name: 'Zhipu', iconKey: 'Zhipu.Color' },
  { name: 'Mistral', iconKey: 'Mistral.Color' },
]

function AuthShowcasePanel() {
  const { t } = useTranslation()
  const siteOrigin =
    typeof window !== 'undefined' ? window.location.origin : ''

  const stats = [
    { value: '100+', label: t('Available Models') },
    { value: '99.99%', label: t('Service Uptime') },
    { value: '36ms', label: t('Gateway Overhead') },
  ]

  const highlights = [
    { icon: Zap, label: t('Smart Failover') },
    { icon: Layers, label: t('Multi-Key Pooling') },
    { icon: Activity, label: t('Real-Time Metering') },
  ]

  return (
    <aside
      aria-hidden='true'
      className='relative hidden flex-col justify-between overflow-hidden bg-[#141413] text-[#f5f3ee] lg:flex lg:p-12 xl:p-16'
    >
      {/* 背景 Claude 暖炭黑与陶土珊瑚光晕及网格纹理 */}
      <div
        className='pointer-events-none absolute -top-28 -left-24 h-[440px] w-[440px] rounded-full opacity-28'
        style={{
          background:
            'radial-gradient(circle, rgba(217,119,87,0.42) 0%, rgba(217,119,87,0) 70%)',
        }}
      />
      <div
        className='pointer-events-none absolute top-1/2 -right-28 h-[400px] w-[400px] -translate-y-1/2 rounded-full opacity-20'
        style={{
          background:
            'radial-gradient(circle, rgba(224,139,109,0.35) 0%, rgba(224,139,109,0) 70%)',
        }}
      />
      <div
        className='pointer-events-none absolute -bottom-24 left-1/3 h-[340px] w-[340px] rounded-full opacity-15'
        style={{
          background:
            'radial-gradient(circle, rgba(214,210,198,0.22) 0%, rgba(214,210,198,0) 70%)',
        }}
      />
      <div className='auth-dark-grid pointer-events-none absolute inset-0' />

      {/* 顶部品牌标语区域 */}
      <div className='relative z-10 max-w-xl space-y-6'>
        <div className='inline-flex items-center gap-2 rounded-full border border-[#d97757]/35 bg-[#d97757]/12 px-3.5 py-1.5 text-[11px] font-medium text-[#f2c4b3]'>
          <span className='h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-400' />
          <span>{t('100+ Leading Models Ready Now')}</span>
        </div>

        <h2 className='text-4xl leading-[1.15] font-bold tracking-tight xl:text-5xl'>
          <span className='block text-[#faf9f5]'>
            {t('Unified Gateway, Instant Route to')}
          </span>
          <span className='mt-1.5 block bg-gradient-to-r from-[#f0a890] via-[#e28567] to-[#d97757] bg-clip-text text-transparent'>
            {t('Global AI Infrastructure')}
          </span>
        </h2>

        <p className='max-w-lg text-sm leading-relaxed text-[#a8a59e] xl:text-base'>
          {t(
            'Aggregate 100+ mainstream models behind one standard endpoint with intelligent load balancing, millisecond forwarding, and granular quota control.'
          )}
        </p>
      </div>

      {/* 中间网关路由终端卡片 + 核心能力微标签 */}
      <div className='relative z-10 my-6 space-y-3'>
        <div className='rounded-2xl border border-white/10 bg-[#1c1b19]/95 p-5 shadow-2xl shadow-black/50'>
          <div className='flex flex-wrap items-center justify-between gap-2 border-b border-white/10 pb-3'>
            <div className='flex items-center gap-2 font-mono text-[11px] text-[#a8a59e]'>
              <Cpu className='h-3.5 w-3.5 text-[#d97757]' />
              <span className='tracking-wider uppercase'>
                POST /v1/chat/completions
              </span>
            </div>
            <div className='flex items-center gap-2'>
              <span className='rounded border border-white/10 bg-white/[0.04] px-2 py-0.5 font-mono text-[10px] text-[#d6d2c6]'>
                TLS 1.3
              </span>
              <span className='inline-flex items-center gap-1.5 rounded-full bg-emerald-500/15 px-2.5 py-0.5 font-mono text-[11px] font-semibold text-emerald-300'>
                <span className='h-1.5 w-1.5 rounded-full bg-emerald-400' />
                200 · 36ms
              </span>
            </div>
          </div>

          <div className='mt-4 space-y-1.5 font-mono text-xs leading-relaxed'>
            <div>
              <span className='text-[#e89d83]'>"model"</span>
              <span className='text-[#6e6b65]'>: </span>
              <span className='text-emerald-300'>"claude-sonnet-4-5"</span>
              <span className='text-[#6e6b65]'>,</span>
            </div>
            <div>
              <span className='text-[#e89d83]'>"routing"</span>
              <span className='text-[#6e6b65]'>: </span>
              <span className='text-[#f2c4b3]'>"smart-failover"</span>
              <span className='text-[#6e6b65]'>,</span>
            </div>
            <div>
              <span className='text-[#e89d83]'>"usage"</span>
              <span className='text-[#6e6b65]'>: </span>
              <span className='text-[#d6d2c6]'>
                {'{ "total_tokens": 128, "stream": true }'}
              </span>
            </div>
          </div>
        </div>

        {/* 核心能力胶囊条 */}
        <div className='grid grid-cols-3 gap-2.5'>
          {highlights.map((item) => {
            const Icon = item.icon
            return (
              <div
                key={item.label}
                className='flex items-center gap-2 rounded-xl border border-white/10 bg-white/[0.03] px-3 py-2 text-xs text-[#d6d2c6]'
              >
                <Icon className='h-3.5 w-3.5 shrink-0 text-[#d97757]' />
                <span className='truncate'>{item.label}</span>
              </div>
            )
          })}
        </div>
      </div>

      {/* 底部模型跑马灯、三列数据指标与站点地址 */}
      <div className='relative z-10 space-y-5'>
        {/* 模型厂商横向跑马灯 */}
        <div
          className='relative overflow-hidden'
          style={{
            maskImage:
              'linear-gradient(to right, transparent, #000 10%, #000 90%, transparent)',
            WebkitMaskImage:
              'linear-gradient(to right, transparent, #000 10%, #000 90%, transparent)',
          }}
        >
          <div className='auth-marquee-track flex w-max gap-2.5'>
            {(['primary', 'duplicate'] as const).map((group) =>
              PROVIDER_MARQUEE_ITEMS.map((item) => (
                <div
                  key={`${group}-${item.name}`}
                  className='inline-flex shrink-0 items-center gap-2 rounded-full border border-white/10 bg-white/[0.04] px-3.5 py-1.5 text-xs font-medium text-zinc-200'
                >
                  <span className='flex h-4 w-4 items-center justify-center'>
                    {getLobeIcon(item.iconKey, 15)}
                  </span>
                  <span>{item.name}</span>
                </div>
              ))
            )}
          </div>
        </div>

        {/* 3 列核心指标卡片 */}
        <div className='grid grid-cols-3 divide-x divide-white/10 rounded-2xl border border-white/10 bg-white/[0.03]'>
          {stats.map((stat) => (
            <div key={stat.label} className='px-4 py-4'>
              <div className='text-xl font-bold tracking-tight text-white xl:text-2xl'>
                {stat.value}
              </div>
              <div className='mt-1 text-xs text-zinc-400'>{stat.label}</div>
            </div>
          ))}
        </div>

        {siteOrigin ? (
          <div className='font-mono text-xs text-zinc-500'>{siteOrigin}</div>
        ) : null}
      </div>
    </aside>
  )
}

export function AuthLayout(props: AuthLayoutProps) {
  const { t } = useTranslation()
  const { systemName, logo, loading } = useSystemConfig()

  return (
    <div className='grid min-h-svh w-full lg:grid-cols-[minmax(0,5fr)_minmax(0,6fr)] xl:grid-cols-2'>
      <AuthShowcasePanel />

      <div className='relative flex min-h-svh flex-col overflow-hidden bg-[#faf9f5] text-[#141413] dark:bg-[#141413] dark:text-[#f5f3ee]'>
        {/* 右侧 Claude 暖米白点阵与柔和陶土微光背景 */}
        <div className='auth-dot-grid pointer-events-none absolute inset-0 opacity-60' />
        <div
          className='pointer-events-none absolute -top-24 -right-24 h-80 w-80 rounded-full opacity-25 dark:opacity-15'
          style={{
            background:
              'radial-gradient(circle, rgba(217,119,87,0.34) 0%, rgba(217,119,87,0) 70%)',
          }}
        />
        <div
          className='pointer-events-none absolute -bottom-24 -left-24 h-72 w-72 rounded-full opacity-20 dark:opacity-10'
          style={{
            background:
              'radial-gradient(circle, rgba(224,139,109,0.26) 0%, rgba(224,139,109,0) 70%)',
          }}
        />

        {/* 顶部导航栏：左侧 Brand，右侧语言与主题切换 */}
        <header className='relative z-10 flex items-center justify-between px-6 pt-6 sm:px-10 sm:pt-8'>
          <Link
            to='/'
            className='flex items-center gap-2.5 transition-opacity hover:opacity-80'
          >
            <div className='relative h-8 w-8 shrink-0'>
              {loading ? (
                <Skeleton className='absolute inset-0 rounded-full' />
              ) : (
                <img
                  src={logo}
                  alt={t('Logo')}
                  className='h-8 w-8 rounded-full object-cover'
                />
              )}
            </div>
            {loading ? (
              <Skeleton className='h-6 w-28' />
            ) : (
              <h1 className='text-lg font-semibold tracking-tight'>
                {systemName}
              </h1>
            )}
          </Link>

          <div className='flex items-center gap-1'>
            <LanguageSwitcher />
            <ThemeSwitch />
          </div>
        </header>

        {/* 居中表单卡片容器 */}
        <main className='relative z-10 flex flex-1 flex-col items-center justify-center px-4 py-8 sm:px-10'>
          <div className='w-full max-w-[460px]'>
            <div className='rounded-[26px] bg-gradient-to-b from-[#d97757]/40 via-[#d97757]/15 to-[#e5e2d9] p-px shadow-xl shadow-[#141413]/5 dark:from-[#d97757]/35 dark:via-[#d97757]/10 dark:to-[#302e2a] dark:shadow-black/40'>
              <div className='relative rounded-[25px] bg-white p-6 sm:p-9 dark:bg-[#1c1b19]'>
                {props.children}
              </div>
            </div>

            {/* 卡片底部安全说明 */}
            <div className='text-muted-foreground mt-6 flex flex-wrap items-center justify-center gap-x-6 gap-y-2 text-xs'>
              <span className='inline-flex items-center gap-1.5'>
                <Lock className='h-3.5 w-3.5 text-emerald-500' aria-hidden='true' />
                {t('End-to-end TLS encryption')}
              </span>
              <span className='inline-flex items-center gap-1.5'>
                <ShieldCheck className='h-3.5 w-3.5 text-emerald-500' aria-hidden='true' />
                {t('Keys masked throughout')}
              </span>
            </div>
          </div>
        </main>
      </div>
    </div>
  )
}
