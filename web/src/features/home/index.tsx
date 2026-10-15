import React, { useState, useEffect, useMemo, useRef, useCallback } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RichContent } from '@/components/rich-content'
import { useTheme } from '@/context/theme-provider'
import { isHttpUrl, isLikelyHtml } from '@/lib/content-format'
import { useHomePageContent } from './hooks'
import './flystar-home.css'

interface ModelPricing {
  id: string
  name: string
  discountLabel: string
  discountFactor: number
  origHit: number
  origMiss: number
  origOut: number
  hit: number
  miss: number
  out: number
}

const MODELS_DATA: Record<string, ModelPricing> = {
  'deepseek-v4.1-flash': {
    id: 'deepseek-v4.1-flash',
    name: 'deepseek-v4.1-flash',
    discountLabel: '6折特惠',
    discountFactor: 0.6,
    origHit: 0.04,
    origMiss: 1.0,
    origOut: 4.0,
    hit: 0.024,
    miss: 0.6,
    out: 2.4,
  },
  'claude-opus-5-5': {
    id: 'claude-opus-5-5',
    name: 'claude-opus-5-5',
    discountLabel: '4折特惠',
    discountFactor: 0.4,
    origHit: 0.2,
    origMiss: 4.0,
    origOut: 20.0,
    hit: 0.08,
    miss: 1.6,
    out: 8.0,
  },
  'gpt-6-astra': {
    id: 'gpt-6-astra',
    name: 'gpt-6-astra',
    discountLabel: '3折特惠',
    discountFactor: 0.3,
    origHit: 1.0,
    origMiss: 10.0,
    origOut: 50.0,
    hit: 0.3,
    miss: 3.0,
    out: 15.0,
  },
  'gpt-6.1-sol': {
    id: 'gpt-6.1-sol',
    name: 'gpt-6.1-sol',
    discountLabel: '3折特惠',
    discountFactor: 0.3,
    origHit: 0.1,
    origMiss: 2.0,
    origOut: 10.0,
    hit: 0.03,
    miss: 0.6,
    out: 3.0,
  },
}

const TOKEN_STEPS = [10, 50, 100, 300, 500] // 5 个离散档位，索引 0-4，默认 2 (100M)

const CODE_SNIPPETS = {
  python: `from openai import OpenAI

# 1. 配置 FLYSTAR 飞心 端点与个人 API Key
client = OpenAI(
    api_key="sk-flystar-xxxxxxxxxxxxxxxx",
    base_url="https://api.flystarglobal.com/v1"  # 飞心统一网关
)

# 2. 调用最新模型（例如 DeepSeek、Claude 或 GPT 系列）
response = client.chat.completions.create(
    model="deepseek-v4.1-flash",
    messages=[
        {"role": "user", "content": "请用 3 个关键点阐述大模型聚合网关对开发者的核心价值。"}
    ],
    stream=True
)

for chunk in response:
    content = chunk.choices[0].delta.content
    if content:
        print(content, end="", flush=True)`,

  nodejs: `import OpenAI from 'openai';

const openai = new OpenAI({
  apiKey: 'sk-flystar-xxxxxxxxxxxxxxxx',
  baseURL: 'https://api.flystarglobal.com/v1',
});

async function main() {
  const stream = await openai.chat.completions.create({
    model: 'deepseek-v4.1-flash',
    messages: [{ role: 'user', content: '你好，FLYSTAR 飞心！' }],
    stream: true,
  });

  for await (const chunk of stream) {
    process.stdout.write(chunk.choices[0]?.delta?.content || '');
  }
}

main();`,

  curl: `curl https://api.flystarglobal.com/v1/chat/completions \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer sk-flystar-xxxxxxxxxxxxxxxx" \\
  -d '{
    "model": "deepseek-v4.1-flash",
    "messages": [
      {"role": "user", "content": "请介绍飞心平台的主要优势。"}
    ]
  }'`,

  langchain: `from langchain_openai import ChatOpenAI

llm = ChatOpenAI(
    model="deepseek-v4.1-flash",
    openai_api_key="sk-flystar-xxxxxxxxxxxxxxxx",
    openai_api_base="https://api.flystarglobal.com/v1",
    temperature=0.7
)

res = llm.invoke("为我的应用提供架构优化建议。")
print(res.content)`,
}

const FAQS = [
  {
    q: 'FLYSTAR 飞心 的 API 格式和 OpenAI 官方一致吗？',
    a: '100% 一致。所有的请求 Header、Body 格式、流式 Stream 响应事件以及错误代码均严格遵循 OpenAI 标准。这意味着您现有的代码库（无论使用 Python openai、Node.js openai、LangChain 还是各种第三方客户端）无需任何改动，只需要将 base_url 改为 FLYSTAR 飞心的入口地址即可。',
  },
  {
    q: '如何获取 API Key 并开始调用？',
    a: '点击页面顶部的「控制台」，进入控制台后在左侧「API 令牌 / Tokens」页面点击「添加令牌」即可瞬间生成专属于您的 API Key，支持自定义额度和过期时间。未登录时会自动为您跳转至登录页。',
  },
  {
    q: '什么是 90% 缓存命中率？它如何为我节省大量成本？',
    a: '在大模型真实调用场景中（如多轮对话、Agent 协同、知识库问答），大部分输入上下文都是重复的历史内容。FLYSTAR 飞心原生支持服务商 Prompt Caching，命中缓存的输入单价仅为常规输入的 1/10 甚至更低，综合节省可达 70%~90%。',
  },
  {
    q: '平台支持哪些充值方式？账户余额会有过期时间吗？',
    a: '支持支付宝、微信支付等多种便捷充值渠道，即充即用，秒级到账。账户内所有余额均为永久有效，不存在月度到期清零的限制，非常适合业务用量波动或长期稳定调用的开发者。',
  },
  {
    q: '如果我需要超大并发（如 TPS > 200）或企业专属通道，如何办理？',
    a: '我们为企业级客户提供专属算力池、独立集群反向代理、定制发票及 1v1 技术专家支持。如需更高 QPS 配额，可直接登录控制台提交工单或联系商务支持。',
  },
]

export function Home() {
  const { t, i18n } = useTranslation()
  const { resolvedTheme } = useTheme()
  const iframeRef = useRef<HTMLIFrameElement>(null)
  const { content, isLoaded } = useHomePageContent()

  const syncIframePreferences = useCallback(() => {
    try {
      iframeRef.current?.contentWindow?.postMessage(
        { themeMode: resolvedTheme, lang: i18n.language },
        '*'
      )
    } catch {
      // 跨域或未就绪时静默处理
    }
  }, [i18n.language, resolvedTheme])

  useEffect(() => {
    syncIframePreferences()
  }, [syncIframePreferences])

  if (!isLoaded) {
    return (
      <div className="flystar-home-root min-h-screen bg-[var(--fs-bg)] flex items-center justify-center text-sm text-[var(--fs-text-muted)]">
        {t('Loading...')}
      </div>
    )
  }

  // 1. 若管理员在系统设置中配置了自定义首页内容
  if (content && content.trim()) {
    const trimmed = content.trim()
    const isUrl = isHttpUrl(trimmed) || (trimmed.startsWith('/') && !trimmed.includes('\n'))

    if (isUrl) {
      return (
        <div className="flystar-home-root min-h-screen bg-[var(--fs-bg)]">
          <iframe
            ref={iframeRef}
            src={trimmed}
            className="h-screen w-full border-none"
            title={t('Custom Home Page')}
            sandbox="allow-forms allow-popups allow-popups-to-escape-sandbox allow-scripts allow-same-origin allow-top-navigation-by-user-activation"
            onLoad={syncIframePreferences}
          />
        </div>
      )
    }

    const contentIsHtml = isLikelyHtml(trimmed)
    if (contentIsHtml) {
      // 若包含完整的文档结构或脚本/样式，直接通过 srcDoc iframe 渲染，彻底杜绝 DOMPurify 剥离脚本导致白屏和交互失效
      const isDocumentOrScripted = /<!doctype html|<html|<head|<script|<style/i.test(trimmed)
      if (isDocumentOrScripted) {
        return (
          <div className="flystar-home-root min-h-screen bg-[var(--fs-bg)]">
            <iframe
              ref={iframeRef}
              srcDoc={trimmed}
              className="min-h-screen w-full border-none"
              title={t('Custom Home Page')}
              sandbox="allow-forms allow-popups allow-popups-to-escape-sandbox allow-scripts allow-same-origin allow-top-navigation-by-user-activation"
              onLoad={syncIframePreferences}
            />
          </div>
        )
      }

      return (
        <div className="flystar-home-root min-h-screen bg-[var(--fs-bg)]">
          <RichContent
            mode="html"
            htmlVariant="isolated"
            content={trimmed}
            className="custom-home-content"
          />
        </div>
      )
    }

    return (
      <div className="flystar-home-root min-h-screen bg-[var(--fs-bg)]">
        <div className="mx-auto max-w-6xl px-4 py-8">
          <RichContent
            mode="markdown"
            content={trimmed}
            className="custom-home-content"
          />
        </div>
      </div>
    )
  }

  // 2. 默认未配置时：渲染开箱即用的 FLYSTAR 飞心原生 React 首页
  return <FlystarNativeHome />
}

function FlystarNativeHome() {
  const { resolvedTheme, setTheme } = useTheme()
  const [selectedModel, setSelectedModel] = useState<string>('deepseek-v4.1-flash')
  const [sliderStepIndex, setSliderStepIndex] = useState<number>(2) // 默认 100M
  const [activeCodeTab, setActiveCodeTab] = useState<'python' | 'nodejs' | 'curl' | 'langchain'>('python')
  const [openFaqIndex, setOpenFaqIndex] = useState<number | null>(null)
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false)
  const [toastMessage, setToastMessage] = useState<string | null>(null)
  const [isPriceBumping, setIsPriceBumping] = useState(false)

  // 主题切换
  const toggleTheme = useCallback(() => {
    const next = resolvedTheme === 'dark' ? 'light' : 'dark'
    setTheme(next)
    showToast(next === 'light' ? '已切换至浅色模式' : '已切换至深色模式')
  }, [resolvedTheme, setTheme])

  // Toast 提示
  const toastTimerRef = useRef<NodeJS.Timeout | null>(null)
  const showToast = useCallback((msg: string) => {
    setToastMessage(msg)
    if (toastTimerRef.current) clearTimeout(toastTimerRef.current)
    toastTimerRef.current = setTimeout(() => {
      setToastMessage(null)
    }, 2200)
  }, [])

  // 复制代码
  const handleCopyCode = useCallback(() => {
    const code = CODE_SNIPPETS[activeCodeTab]
    if (navigator?.clipboard?.writeText) {
      navigator.clipboard.writeText(code).then(
        () => showToast('代码已成功复制到剪贴板'),
        () => showToast('请手动选中文本进行复制')
      )
    }
  }, [activeCodeTab, showToast])

  // 测算器数值触发跳动动效
  const handleModelChange = (e: React.ChangeEvent<HTMLSelectElement>) => {
    setSelectedModel(e.target.value)
    triggerPriceBump()
  }

  const handleSliderChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    setSliderStepIndex(parseInt(e.target.value, 10) || 0)
    triggerPriceBump()
  }

  const triggerPriceBump = () => {
    setIsPriceBumping(false)
    requestAnimationFrame(() => {
      setIsPriceBumping(true)
    })
  }

  // 测算数学模型计算
  const totalTokensMillion = TOKEN_STEPS[sliderStepIndex] ?? 100
  const currentModel = MODELS_DATA[selectedModel] || MODELS_DATA['deepseek-v4.1-flash']

  const totalInputMillion = totalTokensMillion * 0.96
  const totalOutputMillion = totalTokensMillion * 0.04
  const hitInputMillion = totalInputMillion * 0.90 // 86.4%
  const missInputMillion = totalInputMillion * 0.10 // 9.6%

  const costHit = hitInputMillion * currentModel.hit
  const costMiss = missInputMillion * currentModel.miss
  const costOut = totalOutputMillion * currentModel.out
  const totalActualCost = costHit + costMiss + costOut

  const costOriginal = totalInputMillion * currentModel.origMiss + totalOutputMillion * currentModel.origOut
  const savePercent = costOriginal > 0 ? Math.round(((costOriginal - totalActualCost) / costOriginal) * 100) : 84

  const tokenDisplayText = useMemo(() => {
    if (totalTokensMillion === 100) {
      return '100,000,000 Tokens (1 亿 / 100M 基准)'
    }
    if (totalTokensMillion >= 100) {
      return `${(totalTokensMillion * 1_000_000).toLocaleString()} Tokens (${(totalTokensMillion / 100).toFixed(0)} 亿 / ${totalTokensMillion}M)`
    }
    return `${(totalTokensMillion * 1_000_000).toLocaleString()} Tokens (${totalTokensMillion}M)`
  }, [totalTokensMillion])

  // 滚动平滑入场 Observer
  useEffect(() => {
    const animEls = document.querySelectorAll('.anim-fade-up, .anim-pop')
    // 立即激活首屏 Hero 区域
    const heroEls = document.querySelectorAll('#hero .anim-fade-up, #hero .anim-pop')
    heroEls.forEach((el) => el.classList.add('is-visible'))

    if ('IntersectionObserver' in window) {
      const observer = new IntersectionObserver(
        (entries) => {
          entries.forEach((entry) => {
            if (entry.isIntersecting) {
              entry.target.classList.add('is-visible')
              observer.unobserve(entry.target)
            }
          })
        },
        { rootMargin: '0px 0px -40px 0px', threshold: 0.1 }
      )

      animEls.forEach((el) => {
        if (!el.classList.contains('is-visible')) {
          observer.observe(el)
        }
      })

      return () => observer.disconnect()
    } else {
      animEls.forEach((el) => el.classList.add('is-visible'))
    }
  }, [])

  return (
    <div className="flystar-home-wrapper" data-theme={resolvedTheme}>
      {/* 顶部导航栏 */}
      <header className="site-header" id="siteHeader">
        <div className="header-container">
          <div className="header-left">
            <Link to="/" className="brand-logo" aria-label="FLYSTAR 飞心">
              <img
                src="https://flystarglobal-1409427155.cos.eu-frankfurt.myqcloud.com/flystar-ai-logo.png"
                alt="FLYSTAR 飞心"
                className="brand-logo-img"
              />
              <div className="brand-text-group">
                <span className="brand-name">FLYSTAR</span>
                <span className="brand-sub">飞心 API</span>
              </div>
            </Link>
            <div className="status-badge" title="系统节点实时运行状态">
              <span className="status-dot"></span>
              <span className="status-text">全节点在线 99.99%</span>
            </div>
          </div>

          {/* 主导航链接 */}
          <nav className="nav-links">
            <a href="#hero" className="nav-link active">首页</a>
            <a href="#quickstart" className="nav-link">快速接入</a>
            <a href="#pricing-calculator" className="nav-link">费用测算</a>
            <a href="#features" className="nav-link">平台优势</a>
            <a href="#faq" className="nav-link">常见问题</a>
          </nav>

          {/* 右侧操作区：主题切换、控制台、模型广场（已去除登录按钮，未登录自动跳转） */}
          <div className="header-right">
            <button
              className="theme-toggle-btn"
              onClick={toggleTheme}
              aria-label="切换浅色/深色主题"
              title="切换浅色/深色主题"
            >
              <svg className="icon-sun" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                <circle cx="12" cy="12" r="5"></circle>
                <line x1="12" y1="1" x2="12" y2="3"></line>
                <line x1="12" y1="21" x2="12" y2="23"></line>
                <line x1="4.22" y1="4.22" x2="5.64" y2="5.64"></line>
                <line x1="18.36" y1="18.36" x2="19.78" y2="19.78"></line>
                <line x1="1" y1="12" x2="3" y2="12"></line>
                <line x1="21" y1="12" x2="23" y2="12"></line>
                <line x1="4.22" y1="19.78" x2="5.64" y2="18.36"></line>
                <line x1="18.36" y1="5.64" x2="19.78" y2="4.22"></line>
              </svg>
              <svg className="icon-moon" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"></path>
              </svg>
            </button>

            <Link to="/console" className="btn btn-primary" title="进入系统控制台">
              控制台
            </Link>
            <Link to="/pricing" className="btn btn-outline" title="跳转到自带模型广场">
              模型广场
            </Link>

            <button
              className="mobile-toggle-btn"
              onClick={() => setMobileMenuOpen(!mobileMenuOpen)}
              aria-label="切换移动端菜单"
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round">
                <line x1="3" y1="6" x2="21" y2="6"></line>
                <line x1="3" y1="12" x2="21" y2="12"></line>
                <line x1="3" y1="18" x2="21" y2="18"></line>
              </svg>
            </button>
          </div>
        </div>

        {/* 移动端导航菜单 */}
        <div className={`mobile-menu ${mobileMenuOpen ? 'open' : ''}`}>
          <a href="#hero" className="mobile-nav-link active" onClick={() => setMobileMenuOpen(false)}>首页</a>
          <a href="#quickstart" className="mobile-nav-link" onClick={() => setMobileMenuOpen(false)}>快速接入</a>
          <a href="#pricing-calculator" className="mobile-nav-link" onClick={() => setMobileMenuOpen(false)}>费用测算</a>
          <a href="#features" className="mobile-nav-link" onClick={() => setMobileMenuOpen(false)}>平台优势</a>
          <a href="#faq" className="mobile-nav-link" onClick={() => setMobileMenuOpen(false)}>常见问题</a>
          <div className="mobile-auth-actions">
            <Link to="/console" className="btn btn-primary btn-block" onClick={() => setMobileMenuOpen(false)}>
              进入系统控制台
            </Link>
            <Link to="/pricing" className="btn btn-outline btn-block" onClick={() => setMobileMenuOpen(false)}>
              访问模型广场
            </Link>
          </div>
        </div>
      </header>

      <main>
        {/* Hero 首屏区域 */}
        <section className="hero-section" id="hero">
          <div className="hero-bg-network" aria-hidden="true">
            <svg className="network-svg" viewBox="0 0 1440 760" fill="none" xmlns="http://www.w3.org/2000/svg">
              <defs>
                <pattern id="dotGrid" x="0" y="0" width="36" height="36" patternUnits="userSpaceOnUse">
                  <circle cx="2" cy="2" r="1.2" className="network-dot" fill="#2d3748" opacity="0.55" />
                </pattern>
                <linearGradient id="globeAtmosphere" x1="0%" y1="0%" x2="100%" y2="0%">
                  <stop offset="0%" stopColor="#ea580c" stopOpacity="0.05" />
                  <stop offset="20%" stopColor="#ea580c" stopOpacity="0.45" />
                  <stop offset="50%" stopColor="#f97316" stopOpacity="0.85" />
                  <stop offset="80%" stopColor="#ea580c" stopOpacity="0.45" />
                  <stop offset="100%" stopColor="#ea580c" stopOpacity="0.05" />
                </linearGradient>
              </defs>

              <rect width="100%" height="100%" fill="url(#dotGrid)" />

              {/* 半圆形地球网格 (Wireframe Globe Hemisphere) */}
              <path d="M 200 740 A 560 560 0 0 1 1320 740" stroke="url(#globeAtmosphere)" strokeWidth="3" fill="none" opacity="0.65" />
              <path d="M 210 740 A 550 550 0 0 1 1310 740" stroke="#ea580c" strokeWidth="1.2" strokeDasharray="3 5" fill="none" opacity="0.35" />
              <path d="M 220 740 A 540 540 0 0 1 1300 740" stroke="#ea580c" strokeWidth="2" fill="none" opacity="0.8" className="globe-rim-arc" />

              {/* 纬线弧 */}
              <g className="globe-latitudes" stroke="#ea580c" strokeWidth="1" opacity="0.22" fill="none">
                <path d="M 640 216 Q 760 232 880 216" />
                <path d="M 490 270 Q 760 330 1030 270" />
                <path d="M 346 395 Q 760 480 1174 395" />
                <path d="M 253 555 Q 760 670 1267 555" />
                <path d="M 220 740 Q 760 880 1300 740" strokeDasharray="4 6" />
              </g>

              {/* 经线弧 */}
              <g className="globe-meridians" stroke="#ea580c" strokeWidth="1" opacity="0.22" fill="none">
                <path d="M 760 200 L 760 740" />
                <path d="M 760 200 C 640 340, 560 520, 560 740" />
                <path d="M 760 200 C 500 320, 380 500, 380 740" />
                <path d="M 760 200 C 380 300, 260 500, 240 740" strokeDasharray="3 5" opacity="0.15" />
                <path d="M 760 200 C 880 340, 960 520, 960 740" />
                <path d="M 760 200 C 1020 320, 1140 500, 1140 740" />
                <path d="M 760 200 C 1140 300, 1260 500, 1280 740" strokeDasharray="3 5" opacity="0.15" />
              </g>

              {/* 高空抛物线太空航线轨道 */}
              <g className="globe-flight-tracks" stroke="#ea580c" strokeWidth="1.2" opacity="0.32" fill="none">
                <path d="M 540 420 Q 620 210, 710 320" />
                <path d="M 710 320 Q 850 170, 980 350" />
                <path d="M 540 420 Q 760 90, 980 350" />
                <path d="M 980 350 Q 1060 450, 1060 580" />
                <path d="M 540 420 Q 570 520, 640 620" />
              </g>

              {/* 动态流光飞驰 */}
              <g className="globe-flight-streams" fill="none">
                <path d="M 540 420 Q 620 210, 710 320" className="globe-flight-beam beam-1" />
                <path d="M 710 320 Q 850 170, 980 350" className="globe-flight-beam beam-2" />
                <path d="M 540 420 Q 760 90, 980 350" className="globe-flight-beam beam-3" />
                <path d="M 980 350 Q 1060 450, 1060 580" className="globe-flight-beam beam-4" />
                <path d="M 540 420 Q 570 520, 640 620" className="globe-flight-beam beam-5" />
              </g>

              {/* 地球表面核心枢纽 */}
              <g className="globe-nodes">
                <g className="globe-node-group" transform="translate(540, 420)">
                  <circle cx="0" cy="0" r="16" stroke="#ea580c" strokeWidth="1" className="pulse-ring" />
                  <circle cx="0" cy="0" r="5" fill="#ea580c" />
                  <circle cx="0" cy="0" r="2" fill="#ffffff" />
                  <text x="-12" y="22" className="globe-hub-tag">亚太 · AP-HUB</text>
                </g>

                <g className="globe-node-group" transform="translate(710, 320)">
                  <circle cx="0" cy="0" r="16" stroke="#f97316" strokeWidth="1" className="pulse-ring delay-1" />
                  <circle cx="0" cy="0" r="5" fill="#f97316" />
                  <circle cx="0" cy="0" r="2" fill="#ffffff" />
                  <text x="0" y="-14" textAnchor="middle" className="globe-hub-tag">欧洲 · EU-CENTRAL</text>
                </g>

                <g className="globe-node-group" transform="translate(980, 350)">
                  <circle cx="0" cy="0" r="16" stroke="#ea580c" strokeWidth="1" className="pulse-ring delay-2" />
                  <circle cx="0" cy="0" r="5" fill="#ea580c" />
                  <circle cx="0" cy="0" r="2" fill="#ffffff" />
                  <text x="14" y="20" className="globe-hub-tag">北美 · US-EAST</text>
                </g>

                <g className="globe-node-group" transform="translate(1060, 580)">
                  <circle cx="0" cy="0" r="10" stroke="#f97316" strokeWidth="0.8" className="pulse-ring delay-3" />
                  <circle cx="0" cy="0" r="3.5" fill="#f97316" opacity="0.85" />
                  <text x="12" y="16" className="globe-hub-tag">LATAM</text>
                </g>

                <g className="globe-node-group" transform="translate(640, 620)">
                  <circle cx="0" cy="0" r="10" stroke="#f97316" strokeWidth="0.8" className="pulse-ring delay-1" />
                  <circle cx="0" cy="0" r="3.5" fill="#f97316" opacity="0.85" />
                  <text x="0" y="18" textAnchor="middle" className="globe-hub-tag">OCEANIA</text>
                </g>
              </g>
            </svg>
          </div>

          <div className="hero-container">
            <div className="hero-content anim-fade-up">
              <div className="hero-text-block">
                <div className="hero-brand-pill">
                  <span className="pill-badge">FLYSTAR飞心</span>
                  <span className="pill-text">企业级主流大模型统一分发枢纽</span>
                </div>

                <h1 className="hero-title">
                  <span className="line-1">一个 <span className="highlight-orange">API</span> 接口，</span>
                  <span className="line-2">聚合全球主流大模型</span>
                </h1>

                <p className="hero-subtitle">
                  全面接入 DeepSeek、Claude、GPT、Gemini、Grok、字节豆包等全球前沿大模型。一个接口全聚合，原生智能缓存支持，按量透明计费。
                </p>

                <div className="feature-pills-row">
                  <div className="feature-pill anim-pop delay-1">
                    <span className="feature-pill-dot"></span>
                    <span className="feature-pill-label">完全兼容 OpenAI 接口规范</span>
                  </div>
                  <div className="feature-pill anim-pop delay-2">
                    <span className="feature-pill-dot"></span>
                    <span className="feature-pill-label">90% 智能缓存命中 · 成本立降 80%+</span>
                  </div>
                  <div className="feature-pill anim-pop delay-3">
                    <span className="feature-pill-dot"></span>
                    <span className="feature-pill-label">按量随充随用 · 额度永久有效</span>
                  </div>
                </div>

                <div className="hero-actions">
                  <Link to="/console" className="btn btn-primary btn-large btn-interactive">
                    <svg className="btn-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                      <path d="M21 2l-2 2m-7.61 7.61a5.5 5.5 0 1 1-7.778 7.778 5.5 5.5 0 0 1 7.777-7.777zm0 0L15.5 7.5m0 0l3 3L22 7l-3-3m-3.5 3.5L19 4"/>
                    </svg>
                    进入控制台 / 获取 API Key
                  </Link>
                  <Link to="/pricing" className="btn btn-outline btn-large btn-interactive">
                    <svg className="btn-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                      <rect x="3" y="3" width="7" height="7"></rect>
                      <rect x="14" y="3" width="7" height="7"></rect>
                      <rect x="14" y="14" width="7" height="7"></rect>
                      <rect x="3" y="14" width="7" height="7"></rect>
                    </svg>
                    访问模型广场与实时费率 →
                  </Link>
                </div>
              </div>
            </div>

            {/* 实时服务统计小盒子栏 */}
            <div className="stats-box-grid">
              <div className="stat-box anim-fade-up delay-1">
                <div className="stat-header">
                  <span className="stat-title">已收录全网模型</span>
                  <svg className="stat-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                    <path d="M12 2L2 7l10 5 10-5-10-5zM2 17l10 5 10-5M2 12l10 5 10-5"/>
                  </svg>
                </div>
                <div className="stat-value">100+ <span className="stat-unit">款</span></div>
                <div className="stat-desc">涵盖推理、文本、视觉、视频与多模态最新旗舰</div>
              </div>

              <div className="stat-box anim-fade-up delay-2">
                <div className="stat-header">
                  <span className="stat-title">平均网络连接时延</span>
                  <svg className="stat-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                    <circle cx="12" cy="12" r="10"></circle>
                    <polyline points="12 6 12 12 16 14"></polyline>
                  </svg>
                </div>
                <div className="stat-value">36 <span className="stat-unit">ms</span></div>
                <div className="stat-desc">优化全球专线传输，极低首字输出时间 TTFT</div>
              </div>

              <div className="stat-box anim-fade-up delay-3">
                <div className="stat-header">
                  <span className="stat-title">高可用运行保证 (SLA)</span>
                  <svg className="stat-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                    <path d="M22 11.08V12a10 10 0 1 1-5.93-9.14"></path>
                    <polyline points="22 4 12 14.01 9 11.01"></polyline>
                  </svg>
                </div>
                <div className="stat-value">99.99%</div>
                <div className="stat-desc">多上游热备容灾，遇节点波动自动平滑切换</div>
              </div>

              <div className="stat-box anim-fade-up delay-4">
                <div className="stat-header">
                  <span className="stat-title">接口标准兼容度</span>
                  <svg className="stat-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                    <polyline points="16 18 22 12 16 6"></polyline>
                    <polyline points="8 6 2 12 8 18"></polyline>
                  </svg>
                </div>
                <div className="stat-value">100%</div>
                <div className="stat-desc">标准 OpenAI SDK 无缝适配，仅需修改一行 baseURL</div>
              </div>
            </div>
          </div>
        </section>

        {/* 开发者 30 秒极速接入演示区 */}
        <section className="section-container code-showcase-section" id="quickstart">
          <div className="section-header anim-fade-up">
            <div className="section-title-wrap">
              <span className="section-tag">极速接入指南</span>
              <h2 className="section-title">仅需 30 秒，即刻完成调用</h2>
            </div>
            <p className="section-desc">
              无需更换任何依赖库。无论是 OpenAI 官方 Python / Node.js SDK，还是 LangChain、cURL，只需替换 <code className="inline-code">base_url</code> 与 API Key 即可全速调用。
            </p>
          </div>

          <div className="code-workspace-box">
            <div className="code-header">
              <div className="code-lang-tabs" id="codeLangTabs">
                {(['python', 'nodejs', 'curl', 'langchain'] as const).map((lang) => (
                  <button
                    key={lang}
                    className={`code-tab ${activeCodeTab === lang ? 'active' : ''}`}
                    onClick={() => setActiveCodeTab(lang)}
                  >
                    {lang === 'python' ? 'Python' : lang === 'nodejs' ? 'Node.js' : lang === 'curl' ? 'cURL' : 'LangChain'}
                  </button>
                ))}
              </div>
              <button className="btn-copy-snippet" onClick={handleCopyCode} title="一键复制代码">
                <svg className="copy-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                  <rect x="9" y="9" width="13" height="13" rx="2" ry="2"></rect>
                  <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"></path>
                </svg>
                <span className="copy-text">复制代码</span>
              </button>
            </div>

            <div className="code-body">
              <pre className="code-pre active">
                <code>{CODE_SNIPPETS[activeCodeTab]}</code>
              </pre>
            </div>

            <div className="code-footer-tip">
              <span className="tip-icon">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                  <circle cx="12" cy="12" r="10"></circle>
                  <line x1="12" y1="16" x2="12" y2="12"></line>
                  <line x1="12" y1="8" x2="12.01" y2="8"></line>
                </svg>
              </span>
              <span className="tip-text">兼容各类第三方客户端：NextChat、ChatBox、Cherry Studio、LobeChat、Cursor 均可直接填入该接口端点。</span>
            </div>
          </div>
        </section>

        {/* 交互式生产级成本测算器 */}
        <section className="section-container" id="pricing-calculator">
          <div className="section-header">
            <div className="section-title-wrap">
              <span className="section-tag">真实生产用量测算</span>
              <h2 className="section-title">生产级真实用量 · 费用透明测算</h2>
            </div>
            <p className="section-desc">
              基于真实生产长上下文与 Agent 对话实测模型：输入远大于输出（输入 96% : 输出 4%），结合 90% 智能上下文缓存（Prompt Caching）精准核算。
            </p>
          </div>

          <div className="calculator-box anim-fade-up">
            <div className="calc-inputs-col">
              <div className="calc-field">
                <label className="calc-label" htmlFor="calcModelSelect">选择目标大模型</label>
                <div className="select-wrapper">
                  <select
                    className="calc-select"
                    id="calcModelSelect"
                    value={selectedModel}
                    onChange={handleModelChange}
                  >
                    <option value="deepseek-v4.1-flash">deepseek-v4.1-flash</option>
                    <option value="claude-opus-5-5">claude-opus-5-5</option>
                    <option value="gpt-6-astra">gpt-6-astra</option>
                    <option value="gpt-6.1-sol">gpt-6.1-sol</option>
                  </select>
                </div>
              </div>

              <div className="calc-field">
                <div className="slider-label-row">
                  <label className="calc-label" htmlFor="calcTokensSlider">预计 Token 消耗总量</label>
                  <span className="slider-display" id="tokenDisplay">{tokenDisplayText}</span>
                </div>
                {/* 5 档离散精准档位 */}
                <input
                  type="range"
                  className="calc-slider"
                  id="calcTokensSlider"
                  min="0"
                  max="4"
                  value={sliderStepIndex}
                  step="1"
                  onChange={handleSliderChange}
                />
                <div className="slider-ticks">
                  <span>10M</span>
                  <span>50M</span>
                  <span>100M (1 亿基准)</span>
                  <span>300M</span>
                  <span>500M</span>
                </div>
              </div>

              {/* 真实场景分布标签与比例条 */}
              <div className="calc-field">
                <div className="slider-label-row">
                  <label className="calc-label">真实生产环境流量分布模型</label>
                  <span className="cache-hit-tag">✓ 智能上下文缓存命中率: 90%</span>
                </div>
                <div className="ratio-bar-box">
                  <div className="ratio-segment hit" style={{ width: '86.4%' }}>缓存命中输入: 86.4%</div>
                  <div className="ratio-segment miss" style={{ width: '9.6%' }}>首次未缓存: 9.6%</div>
                  <div className="ratio-segment out" style={{ width: '4.0%' }}>输出: 4%</div>
                </div>
                <div className="ratio-legend-row">
                  <span className="legend-item"><span className="legend-dot hit"></span> 命中缓存输入 (86.4%)</span>
                  <span className="legend-item"><span className="legend-dot miss"></span> 首次未缓存输入 (9.6%)</span>
                  <span className="legend-item"><span className="legend-dot out"></span> 模型生成输出 (4.0%)</span>
                </div>
              </div>
            </div>

            <div className="calc-results-col">
              <div className="result-card">
                <div className="result-card-header">
                  <span className="result-badge">实测预估总开销</span>
                  <span className="save-tag" id="saveTag">
                    平台专属 {currentModel.discountLabel} · 叠加缓存立省 {savePercent}%
                  </span>
                </div>

                <div className="result-price-row">
                  <span className="currency">¥</span>
                  <span className={`price-val ${isPriceBumping ? 'anim-bump' : ''}`} id="calcResultPrice">
                    {totalActualCost.toFixed(2)}
                  </span>
                  <span className="price-sub">折后实付</span>
                </div>

                <div className="result-breakdown">
                  <div className="breakdown-row highlight" id="discountRow">
                    <span>平台专属特惠折扣：</span>
                    <span id="breakdownDiscount" style={{ color: 'var(--brand-orange)', fontWeight: 700 }}>
                      {currentModel.discountLabel} (原厂价 × {currentModel.discountFactor})
                    </span>
                  </div>
                  <div className="breakdown-row">
                    <span>缓存命中输入 (86.4% 命中):</span>
                    <span id="breakdownHit">¥{costHit.toFixed(2)} ({hitInputMillion.toFixed(1)}M Tokens)</span>
                  </div>
                  <div className="breakdown-row">
                    <span>首次未缓存输入 (9.6% 首次未命中):</span>
                    <span id="breakdownMiss">¥{costMiss.toFixed(2)} ({missInputMillion.toFixed(1)}M Tokens)</span>
                  </div>
                  <div className="breakdown-row">
                    <span>模型输出回复 (4.0% 输出):</span>
                    <span id="breakdownOut">¥{costOut.toFixed(2)} ({totalOutputMillion.toFixed(1)}M Tokens)</span>
                  </div>
                  <div className="breakdown-row">
                    <span>官方原厂无折扣无缓存原价：</span>
                    <span id="breakdownOriginal" className="strikethrough">约 ¥{costOriginal.toFixed(2)}</span>
                  </div>
                </div>

                <Link to="/console" className="btn btn-primary btn-block btn-interactive">
                  进入控制台充值并即刻调用
                </Link>
                <p className="result-guarantee-note">
                  ✓ 余额永久有效，无最低起充门槛，控制台毫秒级明细看板实时对账
                </p>
              </div>
            </div>
          </div>
        </section>

        {/* 平台四大架构与安全保障 */}
        <section className="section-container" id="features">
          <div className="section-header anim-fade-up">
            <div className="section-title-wrap">
              <span className="section-tag">企业级基础设施保障</span>
              <h2 className="section-title">专为企业与高并发生产设计</h2>
            </div>
            <p className="section-desc">
              告别自建网关的繁琐维护。FLYSTAR 飞心内置多级熔断、智能负载均衡与实时防御保障。
            </p>
          </div>

          <div className="features-box-grid">
            <div className="feature-card anim-fade-up delay-1">
              <div className="card-icon-box">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                  <path d="M18 10h-1.26A8 8 0 1 0 9 20h9a5 5 0 0 0 0-10z"></path>
                </svg>
              </div>
              <h3 className="card-title">多级热备与毫秒级故障转移</h3>
              <p className="card-desc">
                为每个模型配置多条独立上游通道。当某节点出现限流或超时，毫秒级无感热切备选通道，保障业务零中断。
              </p>
              <div className="card-footer-metric">
                <span className="metric-val">100%</span>
                <span className="metric-label">自动重试机制</span>
              </div>
            </div>

            <div className="feature-card anim-fade-up delay-2">
              <div className="card-icon-box">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                  <polyline points="22 12 18 12 15 21 9 3 6 12 2 12"></polyline>
                </svg>
              </div>
              <h3 className="card-title">全球专线加速与首字优化</h3>
              <p className="card-desc">
                优化流式 Stream 传输链路，专线直达官方算力集群。极大缩短 TTFT（Time to First Token），交互更丝滑。
              </p>
              <div className="card-footer-metric">
                <span className="metric-val">&lt; 50ms</span>
                <span className="metric-label">平均连接时延</span>
              </div>
            </div>

            <div className="feature-card anim-fade-up delay-3">
              <div className="card-icon-box">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                  <rect x="3" y="11" width="18" height="11" rx="2" ry="2"></rect>
                  <path d="M7 11V7a5 5 0 0 1 10 0v4"></path>
                </svg>
              </div>
              <h3 className="card-title">细粒度安全凭证与额度管控</h3>
              <p className="card-desc">
                支持针对不同业务线分发独立 API 密钥，精准限定可用模型白名单、每分钟频次（RPM/TPM）及单日消耗上限。
              </p>
              <div className="card-footer-metric">
                <span className="metric-val">无限分发</span>
                <span className="metric-label">隔离审计追踪</span>
              </div>
            </div>

            <div className="feature-card anim-fade-up delay-4">
              <div className="card-icon-box">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                  <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"></path>
                  <polyline points="14 2 14 8 20 8"></polyline>
                  <line x1="16" y1="13" x2="8" y2="13"></line>
                  <line x1="16" y1="17" x2="8" y2="17"></line>
                  <polyline points="10 9 9 9 8 9"></polyline>
                </svg>
              </div>
              <h3 className="card-title">实时计费明细与可视化看板</h3>
              <p className="card-desc">
                提供毫秒级请求日志看板，完整记录 Prompt Tokens、Completion Tokens、模型耗时与消费明细，账目清晰准确。
              </p>
              <div className="card-footer-metric">
                <span className="metric-val">实时</span>
                <span className="metric-label">账单秒级清算</span>
              </div>
            </div>
          </div>
        </section>

        {/* 常见问题 FAQ 展开与收起 */}
        <section className="section-container" id="faq">
          <div className="section-header anim-fade-up">
            <div className="section-title-wrap">
              <span className="section-tag">常见疑问速查</span>
              <h2 className="section-title">常见问题解答</h2>
            </div>
            <p className="section-desc">关于服务接入、计费扣除与接口使用的常见解答。</p>
          </div>

          <div className="faq-list">
            {FAQS.map((faq, idx) => {
              const isOpen = openFaqIndex === idx
              return (
                <div key={idx} className={`faq-item ${isOpen ? 'open' : ''}`}>
                  <button
                    className="faq-question"
                    onClick={() => setOpenFaqIndex(isOpen ? null : idx)}
                  >
                    <span>{faq.q}</span>
                    <svg className="faq-arrow" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                      <polyline points="6 9 12 15 18 9"></polyline>
                    </svg>
                  </button>
                  {isOpen && (
                    <div className="faq-answer">
                      <p>{faq.a}</p>
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        </section>

        {/* 底部大 CTA 转化横幅 */}
        <section className="bottom-cta-section">
          <div className="bottom-cta-container">
            <h2 className="bottom-cta-title">准备好体验高速、统一的大模型 API 了吗？</h2>
            <p className="bottom-cta-desc">
              立即加入 FLYSTAR 飞心。仅需注册账号并生成 API Key，即可在 1 分钟内赋能您的智能应用。
            </p>
            <div className="bottom-cta-actions">
              <Link to="/console" className="btn btn-primary btn-large">进入系统控制台</Link>
              <Link to="/pricing" className="btn btn-outline btn-large">浏览模型广场</Link>
            </div>
          </div>
        </section>
      </main>

      {/* 底部页脚 */}
      <footer className="site-footer">
        <div className="footer-container">
          <div className="footer-brand-col">
            <div className="brand-logo">
              <img
                src="https://flystarglobal-1409427155.cos.eu-frankfurt.myqcloud.com/flystar-ai-logo.png"
                alt="FLYSTAR 飞心"
                className="brand-logo-img"
              />
              <span className="brand-name">FLYSTAR 飞心</span>
            </div>
            <p className="footer-brand-desc">
              全网主流大模型统一分发枢纽。为企业与个人开发者提供高可用、低时延的统一 API 聚合服务。
            </p>
            <div className="footer-status-pill">
              <span className="dot"></span> 全球多活节点集群在线
            </div>
          </div>

          <div className="footer-links-grid">
            <div className="footer-links-col">
              <h4 className="col-title">快捷入口</h4>
              <ul className="col-list">
                <li><Link to="/console">系统控制台</Link></li>
                <li><Link to="/pricing">模型广场</Link></li>
                <li><Link to="/token">API 令牌管理</Link></li>
                <li><Link to="/log">消耗明细与日志</Link></li>
                <li><Link to="/topup">额度充值中心</Link></li>
              </ul>
            </div>

            <div className="footer-links-col">
              <h4 className="col-title">热门模型</h4>
              <ul className="col-list">
                <li><Link to="/pricing">DeepSeek-V4.1-Flash (6折)</Link></li>
                <li><Link to="/pricing">Claude-Opus-5-5 (4折)</Link></li>
                <li><Link to="/pricing">GPT-6-Astra (3折)</Link></li>
                <li><Link to="/pricing">GPT-6.1-Sol (3折)</Link></li>
              </ul>
            </div>

            <div className="footer-links-col">
              <h4 className="col-title">开发支持</h4>
              <ul className="col-list">
                <li><a href="#quickstart">快速接入指南</a></li>
                <li><a href="#quickstart">Python / Node.js 接入</a></li>
                <li><a href="#pricing-calculator">真实成本测算器</a></li>
                <li><a href="#faq">常见问题与排障</a></li>
              </ul>
            </div>
          </div>
        </div>

        <div className="footer-bottom-bar">
          <div className="footer-bottom-container">
            <p className="copyright">© 2026 FLYSTAR 飞心. 保留所有权利. 统一大模型 API 聚合调度系统</p>
            <div className="footer-bottom-links">
              <span>安全传输保障 (SSL 256 位加密)</span>
              <span className="divider">|</span>
              <span>高可用分布式集群</span>
            </div>
          </div>
        </div>
      </footer>

      {/* 浮动复制提示 Toast */}
      {toastMessage && (
        <div className="toast-box show" id="toastBox">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
            <polyline points="20 6 9 17 4 12"></polyline>
          </svg>
          <span className="toast-msg">{toastMessage}</span>
        </div>
      )}
    </div>
  )
}
