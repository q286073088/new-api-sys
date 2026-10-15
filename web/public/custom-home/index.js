/**
 * FLYSTAR 飞心 - 统一大模型 API 聚合平台
 * 首页专属交互脚本 (index.js)
 * 包含：深色/浅色主题切换、真实 90% 缓存成本测算、代码复制与 FAQ
 */

document.addEventListener('DOMContentLoaded', () => {
  // 1. 深色与浅色主题切换
  const themeToggleBtn = document.getElementById('themeToggleBtn');
  
  function getPreferredTheme() {
    const saved = localStorage.getItem('flystar_theme');
    if (saved) return saved;
    return window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
  }

  function setTheme(theme) {
    document.documentElement.setAttribute('data-theme', theme);
    localStorage.setItem('flystar_theme', theme);
  }

  // 初始化主题状态
  setTheme(getPreferredTheme());

  if (themeToggleBtn) {
    themeToggleBtn.addEventListener('click', () => {
      const current = document.documentElement.getAttribute('data-theme') || 'dark';
      const nextTheme = current === 'dark' ? 'light' : 'dark';
      setTheme(nextTheme);
      showToast(nextTheme === 'light' ? '已切换至浅色模式' : '已切换至深色模式');
    });
  }

  // 2. 移动端抽屉开关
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

  // 3. Toast 提示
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
    }, 2200);
  }

  // 4. 开发者代码 Tab 切换与一键复制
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
          showToast('代码已成功复制到剪贴板');
        }).catch(() => {
          showToast('请手动选中文本进行复制');
        });
      }
    });
  }

  // 5. 生产级 90% 缓存费用测算器 (按 1 亿 Token 换算，输入 85%, 输出 15%, 90% 缓存命中，含模型特惠折扣)
  const calcSelect = document.getElementById('calcModelSelect');
  const calcTokensSlider = document.getElementById('calcTokensSlider');
  const tokenDisplay = document.getElementById('tokenDisplay');
  const calcResultPrice = document.getElementById('calcResultPrice');
  const breakdownHit = document.getElementById('breakdownHit');
  const breakdownMiss = document.getElementById('breakdownMiss');
  const breakdownOut = document.getElementById('breakdownOut');
  const breakdownOriginal = document.getElementById('breakdownOriginal');
  const saveTag = document.getElementById('saveTag');

  function updateCalculator() {
    if (!calcSelect || !calcTokensSlider || !calcSelect.selectedOptions[0]) return;

    const opt = calcSelect.selectedOptions[0];
    const discountLabel = opt.getAttribute('data-label') || '特惠折扣';
    
    // 折后单价 (每 1M Token, 单位: 元)
    const priceHitPer1M = parseFloat(opt.getAttribute('data-hit')) || 0.08;
    const priceMissPer1M = parseFloat(opt.getAttribute('data-miss')) || 0.80;
    const priceOutPer1M = parseFloat(opt.getAttribute('data-out')) || 3.20;

    // 官方原厂无折扣无缓存基准单价 (每 1M Token, 单位: 元)
    const origMissPer1M = parseFloat(opt.getAttribute('data-origmiss')) || 1.33;
    const origOutPer1M = parseFloat(opt.getAttribute('data-origout')) || 5.33;

    // 滑块值 (单位: M Tokens, 默认 100M = 1 亿)
    const sliderValMillion = parseInt(calcTokensSlider.value, 10) || 100;
    const totalTokensMillion = sliderValMillion;

    // 流量分布模型：输入 85%，输出 15%
    const totalInputMillion = totalTokensMillion * 0.85;
    const totalOutputMillion = totalTokensMillion * 0.15;

    // 智能 Prompt Cache 命中率 90%
    const hitInputMillion = totalInputMillion * 0.90; // 占总流量 76.5%
    const missInputMillion = totalInputMillion * 0.10; // 占总流量 8.5%

    // 实际折后费用测算
    const costHit = hitInputMillion * priceHitPer1M;
    const costMiss = missInputMillion * priceMissPer1M;
    const costOut = totalOutputMillion * priceOutPer1M;
    const totalActualCost = costHit + costMiss + costOut;

    // 官方原厂无折扣、无缓存原价对比
    const costOriginal = (totalInputMillion * origMissPer1M) + (totalOutputMillion * origOutPer1M);
    const savePercent = costOriginal > 0 ? Math.round(((costOriginal - totalActualCost) / costOriginal) * 100) : 80;

    // Token 显示文案格式化
    let tokenText = `${(totalTokensMillion * 1_000_000).toLocaleString()} Tokens (${totalTokensMillion}M)`;
    if (totalTokensMillion === 100) {
      tokenText = `100,000,000 Tokens (1 亿 / 100M 基准)`;
    } else if (totalTokensMillion > 100) {
      tokenText = `${(totalTokensMillion * 1_000_000).toLocaleString()} Tokens (${(totalTokensMillion / 100).toFixed(1)} 亿 / ${totalTokensMillion}M)`;
    }

    if (tokenDisplay) {
      tokenDisplay.textContent = tokenText;
    }
    if (calcResultPrice) {
      calcResultPrice.textContent = totalActualCost.toFixed(2);
      calcResultPrice.classList.remove('anim-bump');
      void calcResultPrice.offsetWidth; // 触发 reflow 重启动画
      calcResultPrice.classList.add('anim-bump');
    }
    if (breakdownHit) {
      breakdownHit.textContent = `¥${costHit.toFixed(2)} (${hitInputMillion.toFixed(1)}M Tokens)`;
    }
    if (breakdownMiss) {
      breakdownMiss.textContent = `¥${costMiss.toFixed(2)} (${missInputMillion.toFixed(1)}M Tokens)`;
    }
    if (breakdownOut) {
      breakdownOut.textContent = `¥${costOut.toFixed(2)} (${totalOutputMillion.toFixed(1)}M Tokens)`;
    }
    if (breakdownOriginal) {
      breakdownOriginal.textContent = `约 ¥${costOriginal.toFixed(2)}`;
    }
    if (saveTag) {
      saveTag.textContent = `${discountLabel} · 叠加缓存立省 ${savePercent}%`;
    }
  }

  if (calcSelect && calcTokensSlider) {
    calcSelect.addEventListener('change', updateCalculator);
    calcTokensSlider.addEventListener('input', updateCalculator);
    updateCalculator();
  }

  // 6. FAQ 手风琴展开与收起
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

  // 7. 页面元素渐进式平滑入场动效 (Scroll Entrance Observer)
  const animElements = document.querySelectorAll('.anim-fade-up, .anim-pop');
  
  // 页面加载完成后立即激活首屏 Hero 区域，确保首屏无需等待滚动
  const heroAnimElements = document.querySelectorAll('#hero .anim-fade-up, #hero .anim-pop');
  heroAnimElements.forEach(el => el.classList.add('is-visible'));

  if ('IntersectionObserver' in window) {
    const observer = new IntersectionObserver((entries) => {
      entries.forEach(entry => {
        if (entry.isIntersecting) {
          entry.target.classList.add('is-visible');
          observer.unobserve(entry.target);
        }
      });
    }, {
      rootMargin: '0px 0px -40px 0px',
      threshold: 0.1
    });

    animElements.forEach(el => {
      if (!el.classList.contains('is-visible')) {
        observer.observe(el);
      }
    });
  } else {
    // 降级兜底直接激活
    animElements.forEach(el => el.classList.add('is-visible'));
  }
});
