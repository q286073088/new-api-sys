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
      className='relative hidden flex-col justify-between overflow-hidden bg-[#080d14] text-white lg:flex lg:p-12 xl:p-16'
    >
      {/* 背景翡翠青与深海蓝氛围光晕及网格纹理 */}
      <div
        className='pointer-events-none absolute -top-28 -left-24 h-[440px] w-[440px] rounded-full opacity-35'
        style={{
          background:
            'radial-gradient(circle, rgba(16,185,129,0.42) 0%, rgba(16,185,129,0) 70%)',
        }}
      />
      <div
        className='pointer-events-none absolute top-1/2 -right-28 h-[400px] w-[400px] -translate-y-1/2 rounded-full opacity-25'
        style={{
          background:
            'radial-gradient(circle, rgba(20,184,166,0.42) 0%, rgba(20,184,166,0) 70%)',
        }}
      />
      <div
        className='pointer-events-none absolute -bottom-24 left-1/3 h-[340px] w-[340px] rounded-full opacity-20'
        style={{
          background:
            'radial-gradient(circle, rgba(56,189,248,0.32) 0%, rgba(56,189,248,0) 70%)',
        }}
      />
      <div className='auth-dark-grid pointer-events-none absolute inset-0' />

      {/* 顶部品牌标语区域 */}
      <div className='relative z-10 max-w-xl space-y-6'>
        <div className='inline-flex items-center gap-2 rounded-full border border-emerald-400/30 bg-emerald-400/10 px-3.5 py-1.5 text-[11px] font-medium text-emerald-200'>
          <span className='h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-400' />
          <span>{t('100+ Leading Models Ready Now')}</span>
        </div>

        <h2 className='text-4xl leading-[1.15] font-bold tracking-tight xl:text-5xl'>
          <span className='block text-white'>
            {t('Unified Gateway, Instant Route to')}
          </span>
          <span className='mt-1.5 block bg-gradient-to-r from-emerald-300 via-teal-200 to-cyan-300 bg-clip-text text-transparent'>
            {t('Global AI Infrastructure')}
          </span>
        </h2>

        <p className='max-w-lg text-sm leading-relaxed text-zinc-400 xl:text-base'>
          {t(
            'Aggregate 100+ mainstream models behind one standard endpoint with intelligent load balancing, millisecond forwarding, and granular quota control.'
          )}
        </p>
      </div>

      {/* 中间网关路由终端卡片 + 核心能力微标签 */}
      <div className='relative z-10 my-6 space-y-3'>
        <div className='rounded-2xl border border-white/10 bg-[#0e1623]/95 p-5 shadow-2xl shadow-black/50'>
          <div className='flex flex-wrap items-center justify-between gap-2 border-b border-white/10 pb-3'>
            <div className='flex items-center gap-2 font-mono text-[11px] text-zinc-400'>
              <Cpu className='h-3.5 w-3.5 text-emerald-400' />
              <span className='tracking-wider uppercase'>
                POST /v1/chat/completions
              </span>
            </div>
            <div className='flex items-center gap-2'>
              <span className='rounded border border-white/10 bg-white/[0.04] px-2 py-0.5 font-mono text-[10px] text-zinc-300'>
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
              <span className='text-teal-300'>"model"</span>
              <span className='text-zinc-500'>: </span>
              <span className='text-emerald-300'>"claude-sonnet-4-5"</span>
              <span className='text-zinc-500'>,</span>
            </div>
            <div>
              <span className='text-teal-300'>"routing"</span>
              <span className='text-zinc-500'>: </span>
              <span className='text-sky-300'>"smart-failover"</span>
              <span className='text-zinc-500'>,</span>
            </div>
            <div>
              <span className='text-teal-300'>"usage"</span>
              <span className='text-zinc-500'>: </span>
              <span className='text-zinc-300'>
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
                className='flex items-center gap-2 rounded-xl border border-white/10 bg-white/[0.03] px-3 py-2 text-xs text-zinc-300'
              >
                <Icon className='h-3.5 w-3.5 shrink-0 text-emerald-400' />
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

      <div className='bg-background relative flex min-h-svh flex-col overflow-hidden'>
        {/* 右侧浅色点阵与柔和翡翠青光晕背景 */}
        <div className='auth-dot-grid pointer-events-none absolute inset-0 opacity-65' />
        <div
          className='pointer-events-none absolute -top-24 -right-24 h-80 w-80 rounded-full opacity-25 dark:opacity-15'
          style={{
            background:
              'radial-gradient(circle, rgba(16,185,129,0.36) 0%, rgba(16,185,129,0) 70%)',
          }}
        />
        <div
          className='pointer-events-none absolute -bottom-24 -left-24 h-72 w-72 rounded-full opacity-20 dark:opacity-10'
          style={{
            background:
              'radial-gradient(circle, rgba(20,184,166,0.28) 0%, rgba(20,184,166,0) 70%)',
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
            <div className='rounded-[26px] bg-gradient-to-b from-emerald-500/45 via-teal-500/15 to-border p-px shadow-xl shadow-emerald-950/5 dark:from-emerald-400/35 dark:via-teal-500/10 dark:to-border dark:shadow-black/30'>
              <div className='bg-card relative rounded-[25px] p-6 sm:p-9'>
                {props.children}
              </div>
            </div>

            {/* 卡片底部安全说明 */}
            <div className='text-muted-foreground mt-6 flex flex-wrap items-center justify-center gap-x-6 gap-y-2 text-xs'>
              <span className='inline-flex items-center gap-1.5'>
                <Lock className='h-3.5 w-3.5' aria-hidden='true' />
                {t('End-to-end TLS encryption')}
              </span>
              <span className='inline-flex items-center gap-1.5'>
                <ShieldCheck className='h-3.5 w-3.5' aria-hidden='true' />
                {t('Keys masked throughout')}
              </span>
            </div>
          </div>
        </main>
      </div>
    </div>
  )
}
