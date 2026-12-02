// 文档可视化编辑台前端交互逻辑
const state = {
  sections: [],
  activeId: null,
  dirty: false,
  cosConfigured: false,
  previewMode: "live", // live | built
  pendingImage: null, // { dataUrl, origWidth, origHeight, replacePlaceholderUrl }
  previewTimer: null,
};

const els = {
  dirtyBadge: document.getElementById("dirtyBadge"),
  cosStatusText: document.getElementById("cosStatusText"),
  btnCosConfig: document.getElementById("btnCosConfig"),
  btnOpenBuilt: document.getElementById("btnOpenBuilt"),
  btnSaveOnly: document.getElementById("btnSaveOnly"),
  btnSaveBuild: document.getElementById("btnSaveBuild"),
  sectionSearch: document.getElementById("sectionSearch"),
  sectionTree: document.getElementById("sectionTree"),
  placeholderCount: document.getElementById("placeholderCount"),
  placeholderList: document.getElementById("placeholderList"),
  currentGroupTag: document.getElementById("currentGroupTag"),
  currentSectionTitle: document.getElementById("currentSectionTitle"),
  markdownEditor: document.getElementById("markdownEditor"),
  editorStats: document.getElementById("editorStats"),
  dropZone: document.getElementById("dropZone"),
  dropOverlay: document.getElementById("dropOverlay"),
  btnPickImage: document.getElementById("btnPickImage"),
  hiddenFileInput: document.getElementById("hiddenFileInput"),
  livePreview: document.getElementById("livePreview"),
  builtPreview: document.getElementById("builtPreview"),
  btnRefreshPreview: document.getElementById("btnRefreshPreview"),
  cosModal: document.getElementById("cosModal"),
  cosForm: document.getElementById("cosForm"),
  imageModal: document.getElementById("imageModal"),
  imageModalTitle: document.getElementById("imageModalTitle"),
  imagePreviewImg: document.getElementById("imagePreviewImg"),
  imageDimInfo: document.getElementById("imageDimInfo"),
  imgAltInput: document.getElementById("imgAltInput"),
  imgNameInput: document.getElementById("imgNameInput"),
  imgScaleSelect: document.getElementById("imgScaleSelect"),
  imgFormatSelect: document.getElementById("imgFormatSelect"),
  imgTargetSelect: document.getElementById("imgTargetSelect"),
  btnConfirmUpload: document.getElementById("btnConfirmUpload"),
  toast: document.getElementById("toast"),
};

let toastTimer = null;
function showToast(message) {
  els.toast.textContent = message;
  els.toast.classList.remove("hidden");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => els.toast.classList.add("hidden"), 3200);
}

function setDirty(flag) {
  state.dirty = flag;
  els.dirtyBadge.textContent = flag ? "有未保存修改" : "已同步";
  els.dirtyBadge.className = `status-badge ${flag ? "status-dirty" : "status-clean"}`;
}

function updateCosBadge(configured) {
  state.cosConfigured = configured;
  els.cosStatusText.textContent = configured ? "COS 已配置" : "COS 未配置";
}

function getActiveSection() {
  return state.sections.find((s) => s.id === state.activeId) || null;
}

/**
 * 扫描当前内存所有章节中的 screenshots/ 占位符
 */
function collectPlaceholders() {
  const regex = /!\[([^\]]*)\]\((screenshots\/[^)\s]+)\)/g;
  const list = [];
  for (const sec of state.sections) {
    let m;
    while ((m = regex.exec(sec.content)) !== null) {
      list.push({
        sectionId: sec.id,
        sectionTitle: sec.title,
        alt: m[1] || "未命名截图",
        url: m[2],
      });
    }
  }
  return list;
}

function renderSectionTree() {
  const keyword = els.sectionSearch.value.trim().toLowerCase();
  const groupOrder = [
    ["intro", "前言与约定"],
    ["guide", "使用指南"],
    ["apps", "AI 应用"],
    ["docs", "API 文档"],
  ];

  els.sectionTree.innerHTML = "";
  for (const [groupKey, groupLabel] of groupOrder) {
    const items = state.sections.filter((s) => {
      if (s.group !== groupKey) return false;
      if (!keyword) return true;
      return s.title.toLowerCase().includes(keyword) || s.content.toLowerCase().includes(keyword);
    });
    if (!items.length) continue;

    const header = document.createElement("div");
    header.className = "tree-group-title";
    header.textContent = `${groupLabel} (${items.length})`;
    els.sectionTree.appendChild(header);

    for (const sec of items) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = `tree-item${sec.id === state.activeId ? " active" : ""}`;
      btn.dataset.sectionId = sec.id;

      const labelSpan = document.createElement("span");
      labelSpan.textContent = sec.title;
      btn.appendChild(labelSpan);

      if (/!\[[^\]]*\]\(screenshots\//.test(sec.content)) {
        const dot = document.createElement("span");
        dot.className = "tree-item-dot";
        dot.title = "包含待补充截图";
        btn.appendChild(dot);
      }

      btn.addEventListener("click", () => selectSection(sec.id));
      els.sectionTree.appendChild(btn);
    }
  }
}

function renderPlaceholderList() {
  const items = collectPlaceholders();
  els.placeholderCount.textContent = String(items.length);
  els.placeholderList.innerHTML = "";

  if (!items.length) {
    const empty = document.createElement("li");
    empty.className = "placeholder-item";
    empty.textContent = "所有截图占位符均已替换为真实图片地址。";
    els.placeholderList.appendChild(empty);
    return;
  }

  for (const item of items) {
    const li = document.createElement("li");
    li.className = "placeholder-item";

    const title = document.createElement("strong");
    title.textContent = `${item.sectionTitle} · ${item.alt}`;
    const code = document.createElement("code");
    code.textContent = item.url;

    const actions = document.createElement("div");
    actions.className = "placeholder-actions";

    const btnLocate = document.createElement("button");
    btnLocate.type = "button";
    btnLocate.className = "tool-btn";
    btnLocate.textContent = "定位章节";
    btnLocate.addEventListener("click", () => selectSection(item.sectionId));

    const btnReplace = document.createElement("button");
    btnReplace.type = "button";
    btnReplace.className = "tool-btn tool-btn-accent";
    btnReplace.textContent = "上传并替换";
    btnReplace.addEventListener("click", () => {
      selectSection(item.sectionId);
      state.pendingReplaceTarget = item;
      els.hiddenFileInput.click();
    });

    actions.append(btnLocate, btnReplace);
    li.append(title, code, actions);
    els.placeholderList.appendChild(li);
  }
}

function selectSection(id) {
  const sec = state.sections.find((s) => s.id === id);
  if (!sec) return;
  state.activeId = id;
  els.currentGroupTag.textContent = sec.groupLabel;
  els.currentSectionTitle.textContent = sec.title;
  els.markdownEditor.value = sec.content;
  updateStats();
  renderSectionTree();
  schedulePreview();
}

function updateStats() {
  const text = els.markdownEditor.value;
  els.editorStats.textContent = `${text.length} 字符 · ${text.split(/\r?\n/).length} 行`;
}

async function refreshLivePreview() {
  if (state.previewMode !== "live") return;
  const markdown = els.markdownEditor.value;
  try {
    const res = await fetch("/api/preview", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ markdown }),
    });
    const data = await res.json();
    // 对尚未替换的 screenshots/ 占位图做醒目提示框
    const tmp = document.createElement("div");
    tmp.innerHTML = data.html || "";
    tmp.querySelectorAll("img").forEach((img) => {
      const src = img.getAttribute("src") || "";
      if (src.startsWith("screenshots/")) {
        const box = document.createElement("div");
        box.className = "preview-placeholder-box";
        box.textContent = `待补充截图占位符: ${img.getAttribute("alt") || ""} (${src})`;
        img.replaceWith(box);
      }
    });
    els.livePreview.innerHTML = tmp.innerHTML;
  } catch (err) {
    els.livePreview.textContent = `预览渲染失败: ${err.message}`;
  }
}

function schedulePreview() {
  clearTimeout(state.previewTimer);
  state.previewTimer = setTimeout(refreshLivePreview, 220);
}

/**
 * 在编辑器光标处插入文本
 */
function insertAtCursor(snippet) {
  const ta = els.markdownEditor;
  const start = ta.selectionStart;
  const end = ta.selectionEnd;
  const before = ta.value.slice(0, start);
  const after = ta.value.slice(end);
  ta.value = before + snippet + after;
  const nextPos = start + snippet.length;
  ta.setSelectionRange(nextPos, nextPos);
  ta.focus();
  onEditorInput();
}

function onEditorInput() {
  const sec = getActiveSection();
  if (sec) {
    sec.content = els.markdownEditor.value;
  }
  setDirty(true);
  updateStats();
  renderPlaceholderList();
  schedulePreview();
}

async function saveDocument(withBuild) {
  const btn = withBuild ? els.btnSaveBuild : els.btnSaveOnly;
  btn.disabled = true;
  try {
    const res = await fetch("/api/save", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ sections: state.sections, build: withBuild }),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || "保存失败");
    setDirty(false);
    renderSectionTree();
    renderPlaceholderList();

    if (withBuild && data.buildResult) {
      if (data.buildResult.ok) {
        showToast(`保存并编译成功 (${data.buildResult.durationMs}ms)`);
        if (state.previewMode === "built") {
          els.builtPreview.src = `/built-guide?t=${Date.now()}`;
        }
      } else {
        const msg = data.buildResult.stderr || "编译脚本执行失败";
        showToast(`文档已保存，但 HTML 编译报错：${msg.slice(0, 120)}`);
      }
    } else {
      showToast(`已保存 (${Math.round(data.bytes / 1024)} KB)`);
    }
  } catch (err) {
    showToast(`操作失败: ${err.message}`);
  } finally {
    btn.disabled = false;
  }
}

/**
 * 打开图片处理弹窗（支持剪贴板 File、拖拽 File 或选择文件）
 */
function openImageModalWithFile(file, replaceItem = null) {
  if (!file || !file.type.startsWith("image/")) {
    showToast("请选择或粘贴有效的图片文件");
    return;
  }
  const reader = new FileReader();
  reader.onload = () => {
    const img = new Image();
    img.onload = () => {
      state.pendingImage = {
        dataUrl: reader.result,
        origWidth: img.naturalWidth,
        origHeight: img.naturalHeight,
        replaceItem,
      };
      els.imagePreviewImg.src = reader.result;
      els.imageDimInfo.textContent = `原始尺寸: ${img.naturalWidth} × ${img.naturalHeight} px · ${(file.size / 1024).toFixed(1)} KB`;
      els.imageModalTitle.textContent = replaceItem
        ? `替换占位截图: ${replaceItem.url}`
        : "图片处理与上传";
      els.imgAltInput.value = replaceItem ? replaceItem.alt : "界面截图";
      els.imgNameInput.value = replaceItem
        ? replaceItem.url.replace(/^screenshots\//, "")
        : file.name || `screenshot-${Date.now()}.png`;
      els.imgTargetSelect.value = state.cosConfigured ? "cos" : "local";
      els.imageModal.classList.remove("hidden");
    };
    img.src = reader.result;
  };
  reader.readAsDataURL(file);
}

/**
 * 通过 Canvas 对图片进行缩放/转格式处理，返回新 DataURL
 */
function processImageWithCanvas(pending) {
  return new Promise((resolve) => {
    const img = new Image();
    img.onload = () => {
      const scaleVal = els.imgScaleSelect.value;
      const format = els.imgFormatSelect.value;
      let targetW = img.naturalWidth;
      let targetH = img.naturalHeight;

      if (scaleVal === "max1440" && targetW > 1440) {
        const ratio = 1440 / targetW;
        targetW = 1440;
        targetH = Math.round(targetH * ratio);
      } else if (scaleVal !== "1" && scaleVal !== "max1440") {
        const r = Number(scaleVal);
        targetW = Math.max(1, Math.round(targetW * r));
        targetH = Math.max(1, Math.round(targetH * r));
      }

      const canvas = document.createElement("canvas");
      canvas.width = targetW;
      canvas.height = targetH;
      const ctx = canvas.getContext("2d");
      ctx.drawImage(img, 0, 0, targetW, targetH);

      const quality = format === "image/jpeg" || format === "image/webp" ? 0.88 : undefined;
      resolve(canvas.toDataURL(format, quality));
    };
    img.src = pending.dataUrl;
  });
}

async function confirmUploadImage() {
  if (!state.pendingImage) return;
  els.btnConfirmUpload.disabled = true;
  els.btnConfirmUpload.textContent = "正在上传...";
  try {
    const processedDataUrl = await processImageWithCanvas(state.pendingImage);
    const target = els.imgTargetSelect.value;
    const alt = els.imgAltInput.value.trim() || "界面截图";
    const fileName = els.imgNameInput.value.trim() || `img-${Date.now()}.png`;
    const replaceItem = state.pendingImage.replaceItem;

    const res = await fetch("/api/upload-image", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        dataUrl: processedDataUrl,
        fileName,
        target,
        customKey: replaceItem ? replaceItem.url : undefined,
      }),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || "上传失败");

    if (replaceItem) {
      // 替换目标章节中对应的占位符 URL
      const sec = state.sections.find((s) => s.id === replaceItem.sectionId);
      if (sec) {
        const escapedUrl = replaceItem.url.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
        const pattern = new RegExp(`!\\[[^\\]]*\\]\\(${escapedUrl}\\)`, "g");
        sec.content = sec.content.replace(pattern, `![${alt}](${data.url})`);
        if (state.activeId === sec.id) {
          els.markdownEditor.value = sec.content;
        }
      }
      onEditorInput();
      showToast(`已上传并替换占位符为 ${data.url}`);
    } else {
      insertAtCursor(`\n![${alt}](${data.url})\n`);
      showToast(`图片已上传: ${data.url}`);
    }

    els.imageModal.classList.add("hidden");
    state.pendingImage = null;
  } catch (err) {
    showToast(`上传失败: ${err.message}`);
  } finally {
    els.btnConfirmUpload.disabled = false;
    els.btnConfirmUpload.textContent = "确认上传并插入文档";
  }
}

async function openCosConfigModal() {
  try {
    const res = await fetch("/api/cos-config");
    const cfg = await res.json();
    els.cosForm.elements.secretId.value = cfg.secretId || "";
    els.cosForm.elements.secretKey.value = "";
    els.cosForm.elements.secretKey.placeholder = cfg.hasSecretKey
      ? "已保存密钥（留空则保持不变）"
      : "请输入 SecretKey";
    els.cosForm.elements.bucket.value = cfg.bucket || "";
    els.cosForm.elements.region.value = cfg.region || "ap-guangzhou";
    els.cosForm.elements.prefix.value = cfg.prefix ?? "docs/screenshots/";
    els.cosForm.elements.customDomain.value = cfg.customDomain || "";
    els.cosModal.classList.remove("hidden");
  } catch (err) {
    showToast(`读取配置失败: ${err.message}`);
  }
}

async function init() {
  const res = await fetch("/api/doc");
  const data = await res.json();
  state.sections = data.sections || [];
  updateCosBadge(data.cosConfigured);
  renderPlaceholderList();

  if (state.sections.length) {
    selectSection(state.sections[0].id);
  }
}

// 事件绑定
els.markdownEditor.addEventListener("input", onEditorInput);
els.sectionSearch.addEventListener("input", renderSectionTree);

els.btnSaveOnly.addEventListener("click", () => saveDocument(false));
els.btnSaveBuild.addEventListener("click", () => saveDocument(true));
els.btnOpenBuilt.addEventListener("click", () => window.open("/built-guide", "_blank"));
els.btnCosConfig.addEventListener("click", openCosConfigModal);
els.btnConfirmUpload.addEventListener("click", confirmUploadImage);

els.btnRefreshPreview.addEventListener("click", () => {
  if (state.previewMode === "live") {
    refreshLivePreview();
  } else {
    els.builtPreview.src = `/built-guide?t=${Date.now()}`;
  }
});

// 左侧 Tab 切换
document.querySelectorAll("[data-side-tab]").forEach((btn) => {
  btn.addEventListener("click", () => {
    const tab = btn.dataset.sideTab;
    document.querySelectorAll("[data-side-tab]").forEach((b) => b.classList.remove("active"));
    btn.classList.add("active");
    document.getElementById("panelSections").classList.toggle("hidden", tab !== "sections");
    document.getElementById("panelImages").classList.toggle("hidden", tab !== "images");
  });
});

// 右侧预览模式切换
document.querySelectorAll("[data-preview-mode]").forEach((btn) => {
  btn.addEventListener("click", () => {
    const mode = btn.dataset.previewMode;
    state.previewMode = mode;
    document.querySelectorAll("[data-preview-mode]").forEach((b) => b.classList.remove("active"));
    btn.classList.add("active");
    els.livePreview.classList.toggle("hidden", mode !== "live");
    els.builtPreview.classList.toggle("hidden", mode !== "built");
    if (mode === "live") {
      refreshLivePreview();
    } else {
      els.builtPreview.src = `/built-guide?t=${Date.now()}`;
    }
  });
});

// 快捷插入按钮
document.querySelectorAll("[data-insert]").forEach((btn) => {
  btn.addEventListener("click", () => {
    const kind = btn.dataset.insert;
    if (kind === "heading") insertAtCursor("\n### 小节标题\n");
    if (kind === "bold") insertAtCursor("**重点内容**");
    if (kind === "code") insertAtCursor("\n```bash\n# 示例命令\n```\n");
    if (kind === "table") {
      insertAtCursor("\n| 参数 | 说明 | 示例 |\n| --- | --- | --- |\n| model | 模型名称 | gpt-4o |\n");
    }
  });
});

// 图片选择、粘贴、拖拽
els.btnPickImage.addEventListener("click", () => {
  state.pendingReplaceTarget = null;
  els.hiddenFileInput.click();
});

els.hiddenFileInput.addEventListener("change", (e) => {
  const file = e.target.files?.[0];
  e.target.value = "";
  if (file) {
    openImageModalWithFile(file, state.pendingReplaceTarget || null);
    state.pendingReplaceTarget = null;
  }
});

els.markdownEditor.addEventListener("paste", (e) => {
  const items = e.clipboardData?.items;
  if (!items) return;
  for (const item of items) {
    if (item.type.startsWith("image/")) {
      e.preventDefault();
      const file = item.getAsFile();
      if (file) openImageModalWithFile(file, null);
      break;
    }
  }
});

els.dropZone.addEventListener("dragover", (e) => {
  e.preventDefault();
  els.dropOverlay.classList.remove("hidden");
});
els.dropZone.addEventListener("dragleave", (e) => {
  if (e.target === els.dropZone || e.target === els.dropOverlay) {
    els.dropOverlay.classList.add("hidden");
  }
});
els.dropZone.addEventListener("drop", (e) => {
  e.preventDefault();
  els.dropOverlay.classList.add("hidden");
  const file = e.dataTransfer?.files?.[0];
  if (file) openImageModalWithFile(file, null);
});

// 弹窗关闭
document.querySelectorAll("[data-close-modal]").forEach((btn) => {
  btn.addEventListener("click", () => {
    document.getElementById(btn.dataset.closeModal).classList.add("hidden");
  });
});

// 保存 COS 配置
els.cosForm.addEventListener("submit", async (e) => {
  e.preventDefault();
  const formData = new FormData(els.cosForm);
  const payload = Object.fromEntries(formData.entries());
  try {
    const res = await fetch("/api/cos-config", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || "保存失败");
    updateCosBadge(data.cosConfigured);
    els.cosModal.classList.add("hidden");
    showToast("腾讯云 COS 配置已保存");
  } catch (err) {
    showToast(`配置保存失败: ${err.message}`);
  }
});

// Ctrl+S 快捷保存
window.addEventListener("keydown", (e) => {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
    e.preventDefault();
    saveDocument(false);
  }
});

init().catch((err) => showToast(`初始化失败: ${err.message}`));
