import { Link } from '@tanstack/react-router'
import { useState, useMemo } from 'react'

import { FLYSTAR_MODELS } from '../data/flystar-models'
import {
  SearchIcon,
  CopyIcon,
  CheckIcon,
  CpuIcon,
  LayersIcon,
  ArrowRightIcon,
} from './flystar-icons'

export function FlystarModelCatalog() {
  const [activeVendor, setActiveVendor] = useState<string>('All')
  const [searchQuery, setSearchQuery] = useState<string>('')
  const [copiedModel, setCopiedModel] = useState<string | null>(null)

  const copyToClipboard = (modelName: string) => {
    navigator.clipboard.writeText(modelName)
    setCopiedModel(modelName)
    setTimeout(() => {
      setCopiedModel(null)
    }, 2000)
  }

  const vendors = [
    { id: 'All', label: '全部模型', count: FLYSTAR_MODELS.length },
    {
      id: 'Anthropic',
      label: 'Anthropic Claude',
      count: FLYSTAR_MODELS.filter((m) => m.vendor === 'Anthropic').length,
    },
    {
      id: 'OpenAI',
      label: 'OpenAI GPT',
      count: FLYSTAR_MODELS.filter((m) => m.vendor === 'OpenAI').length,
    },
    {
      id: 'xAI',
      label: 'xAI Grok',
      count: FLYSTAR_MODELS.filter((m) => m.vendor === 'xAI').length,
    },
    {
      id: 'Google',
      label: 'Google Gemini',
      count: FLYSTAR_MODELS.filter((m) => m.vendor === 'Google').length,
    },
    {
      id: 'DeepSeek',
      label: 'DeepSeek',
      count: FLYSTAR_MODELS.filter((m) => m.vendor === 'DeepSeek').length,
    },
    {
      id: 'Domestic',
      label: '国产精选 (智谱/豆包/Kimi)',
      count: FLYSTAR_MODELS.filter((m) =>
        ['Zhipu', 'ByteDance', 'Other'].includes(m.vendor)
      ).length,
    },
  ]

  const filteredModels = useMemo(() => {
    return FLYSTAR_MODELS.filter((m) => {
      // 厂商过滤
      if (activeVendor === 'Domestic') {
        if (!['Zhipu', 'ByteDance', 'Other'].includes(m.vendor)) return false
      } else if (activeVendor !== 'All' && m.vendor !== activeVendor) {
        return false
      }

      // 搜索过滤
      if (searchQuery.trim()) {
        const query = searchQuery.toLowerCase().trim()
        const matchName = m.name.toLowerCase().includes(query)
        const matchVendor = m.vendorLabel.toLowerCase().includes(query)
        const matchTag = m.tags.some((t) => t.toLowerCase().includes(query))
        return matchName || matchVendor || matchTag
      }
      return true
    })
  }, [activeVendor, searchQuery])

  return (
    <section
      id='models'
      className='border-b border-[var(--fs-border)] py-16 sm:py-20'
    >
      <div className='mx-auto max-w-7xl px-4 sm:px-6 lg:px-8'>
        {/* 标题 */}
        <div className='flex flex-col items-center text-center'>
          <div className='mb-3 inline-flex items-center gap-1.5 rounded border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-2.5 py-1 font-mono text-xs text-[var(--fs-text-secondary)]'>
            <CpuIcon className='h-3.5 w-3.5 text-[var(--fs-accent)]' />
            <span>MODELS DIRECTORY (42+ MODELS)</span>
          </div>
          <h2 className='text-2xl font-bold tracking-tight text-[var(--fs-text-primary)] sm:text-3xl'>
            FLYSTAR 最新模型广场
          </h2>
          <p className='mt-2 max-w-2xl text-sm text-[var(--fs-text-secondary)]'>
            实时同步{' '}
            <span className='font-mono font-medium text-[var(--fs-text-primary)]'>
              api.flystarglobal.com
            </span>{' '}
            官方模型目录，支持全量官方参数与极速透传。
          </p>
        </div>

        {/* 筛选与搜索工具条 (横向展开、信息密度优先) */}
        <div className='mt-10 flex flex-col gap-4 md:flex-row md:items-center md:justify-between'>
          {/* 厂商 Tab */}
          <div className='flex flex-wrap gap-1.5 rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] p-1'>
            {vendors.map((v) => (
              <button
                key={v.id}
                type='button'
                onClick={() => setActiveVendor(v.id)}
                className={`flex items-center gap-1.5 rounded px-3 py-1.5 text-xs font-medium transition-colors ${
                  activeVendor === v.id
                    ? 'border border-[var(--fs-border)] bg-[var(--fs-surface)] text-[var(--fs-text-primary)] shadow-xs'
                    : 'text-[var(--fs-text-secondary)] hover:text-[var(--fs-text-primary)]'
                }`}
              >
                <span>{v.label}</span>
                <span className='font-mono text-[10px] text-[var(--fs-text-muted)]'>
                  ({v.count})
                </span>
              </button>
            ))}
          </div>

          {/* 搜索框 */}
          <div className='relative w-full md:w-64'>
            <SearchIcon className='absolute top-2.5 left-3 h-4 w-4 text-[var(--fs-text-muted)]' />
            <input
              type='text'
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder='搜索模型或厂商名称...'
              className='w-full rounded-md border border-[var(--fs-border)] bg-[var(--fs-surface)] py-1.5 pr-3 pl-9 text-xs text-[var(--fs-text-primary)] placeholder-[var(--fs-text-muted)] focus:border-[var(--fs-accent)] focus:outline-none'
            />
          </div>
        </div>

        {/* 模型列表网格 (2列 / 3列横向盒子，信息高效紧凑) */}
        <div className='mt-6 grid grid-cols-1 gap-3 md:grid-cols-2 lg:grid-cols-3'>
          {filteredModels.map((model) => (
            <div
              key={model.name}
              className='fs-box flex flex-col justify-between p-4 transition-colors hover:border-[var(--fs-accent-border)]'
            >
              <div>
                <div className='flex items-center justify-between gap-2'>
                  <span className='font-mono text-[11px] font-medium text-[var(--fs-text-muted)] uppercase'>
                    {model.vendorLabel}
                  </span>
                  <div className='flex items-center gap-1.5'>
                    {model.contextWindow && (
                      <span className='fs-badge px-1.5 py-0 font-mono text-[10px]'>
                        {model.contextWindow}
                      </span>
                    )}
                    <button
                      type='button'
                      onClick={() => copyToClipboard(model.name)}
                      className='flex items-center gap-1 rounded border border-[var(--fs-border)] px-1.5 py-0.5 text-[11px] text-[var(--fs-text-muted)] transition-colors hover:text-[var(--fs-text-primary)]'
                      title='复制模型名称'
                    >
                      {copiedModel === model.name ? (
                        <>
                          <CheckIcon className='h-3 w-3 text-emerald-500' />
                          <span className='text-[10px] font-medium text-emerald-600'>
                            已复制
                          </span>
                        </>
                      ) : (
                        <>
                          <CopyIcon className='h-3 w-3' />
                          <span className='font-mono text-[10px]'>复制</span>
                        </>
                      )}
                    </button>
                  </div>
                </div>

                {/* 模型名称 */}
                <h4 className='mt-2 font-mono text-sm font-bold break-all text-[var(--fs-text-primary)]'>
                  {model.name}
                </h4>

                {/* 特性标签 */}
                <div className='mt-2.5 flex flex-wrap gap-1'>
                  {model.tags.map((tag) => (
                    <span
                      key={tag}
                      className='rounded border border-[var(--fs-border)] bg-[var(--fs-surface-subtle)] px-1.5 py-0.5 text-[10px] text-[var(--fs-text-secondary)]'
                    >
                      {tag}
                    </span>
                  ))}
                </div>
              </div>

              {/* 底部定价与协议支持 */}
              <div className='mt-4 flex items-center justify-between border-t border-[var(--fs-border)] pt-3 text-[11px]'>
                <span className='max-w-[65%] truncate font-medium text-[var(--fs-text-secondary)]'>
                  {model.pricingDesc}
                </span>
                <span className='font-mono text-[10px] font-semibold text-[var(--fs-accent)]'>
                  {model.endpoints.join(' / ')}
                </span>
              </div>
            </div>
          ))}
        </div>

        {filteredModels.length === 0 && (
          <div className='fs-box mt-6 p-12 text-center text-sm text-[var(--fs-text-muted)]'>
            未找到与 “{searchQuery}” 匹配的模型，请尝试其他关键词。
          </div>
        )}

        {/* 底部全量模型引导 */}
        <div className='fs-box-subtle mt-8 flex flex-col items-center justify-between gap-3 rounded-md border border-[var(--fs-border)] p-4 text-xs sm:flex-row'>
          <div className='flex items-center gap-2'>
            <LayersIcon className='h-4 w-4 text-[var(--fs-accent)]' />
            <span className='text-[var(--fs-text-secondary)]'>
              支持全量 42+
              模型动态计费与分组管理。在控制台可自定义令牌分组与速率限制。
            </span>
          </div>
          <Link
            to='/dashboard'
            className='inline-flex items-center gap-1 font-semibold whitespace-nowrap text-[var(--fs-accent)] hover:underline'
          >
            <span>进入控制台管理模型令牌</span>
            <ArrowRightIcon className='h-3.5 w-3.5' />
          </Link>
        </div>
      </div>
    </section>
  )
}
