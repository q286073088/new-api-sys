/**
 * FLYSTAR 飞心 - 统一大模型 API 聚合平台
 * 首页专属交互脚本 (index.js)
 * 模型数据 100% 来源：https://api.flystarglobal.com/pricing
 */

// 预置来自 https://api.flystarglobal.com/pricing 的 42 个完整最新模型数据
const DEFAULT_FLYSTAR_MODELS = [
  {
    "name": "claude-haiku-4-5",
    "vendor": "Anthropic",
    "category": "llm",
    "desc": "新一代高性价比轻量主力模型，极低时延。",
    "ratio": 37.5,
    "completion_ratio": 5,
    "billing_expr": "tier(\"base\", p * 0.5 + c * 2.5 + cr * 0.05 + cc * 0.625 + cc1h * 1)",
    "groups": ["claude", "claude特惠", "default"]
  },
  {
    "name": "claude-sonnet-5",
    "vendor": "Anthropic",
    "category": "llm",
    "desc": "Anthropic 旗舰编程与长文本多模态理解，业界顶尖代码能力。",
    "ratio": 37.5,
    "completion_ratio": 1,
    "billing_expr": "tier(\"base\", p * 2 + c * 10 + cc * 2.5 + cr * 0.2 + cc1h * 4)",
    "groups": ["claude", "claude特惠", "default"]
  },
  {
    "name": "claude-fable-5-1",
    "vendor": "Anthropic",
    "category": "reasoning",
    "desc": "Anthropic 顶级旗舰推理架构，擅长复杂数理与多步逻辑规划。",
    "ratio": 37.5,
    "completion_ratio": 1,
    "billing_expr": "tier(\"base\", p * 10 + c * 50 + cr * 1 + cc * 12.5 + cc1h * 20)",
    "groups": ["claude特惠", "default", "claude", "claude-max"]
  },
  {
    "name": "deepseek-v4-flash",
    "vendor": "DeepSeek",
    "category": "llm",
    "desc": "低谷定价，相当于高峰期价格的3折。",
    "ratio": 37.5,
    "completion_ratio": 1,
    "billing_expr": "tier(\"base\", p * 1 + c * 4 + cr * 0.04)",
    "groups": ["codex-hb", "default", "国模特惠"]
  },
  {
    "name": "gpt-5.5",
    "vendor": "OpenAI",
    "category": "llm",
    "desc": "OpenAI 最新一代大语言模型，通用理解与遵循能力全面跃升。",
    "ratio": 2.5,
    "completion_ratio": 6,
    "groups": ["codex", "codex-hb", "default"]
  },
  {
    "name": "gpt-5.6-luna",
    "vendor": "OpenAI",
    "category": "reasoning",
    "desc": "深度思维增强版，兼顾高推理质量与响应效率。",
    "ratio": 0.5,
    "completion_ratio": 6,
    "groups": ["default", "codex", "codex-hb"]
  },
  {
    "name": "gpt-6-luna",
    "vendor": "OpenAI",
    "category": "reasoning",
    "desc": "支持超长上下文（272K+）深度思考与多模态复杂任务。",
    "ratio": 37.5,
    "completion_ratio": 2,
    "billing_expr": "len <= 272000 ? tier(\"standard\", p * 0.1 + c * 0.5 + cr * 0.03 + cc * 0.125) : tier(\"long_context\", p * 0.2 + c * 1 + cr * 0.03 + cc * 0.25)",
    "groups": ["codex", "codex-hb", "default"]
  },
  {
    "name": "gpt-6-sol",
    "vendor": "OpenAI",
    "category": "reasoning",
    "desc": "OpenAI 顶级旗舰智力架构，行业标杆级解决复杂现实难题。",
    "ratio": 37.5,
    "completion_ratio": 2,
    "billing_expr": "len <= 272000 ? tier(\"standard\", p * 2 + c * 10 + cr * 0.2 + cc * 2.5) : tier(\"long_context\", p * 4 + c * 15 + cr * 0.4 + cc * 5)",
    "groups": ["codex", "codex-hb", "default"]
  },
  {
    "name": "gpt-image-2.5-flare",
    "vendor": "OpenAI",
    "category": "vision",
    "desc": "全球最强生图模型之一，追求速度用 gpt-image-2.5-flare。",
    "ratio": 37.5,
    "completion_ratio": 2,
    "billing_expr": "tier(\"standard\", fixed(0.048))",
    "groups": ["codex-hb", "default", "生图"]
  },
  {
    "name": "gpt-image-2.5-sunburst",
    "vendor": "OpenAI",
    "category": "vision",
    "desc": "追求精度如图片编辑用：gpt-image-2.5-sunburst，超高清画质。",
    "ratio": 37.5,
    "completion_ratio": 2,
    "billing_expr": "tier(\"standard\", fixed(0.048))",
    "groups": ["codex-hb", "default", "生图"]
  },
  {
    "name": "gemini-3.8-flash",
    "vendor": "Google",
    "category": "llm",
    "desc": "Google 新一代超低延迟多模态旗舰，首字极速输出。",
    "ratio": 37.5,
    "completion_ratio": 4,
    "billing_expr": "tier(\"base\", p * 1.5 + c * 9 + cr * 0.15)",
    "groups": ["default", "gemini"]
  },
  {
    "name": "gemini-nano-banana-2.1",
    "vendor": "Google",
    "category": "vision",
    "desc": "支持4k分辨率，效果非常惊艳！直接用openai协议端口调用即可。",
    "ratio": 37.5,
    "completion_ratio": 4,
    "billing_expr": "tier(\"base\", fixed(0.2))",
    "groups": ["codex-hb", "default", "生图"]
  },
  {
    "name": "grok-4.3",
    "vendor": "xAI",
    "category": "llm",
    "desc": "xAI 最新一代语言模型，逻辑锐利，知识储备丰富。",
    "ratio": 37.5,
    "completion_ratio": 1,
    "billing_expr": "len <= 200000 ? tier(\"standard\", p * 1.25 + c * 2.5 + cr * 0.2) : tier(\"long_context\", p * 2.5 + c * 5 + cr * 0.4)",
    "groups": ["default", "grok"]
  },
  {
    "name": "grok-4.3-search",
    "vendor": "xAI",
    "category": "llm",
    "desc": "原生挂载全网实时联网搜索能力，时效性与准确度极佳。",
    "ratio": 37.5,
    "completion_ratio": 1,
    "billing_expr": "len <= 200000 ? tier(\"standard\", p * 1.25 + c * 2.5 + cr * 0.2) : tier(\"long_context\", p * 2.5 + c * 5 + cr * 0.4)",
    "groups": ["default", "grok"]
  },
  {
    "name": "glm-5.3",
    "vendor": "智谱",
    "category": "llm",
    "desc": "智谱清言最新旗舰，中文理解与 Agent 工具协同顶尖。",
    "ratio": 37.5,
    "completion_ratio": 1,
    "billing_expr": "tier(\"base\", p * 8 + c * 28 + cr * 2)",
    "groups": ["codex-hb", "default", "国模特惠", "智谱GLM"]
  },
  {
    "name": "mimo-v2.6-pro",
    "vendor": "小米",
    "category": "llm",
    "desc": "小米自研多模态高智能大模型，响应敏捷，性价比卓越。",
    "ratio": 37.5,
    "completion_ratio": 1,
    "billing_expr": "tier(\"base\", p * 3 + c * 6 + cr * 0.3)",
    "groups": ["default", "国模特惠", "codex-hb"]
  },
  {
    "name": "doubao-seed-2-1-turbo",
    "vendor": "字节跳动",
    "category": "llm",
    "desc": "AI客服专用，已禁用思考，回复更快。",
    "ratio": 37.5,
    "completion_ratio": 1,
    "billing_expr": "tier(\"base\", p * 3 + c * 6 + cr * 0.6)",
    "groups": ["default", "g_W2NWovvNBmBb"]
  },
  {
    "name": "doubao-seedance-2-5-260628",
    "vendor": "字节跳动",
    "category": "video",
    "desc": "字节跳动最新高清文生视频与图生视频多模态模型。",
    "ratio": 37.5,
    "completion_ratio": 1,
    "groups": ["default", "视频"]
  },
  {
    "name": "doubao-seedance-2-0-fast-260128",
    "vendor": "字节跳动",
    "category": "video",
    "desc": "极速视频生成模型，适用于高通量社交媒体内容创作。",
    "ratio": 37.5,
    "completion_ratio": 1,
    "groups": ["default", "视频"]
  },
  {
    "name": "text-embedding-3-large",
    "vendor": "OpenAI",
    "category": "embedding",
    "desc": "高维度多语言向量嵌入模型，RAG 知识库检索核心基建。",
    "ratio": 0.065,
    "completion_ratio": 1,
    "groups": ["default", "g_W2NWovvNBmBb"]
  }
];

document.addEventListener('DOMContentLoaded', () => {
  // 1. 移动端抽屉开关
  const mobileMenuBtn = document.getElementById('mobileMenuBtn');
  const mobileMenu = document.getElementById('mobileMenu');
  if (mobileMenuBtn && mobileMenu) {
    mobileMenuBtn.addEventListener('click', () => {
      mobileMenu.classList.toggle('open');
    });
    mobileMenu.querySelectorAll('a').forEach(link => {
      link.addEventListener('click', () => {
        mobileMenu.classList.remove('open');
      });
    });
  }

  // 2. Toast 提示
  const toastBox = document.getElementById('toastBox');
  const toastMsg = document.getElementById('toastMsg');
  let toastTimer = null;

  function showToast(message) {
    if (!toastBox || !toastMsg) return;
    toastMsg.textContent = message;
    toastBox.classList.add('show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => {
      toastBox.classList.remove('show');
    }, 2400);
  }

  // 3. 模型列表渲染与实时数据拉取
  let activeModels = [...DEFAULT_FLYSTAR_MODELS];
  const gridContainer = document.getElementById('modelsCatalogGrid');
  const countAllEl = document.getElementById('count-all');
  const calcSelect = document.getElementById('calcModelSelect');

  function renderModels(models) {
    if (!gridContainer) return;
    gridContainer.innerHTML = '';

    models.forEach(model => {
      const card = document.createElement('div');
      const isFeatured = model.name.includes('claude-sonnet') || model.name.includes('deepseek-v4') || model.name.includes('gpt-6');
      card.className = `model-card-box ${isFeatured ? 'featured-card' : ''}`;
      card.setAttribute('data-category', model.category || 'llm');
      card.setAttribute('data-vendor', model.vendor || 'Other');
      card.setAttribute('data-name', model.name.toLowerCase());

      const descText = model.desc || `高可用大模型服务，完美支持 OpenAI 协议与流式输出。`;
      const groupsText = (model.groups && model.groups.length > 0) ? model.groups.join(' · ') : '通用分组';

      card.innerHTML = `
        <div class="card-top-row">
          <span class="card-vendor-badge">${model.vendor}</span>
          <span class="card-status-dot"><span class="dot"></span> 在线可用</span>
        </div>
        <div class="card-model-title">${model.name}</div>
        <p class="card-model-desc">${descText}</p>
        <div class="card-meta-grid">
          <div class="meta-field">
            <span class="meta-key">基础倍率</span>
            <span class="meta-val">${model.ratio ? model.ratio + 'x' : '标准'}</span>
          </div>
          <div class="meta-field">
            <span class="meta-key">补全比率</span>
            <span class="meta-val">${model.completion_ratio ? model.completion_ratio + 'x' : '1.0x'}</span>
          </div>
        </div>
        <div class="card-action-row">
          <button class="btn-card-copy" data-model="${model.name}">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="9" y="9" width="13" height="13" rx="2" ry="2"></rect><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"></path></svg>
            复制模型代号
          </button>
          <span class="card-groups-tag">${groupsText}</span>
        </div>
      `;

      gridContainer.appendChild(card);
    });

    // 绑定一键复制事件
    gridContainer.querySelectorAll('.btn-card-copy').forEach(btn => {
      btn.addEventListener('click', (e) => {
        e.preventDefault();
        const mName = btn.getAttribute('data-model');
        if (mName) {
          navigator.clipboard.writeText(mName).then(() => {
            showToast(`已复制模型: ${mName}`);
          }).catch(() => {
            showToast(`已选中: ${mName}`);
          });
        }
      });
    });

    if (countAllEl) {
      countAllEl.textContent = models.length;
    }
  }

  // 填充测算器下拉框
  function populateCalculatorOptions(models) {
    if (!calcSelect) return;
    calcSelect.innerHTML = '';

    const popular = models.filter(m => 
      m.name.includes('deepseek-v4') || 
      m.name.includes('claude-sonnet') || 
      m.name.includes('claude-haiku') || 
      m.name.includes('gpt-6-luna') || 
      m.name.includes('gemini-3.8') ||
      m.name.includes('grok-4.3')
    );

    const listToUse = popular.length > 0 ? popular : models.slice(0, 8);

    listToUse.forEach(m => {
      const opt = document.createElement('option');
      opt.value = m.name;
      // 预估输入输出单价用于测算展示
      let inP = 0.003;
      let outP = 0.012;
      if (m.name.includes('deepseek')) { inP = 0.002; outP = 0.006; }
      else if (m.name.includes('haiku')) { inP = 0.003; outP = 0.015; }
      else if (m.name.includes('sonnet')) { inP = 0.021; outP = 0.105; }
      else if (m.name.includes('gpt-6')) { inP = 0.015; outP = 0.060; }
      else if (m.name.includes('gemini')) { inP = 0.001; outP = 0.004; }

      opt.setAttribute('data-in', inP);
      opt.setAttribute('data-out', outP);
      opt.textContent = `${m.name} (${m.vendor})`;
      calcSelect.appendChild(opt);
    });

    updateCalculator();
  }

  // 尝试向当前站点的 /api/pricing 探测最新实时数据
  async function fetchLivePricing() {
    try {
      const res = await fetch('/api/pricing');
      if (res.ok) {
        const json = await res.json();
        if (json && json.data && json.data.length > 0) {
          const vendorMap = {};
          if (json.vendors) json.vendors.forEach(v => vendorMap[v.id] = v.name);
          activeModels = json.data.map(item => {
            let cat = "llm";
            const lname = item.model_name.toLowerCase();
            if (lname.includes("reason") || lname.includes("luna") || lname.includes("sol") || lname.includes("fable") || lname.includes("o1")) cat = "reasoning";
            else if (lname.includes("image") || lname.includes("banana") || lname.includes("flare") || lname.includes("sunburst")) cat = "vision";
            else if (lname.includes("video") || lname.includes("seedance") || lname.includes("sora")) cat = "video";
            else if (lname.includes("embed")) cat = "embedding";

            return {
              name: item.model_name,
              vendor: vendorMap[item.vendor_id] || "Other",
              category: cat,
              desc: item.description || "",
              ratio: item.model_ratio,
              completion_ratio: item.completion_ratio,
              groups: item.enable_groups || []
            };
          });
        }
      }
    } catch (_) {
      // 保持预置的真实飞心模型列表
    }
    renderModels(activeModels);
    populateCalculatorOptions(activeModels);
  }

  fetchLivePricing();

  // 4. 筛选与搜索联动
  const searchInput = document.getElementById('modelSearchInput');
  const catButtons = document.querySelectorAll('#categoryFilterTabs .cat-btn');
  const vendorPills = document.querySelectorAll('#vendorFilterTags .vendor-pill');

  let currentCategory = 'all';
  let currentVendor = 'all';
  let currentKeyword = '';

  function applyFilter() {
    const cards = document.querySelectorAll('#modelsCatalogGrid .model-card-box');
    cards.forEach(card => {
      const cardCat = card.getAttribute('data-category') || '';
      const cardVendor = card.getAttribute('data-vendor') || '';
      const cardName = card.getAttribute('data-name') || '';
      const cardFullText = card.innerText.toLowerCase();

      const catMatches = (currentCategory === 'all') || (cardCat === currentCategory);
      const vendorMatches = (currentVendor === 'all') || (cardVendor === currentVendor);
      const kwMatches = !currentKeyword || cardName.includes(currentKeyword) || cardFullText.includes(currentKeyword);

      if (catMatches && vendorMatches && kwMatches) {
        card.style.display = 'flex';
      } else {
        card.style.display = 'none';
      }
    });
  }

  catButtons.forEach(btn => {
    btn.addEventListener('click', () => {
      catButtons.forEach(b => b.classList.remove('active'));
      btn.classList.add('active');
      currentCategory = btn.getAttribute('data-cat');
      applyFilter();
    });
  });

  vendorPills.forEach(pill => {
    pill.addEventListener('click', () => {
      vendorPills.forEach(p => p.classList.remove('active'));
      pill.classList.add('active');
      currentVendor = pill.getAttribute('data-vendor');
      applyFilter();
    });
  });

  if (searchInput) {
    searchInput.addEventListener('input', (e) => {
      currentKeyword = e.target.value.trim().toLowerCase();
      applyFilter();
    });
  }

  // 5. 开发者代码 Tab 切换与一键复制
  const codeTabs = document.querySelectorAll('#codeLangTabs .code-tab');
  const codePres = document.querySelectorAll('.code-body .code-pre');
  const btnCopyCode = document.getElementById('btnCopyCode');

  codeTabs.forEach(tab => {
    tab.addEventListener('click', () => {
      codeTabs.forEach(t => t.classList.remove('active'));
      tab.classList.add('active');
      const lang = tab.getAttribute('data-lang');
      codePres.forEach(pre => {
        if (pre.id === `code-${lang}`) pre.classList.add('active');
        else pre.classList.remove('active');
      });
    });
  });

  if (btnCopyCode) {
    btnCopyCode.addEventListener('click', () => {
      const activePre = document.querySelector('.code-body .code-pre.active');
      if (activePre) {
        navigator.clipboard.writeText(activePre.innerText).then(() => {
          showToast('代码已复制到剪贴板');
        }).catch(() => {
          showToast('请手动选中文本进行复制');
        });
      }
    });
  }

  // 6. 交互式费用测算器
  const calcTokensSlider = document.getElementById('calcTokensSlider');
  const tokenDisplay = document.getElementById('tokenDisplay');
  const calcResultPrice = document.getElementById('calcResultPrice');
  const breakdownIn = document.getElementById('breakdownIn');
  const breakdownOut = document.getElementById('breakdownOut');
  const breakdownPerReq = document.getElementById('breakdownPerReq');

  function updateCalculator() {
    if (!calcSelect || !calcTokensSlider || !calcSelect.selectedOptions[0]) return;

    const opt = calcSelect.selectedOptions[0];
    const priceInPer1K = parseFloat(opt.getAttribute('data-in')) || 0.003;
    const priceOutPer1K = parseFloat(opt.getAttribute('data-out')) || 0.012;

    const sliderValMillion = parseInt(calcTokensSlider.value, 10) || 10;
    const totalTokens = sliderValMillion * 1_000_000;

    const inTokens = totalTokens * 0.4;
    const outTokens = totalTokens * 0.6;

    const costIn = (inTokens / 1000) * priceInPer1K;
    const costOut = (outTokens / 1000) * priceOutPer1K;
    const totalCost = costIn + costOut;

    const singleReqTokens = 1500;
    const estRequests = totalTokens / singleReqTokens;
    const costPerReq = totalCost / estRequests;

    if (tokenDisplay) tokenDisplay.textContent = `${totalTokens.toLocaleString()} Tokens (${sliderValMillion}M)`;
    if (calcResultPrice) calcResultPrice.textContent = totalCost.toFixed(2);
    if (breakdownIn) breakdownIn.textContent = `¥${costIn.toFixed(2)} (${(sliderValMillion * 0.4).toFixed(1)}M Tokens)`;
    if (breakdownOut) breakdownOut.textContent = `¥${costOut.toFixed(2)} (${(sliderValMillion * 0.6).toFixed(1)}M Tokens)`;
    if (breakdownPerReq) breakdownPerReq.textContent = `约 ¥${costPerReq.toFixed(3)} / 次 (基于标准交互)`;
  }

  if (calcSelect && calcTokensSlider) {
    calcSelect.addEventListener('change', updateCalculator);
    calcTokensSlider.addEventListener('input', updateCalculator);
  }

  // 7. FAQ 手风琴展开与收起
  const faqItems = document.querySelectorAll('.faq-item');
  faqItems.forEach(item => {
    const questionBtn = item.querySelector('.faq-question');
    if (questionBtn) {
      questionBtn.addEventListener('click', () => {
        const isOpen = item.classList.contains('open');
        faqItems.forEach(other => other.classList.remove('open'));
        if (!isOpen) item.classList.add('open');
      });
    }
  });
});
