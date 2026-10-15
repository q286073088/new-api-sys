export interface FlystarModel {
  name: string
  vendor: 'Anthropic' | 'OpenAI' | 'xAI' | 'Google' | 'DeepSeek' | 'Zhipu' | 'ByteDance' | 'Other'
  vendorLabel: string
  tags: string[]
  pricingDesc: string
  endpoints: string[]
  groups: string[]
  contextWindow?: string
}

export const FLYSTAR_MODELS: FlystarModel[] = [
  // Anthropic 旗舰与主力系列
  {
    name: 'claude-opus-5-5',
    vendor: 'Anthropic',
    vendorLabel: 'Anthropic',
    tags: ['顶尖推理', '复杂代码', '200K'],
    pricingDesc: '分级计费 · 原生 Prompt Cache 优惠',
    endpoints: ['anthropic', 'openai'],
    groups: ['claude', 'default'],
    contextWindow: '200K'
  },
  {
    name: 'claude-opus-5',
    vendor: 'Anthropic',
    vendorLabel: 'Anthropic',
    tags: ['深度思考', '长文创作', '200K'],
    pricingDesc: '分级计费 · 原生 Prompt Cache 优惠',
    endpoints: ['anthropic', 'openai'],
    groups: ['claude', 'default'],
    contextWindow: '200K'
  },
  {
    name: 'claude-sonnet-5-5',
    vendor: 'Anthropic',
    vendorLabel: 'Anthropic',
    tags: ['全能主力', '极速编程', '200K'],
    pricingDesc: '输入 $3.00 / 输出 $15.00 (每M)',
    endpoints: ['anthropic', 'openai'],
    groups: ['claude', 'default'],
    contextWindow: '200K'
  },
  {
    name: 'claude-sonnet-5',
    vendor: 'Anthropic',
    vendorLabel: 'Anthropic',
    tags: ['高性价比', '多模态视觉', '200K'],
    pricingDesc: '分级计费 · 支持 Tool Use',
    endpoints: ['anthropic', 'openai'],
    groups: ['claude', 'default'],
    contextWindow: '200K'
  },
  {
    name: 'claude-haiku-4-5',
    vendor: 'Anthropic',
    vendorLabel: 'Anthropic',
    tags: ['毫秒级响应', '轻量高频', '200K'],
    pricingDesc: '输入 $0.50 / 输出 $2.50 (每M)',
    endpoints: ['anthropic', 'openai'],
    groups: ['claude', 'claude特惠', 'default'],
    contextWindow: '200K'
  },
  {
    name: 'claude-fable-5-1',
    vendor: 'Anthropic',
    vendorLabel: 'Anthropic',
    tags: ['拟真多轮', '长程记忆', '200K'],
    pricingDesc: '分级计费 · 原生透传',
    endpoints: ['anthropic', 'openai'],
    groups: ['claude', 'default'],
    contextWindow: '200K'
  },
  {
    name: 'claude-fable-5',
    vendor: 'Anthropic',
    vendorLabel: 'Anthropic',
    tags: ['情感交互', '角色模拟', '200K'],
    pricingDesc: '分级计费 · 原生透传',
    endpoints: ['anthropic', 'openai'],
    groups: ['claude', 'default'],
    contextWindow: '200K'
  },

  // OpenAI 家族
  {
    name: 'gpt-6.1-sol',
    vendor: 'OpenAI',
    vendorLabel: 'OpenAI',
    tags: ['新一代顶尖', '数学代码推理', '128K'],
    pricingDesc: '按 Token 实报实销 · 官方直连',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'gpt-6-sol',
    vendor: 'OpenAI',
    vendorLabel: 'OpenAI',
    tags: ['高级推理', '多步骤规划', '128K'],
    pricingDesc: '按 Token 实报实销 · 官方直连',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'gpt-6-luna',
    vendor: 'OpenAI',
    vendorLabel: 'OpenAI',
    tags: ['敏捷对话', '高吞吐', '128K'],
    pricingDesc: '按 Token 实报实销 · 极低延迟',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'gpt-6-astra',
    vendor: 'OpenAI',
    vendorLabel: 'OpenAI',
    tags: ['多模态融合', '图文音解析', '128K'],
    pricingDesc: '按 Token 实报实销 · 多模态直连',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'gpt-5.6-sol',
    vendor: 'OpenAI',
    vendorLabel: 'OpenAI',
    tags: ['成熟稳定', '复杂业务链路', '128K'],
    pricingDesc: '基准倍率 37.5 · 实报实销',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'gpt-5.6-luna',
    vendor: 'OpenAI',
    vendorLabel: 'OpenAI',
    tags: ['高性价比', '日常问答开发', '128K'],
    pricingDesc: '基准倍率 37.5 · 实报实销',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'gpt-5.6-terra',
    vendor: 'OpenAI',
    vendorLabel: 'OpenAI',
    tags: ['超长文分析', '知识库检索', '128K'],
    pricingDesc: '基准倍率 37.5 · 实报实销',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'gpt-5.5',
    vendor: 'OpenAI',
    vendorLabel: 'OpenAI',
    tags: ['标准通用', '兼容生态', '128K'],
    pricingDesc: '基准倍率 37.5 · 实报实销',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'gpt-image-2.5-sunburst',
    vendor: 'OpenAI',
    vendorLabel: 'OpenAI',
    tags: ['图像生成', '高保真渲染', 'DALL-E'],
    pricingDesc: '按张计价 · 原生透传',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: 'N/A'
  },
  {
    name: 'gpt-image-2.5-flare',
    vendor: 'OpenAI',
    vendorLabel: 'OpenAI',
    tags: ['快速出图', '概念设计', 'DALL-E'],
    pricingDesc: '按张计价 · 原生透传',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: 'N/A'
  },
  {
    name: 'gpt-image-2',
    vendor: 'OpenAI',
    vendorLabel: 'OpenAI',
    tags: ['经典绘画', '通用绘图', 'DALL-E'],
    pricingDesc: '按张计价 · 原生透传',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: 'N/A'
  },
  {
    name: 'text-embedding-3-large',
    vendor: 'OpenAI',
    vendorLabel: 'OpenAI',
    tags: ['文本向量', '高精度语义', 'RAG首选'],
    pricingDesc: '超低 Token 费率 · 向量直连',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '8K'
  },

  // xAI Grok 家族
  {
    name: 'grok-4.7',
    vendor: 'xAI',
    vendorLabel: 'xAI',
    tags: ['旗舰推理', '实时互联网知识', '128K'],
    pricingDesc: '阶梯表达式计费 · 官方直达',
    endpoints: ['openai'],
    groups: ['grok', 'default'],
    contextWindow: '128K'
  },
  {
    name: 'grok-4.6',
    vendor: 'xAI',
    vendorLabel: 'xAI',
    tags: ['深度分析', '无审查真实回答', '128K'],
    pricingDesc: '阶梯表达式计费 · 官方直达',
    endpoints: ['openai'],
    groups: ['grok', 'default'],
    contextWindow: '128K'
  },
  {
    name: 'grok-4.5',
    vendor: 'xAI',
    vendorLabel: 'xAI',
    tags: ['敏捷通用', '幽默敏锐', '128K'],
    pricingDesc: '阶梯表达式计费 · 官方直达',
    endpoints: ['openai'],
    groups: ['grok', 'default'],
    contextWindow: '128K'
  },
  {
    name: 'grok-4.3',
    vendor: 'xAI',
    vendorLabel: 'xAI',
    tags: ['标准版', '长文本支持', '200K'],
    pricingDesc: '输入 $1.25 / 输出 $2.5 (<=200K)',
    endpoints: ['openai'],
    groups: ['default', 'grok'],
    contextWindow: '200K'
  },
  {
    name: 'grok-4.3-search',
    vendor: 'xAI',
    vendorLabel: 'xAI',
    tags: ['实时联网', '新闻溯源', '200K'],
    pricingDesc: '输入 $1.25 / 输出 $2.5 (<=200K)',
    endpoints: ['openai'],
    groups: ['grok', 'default'],
    contextWindow: '200K'
  },

  // Google Gemini 家族
  {
    name: 'gemini-4-argon',
    vendor: 'Google',
    vendorLabel: 'Google',
    tags: ['次世代推理', '1M超大上下文', '超长音频视频'],
    pricingDesc: '百万上下文 · 分段阶梯计费',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '1M'
  },
  {
    name: 'gemini-3.8-flash',
    vendor: 'Google',
    vendorLabel: 'Google',
    tags: ['极速响应', '海量并发', '1M'],
    pricingDesc: '极致性价比 · 极低 Token 单价',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '1M'
  },
  {
    name: 'gemini-nano-banana-2.1',
    vendor: 'Google',
    vendorLabel: 'Google',
    tags: ['超轻量级', '边缘部署适配', '32K'],
    pricingDesc: '极低成本 · 高吞吐首选',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '32K'
  },

  // DeepSeek 深度求索家族
  {
    name: 'deepseek-v4-pro',
    vendor: 'DeepSeek',
    vendorLabel: 'DeepSeek',
    tags: ['深度思维链', '代码攻坚', '64K'],
    pricingDesc: '国货之光 · 极高性价比',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '64K'
  },
  {
    name: 'deepseek-v4.1-flash',
    vendor: 'DeepSeek',
    vendorLabel: 'DeepSeek',
    tags: ['毫秒吐字', '高并发吞吐', '64K'],
    pricingDesc: '极速推理 · 超低延迟透传',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '64K'
  },
  {
    name: 'deepseek-v4-flash',
    vendor: 'DeepSeek',
    vendorLabel: 'DeepSeek',
    tags: ['极速轻量', '知识问答', '64K'],
    pricingDesc: '超低成本 · 原生接口',
    endpoints: ['default'],
    groups: ['default'],
    contextWindow: '64K'
  },

  // 智谱 GLM 家族
  {
    name: 'glm-5.3',
    vendor: 'Zhipu',
    vendorLabel: '智谱 AI',
    tags: ['国产旗舰', '复杂中文语境', '128K'],
    pricingDesc: '官方原生链路 · 实报实销',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'glm-5.3-flash',
    vendor: 'Zhipu',
    vendorLabel: '智谱 AI',
    tags: ['免费/低成本', '高速并发', '128K'],
    pricingDesc: '超低成本 · 高速透传',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },

  // 字节跳动 豆包 / SeaDance 家族
  {
    name: 'doubao-seed-2-1-pro',
    vendor: 'ByteDance',
    vendorLabel: '火山引擎',
    tags: ['豆包旗舰', '商业场景深耕', '128K'],
    pricingDesc: '火山引擎原厂通道 · 极速直达',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'doubao-seed-2-1-turbo',
    vendor: 'ByteDance',
    vendorLabel: '火山引擎',
    tags: ['加速吞吐', '大规模文本处理', '128K'],
    pricingDesc: '高并发低单价 · 稳定可用',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'doubao-seedance-2-5-260628',
    vendor: 'ByteDance',
    vendorLabel: '火山引擎',
    tags: ['SeaDance', '视频理解与生成', '多模态'],
    pricingDesc: '多模态专用费率 · 按规结算',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'doubao-seedance-2-0-260128',
    vendor: 'ByteDance',
    vendorLabel: '火山引擎',
    tags: ['SeaDance', '视听多模态交互', '多模态'],
    pricingDesc: '多模态专用费率 · 按规结算',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'doubao-seedance-2-0-fast-260128',
    vendor: 'ByteDance',
    vendorLabel: '火山引擎',
    tags: ['SeaDance极速', '流式实时视听', '多模态'],
    pricingDesc: '低延迟通道 · 原生直连',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },
  {
    name: 'doubao-seedance-2-0-mini-260615',
    vendor: 'ByteDance',
    vendorLabel: '火山引擎',
    tags: ['SeaDance轻量', '高频短视频处理', '多模态'],
    pricingDesc: '极低成本 · 原生直连',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  },

  // 其他优质精选（Kimi / 小米 MIMO / 工具）
  {
    name: 'kimi-k3',
    vendor: 'Other',
    vendorLabel: '月之暗面',
    tags: ['超长文解读', '金融法律分析', '200K'],
    pricingDesc: '官方直达链路 · 逐字计费',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '200K'
  },
  {
    name: 'mimo-v2.6-pro',
    vendor: 'Other',
    vendorLabel: '小米 MIMO',
    tags: ['端侧指令', '智能硬件互联', '64K'],
    pricingDesc: '官方原生通道 · 实报实销',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '64K'
  },
  {
    name: 'mimo-v2.6-flash',
    vendor: 'Other',
    vendorLabel: '小米 MIMO',
    tags: ['轻快响应', 'IoT 敏捷交互', '64K'],
    pricingDesc: '超低延迟通道 · 原生透传',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '64K'
  },
  {
    name: 'codex-auto-review',
    vendor: 'Other',
    vendorLabel: '开发者工具',
    tags: ['自动化代码审查', 'Diff 检测', 'DevOps'],
    pricingDesc: '专有审查模型 · 实报实销',
    endpoints: ['openai'],
    groups: ['default'],
    contextWindow: '128K'
  }
]
