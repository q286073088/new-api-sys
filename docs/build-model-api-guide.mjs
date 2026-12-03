// Run with: node docs/build-model-api-guide.mjs
// One Chinese Markdown source is built into a single self-contained HTML file
// with three document sets: the console guide, the AI app setup guide and the
// API reference. The app's React Markdown/CopyButton components require its
// runtime, so this static document reuses marked, Shiki and the actual shared
// clipboard implementation.
import { readFile, writeFile } from "node:fs/promises";
import * as nodeModule from "node:module";
const { createRequire } = nodeModule;
import { fileURLToPath, pathToFileURL } from "node:url";

const require = createRequire(new URL("../web/package.json", import.meta.url));
const { Marked, Renderer } = await import(pathToFileURL(require.resolve("marked")).href);
const { createHighlighter } = await import(pathToFileURL(require.resolve("shiki")).href);
let JSDOM = null;
try {
  ({ JSDOM } = await import(pathToFileURL(require.resolve("jsdom")).href));
} catch {
  // Node 20 下 jsdom 可能因 require(esm) 失败，回退至轻量正则索引提取
}
const source = await readFile(new URL("./model-api-guide.zh-CN.md", import.meta.url), "utf8");
for (const marker of ["<!-- guide -->", "<!-- apps -->", "<!-- docs -->"]) {
  if (!source.includes(marker)) throw new Error(`Missing ${marker} marker`);
}
const [introSource, afterGuide] = source.split("<!-- guide -->");
const [guideSource, afterApps] = afterGuide.split("<!-- apps -->");
const [appsSource, docsSource] = afterApps.split("<!-- docs -->");
const downloadSource = `${source.replaceAll(/<!-- (?:guide|apps|docs) -->\n?/gu, "").trimEnd()}\n`;
const highlighter = await createHighlighter({
  themes: ["vitesse-dark"],
  langs: ["bash", "http", "python", "javascript", "json", "powershell", "toml", "yaml"],
});
const codeSamples = [];
let currentSection = null;

const guideMeta = [
  ["guide-dashboard", "数据看板"],
  ["guide-api-keys", "API 密钥"],
  ["guide-chat", "聊天"],
  ["guide-playground", "游乐场"],
  ["guide-usage-logs", "使用日志"],
  ["guide-task-logs", "任务日志"],
  ["guide-wallet", "钱包"],
  ["guide-profile", "个人设置"],
  ["guide-pricing", "定价"],
  ["guide-support", "联系客服"],
];
const docMeta = [
  ["quickstart", "快速开始"],
  ["endpoints", "接口一览"],
  ["chat", "文本与视觉"],
  ["responses", "Responses"],
  ["native", "Claude & Gemini"],
  ["images", "图片生成与编辑"],
  ["retrieval", "向量与重排序"],
  ["audio", "语音与实时交互"],
  ["tasks", "视频与异步任务"],
  ["troubleshooting", "错误与重试"],
  ["limits", "接入边界"],
];
const appSlugs = new Map([
  ["Claude Code", "claude-code"],
  ["Codex CLI", "codex-cli"],
  ["Codex 客户端", "codex-client"],
  ["CC Switch", "cc-switch"],
  ["Cline", "cline"],
  ["Continue", "continue"],
  ["Aider", "aider"],
  ["VS Code", "vscode"],
  ["TRAE", "trae"],
  ["ZCode", "zcode"],
  ["WorkBuddy", "workbuddy"],
  ["DeepSeek Harness", "deepseek-harness"],
  ["Factory Droid CLI", "factory-droid-cli"],
  ["Cherry Studio", "cherry-studio"],
  ["Chatbox", "chatbox"],
  ["NextChat", "nextchat"],
  ["LobeHub", "lobehub"],
  ["DeepChat", "deepchat"],
  ["Open WebUI", "open-webui"],
  ["AionUi", "aionui"],
  ["OpenClaw", "openclaw"],
  ["Dify", "dify"],
  ["n8n", "n8n"],
  ["RAGFlow", "ragflow"],
  ["AnythingLLM", "anythingllm"],
  ["Flowise", "flowise"],
  ["LibreChat", "librechat"],
  ["Memoh", "memoh"],
  ["Jupyter", "jupyter"],
  ["AstrBot", "astrbot"],
  ["LangBot", "langbot"],
  ["LunaTranslator", "luna-translator"],
  ["FluentRead", "fluent-read"],
]);

function escapeHtml(value) {
  return value
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

const markdown = new Marked({
  gfm: true,
  renderer: {
    html(token) {
      return escapeHtml(token.text);
    },
    heading(token) {
      const content = this.parser.parseInline(token.tokens);
      if (token.depth === 1) return "";
      if (token.depth === 2) {
        return `<h2 id="${currentSection.id}" tabindex="-1">${content}</h2>`;
      }
      const number = token.text.match(/^(\d+(?:\.\d+)*)/u)?.[1] ?? "";
      const id = `${currentSection.id}-${number.replaceAll(".", "-")}`;
      currentSection.toc.push({ id, title: token.text.replace(/^\d+(?:\.\d+)*\s*/u, "") });
      return `<h3 id="${id}" tabindex="-1">${content}</h3>`;
    },
    code(token) {
      const id = codeSamples.length;
      codeSamples.push(token.text);
      const lang = token.lang || "text";
      const label =
        {
          bash: "cURL / Shell",
          python: "Python",
          javascript: "Node.js",
          http: "HTTP",
          json: "JSON",
          powershell: "PowerShell",
          toml: "TOML",
          yaml: "YAML",
        }[lang] || lang;
      const code = highlighter.codeToHtml(token.text, { lang, theme: "vitesse-dark" });
      return `<figure class="code-block"><figcaption><span class="code-language">${label}</span><button type="button" class="copy-code" data-copy-code="${id}" aria-label="复制 ${label} 代码"><svg class="icon" aria-hidden="true"><use href="#icon-copy"/></svg><span>复制</span></button></figcaption>${code}</figure>`;
    },
    image(token) {
      const alt = escapeHtml(token.text);
      if (token.href.startsWith("screenshots/")) {
        return `<span class="doc-figure"><span class="doc-figure-empty">截图待补充<code>${escapeHtml(token.href)}</code></span><span class="doc-figure-caption">${alt}</span></span>`;
      }
      const title = token.title ? ` title="${escapeHtml(token.title)}"` : "";
      return `<img class="doc-figure-image" src="${escapeHtml(token.href)}" alt="${alt}"${title} loading="lazy">`;
    },
    table(token) {
      return `<div class="table-scroll" role="region" aria-label="参考表格" tabindex="0">${Renderer.prototype.table.call(this, token)}</div>`;
    },
  },
});

function parseHeadingSections(markdownSource, metaList, kind) {
  const sections = [];
  let section = null;
  for (const token of markdown.lexer(markdownSource)) {
    if (token.type === "heading" && token.depth === 2) {
      const meta = metaList[sections.length];
      if (!meta) throw new Error(`Unexpected extra ${kind} section: ${token.text}`);
      section = {
        id: meta[0],
        label: meta[1],
        kind,
        title: token.text,
        tokens: [token],
        toc: [],
      };
      sections.push(section);
      continue;
    }
    if (section) section.tokens.push(token);
  }
  if (sections.length !== metaList.length) {
    throw new Error(`The ${kind} document must match its navigation sections`);
  }
  return sections;
}

const guideSections = parseHeadingSections(guideSource, guideMeta, "guide");
const docSections = parseHeadingSections(docsSource, docMeta, "docs");

const apps = [];
let app = null;
for (const token of markdown.lexer(appsSource)) {
  if (token.type === "heading" && token.depth === 2) {
    const slug = appSlugs.get(token.text);
    if (!slug) throw new Error(`Add an id for the new app: ${token.text}`);
    app = {
      id: `app-${slug}`,
      label: token.text,
      kind: "apps",
      title: token.text,
      category: "",
      description: "",
      tokens: [token],
      toc: [],
    };
    apps.push(app);
    continue;
  }
  if (!app) continue;
  if (!app.category && token.type === "blockquote") {
    const [category, ...rest] = token.text.split("·").map((part) => part.trim());
    app.category = category;
    app.description = rest.join(" · ").replaceAll("`", "");
    continue;
  }
  app.tokens.push(token);
}
if (apps.length !== appSlugs.size) {
  throw new Error("Every configured app must appear in the Markdown source");
}

const categories = [...new Set(apps.map((item) => item.category))];
const searchIndex = [];

function renderPage(page) {
  currentSection = page;
  return markdown.parser(page.tokens);
}

function stripHtmlText(fragment) {
  return fragment
    .replaceAll(/<script[\s\S]*?<\/script>/giu, " ")
    .replaceAll(/<style[\s\S]*?<\/style>/giu, " ")
    .replaceAll(/<[^>]+>/gu, " ")
    .replaceAll("&lt;", "<")
    .replaceAll("&gt;", ">")
    .replaceAll("&quot;", '"')
    .replaceAll("&#39;", "'")
    .replaceAll("&amp;", "&")
    .replaceAll(/\s+/gu, " ")
    .trim();
}

function collectSearch(page, html) {
  if (JSDOM) {
    const document = new JSDOM(html).window.document;
    for (const heading of document.querySelectorAll("h2, h3")) {
      if (!heading.id) continue;
      let content = "";
      for (
        let next = heading.nextElementSibling;
        next && !/^H[23]$/u.test(next.tagName);
        next = next.nextElementSibling
      ) {
        content += ` ${next.textContent}`;
      }
      searchIndex.push({
        title: heading.textContent,
        id: heading.id,
        section: page.id,
        text: content.replaceAll(/\s+/gu, " ").trim(),
      });
    }
    return;
  }

  const headingRegex = /<h([23])\b[^>]*\bid="([^"]+)"[^>]*>([\s\S]*?)<\/h\1>/giu;
  const matches = [...html.matchAll(headingRegex)];
  for (let i = 0; i < matches.length; i++) {
    const current = matches[i];
    const nextStart = i + 1 < matches.length ? matches[i + 1].index : html.length;
    const bodySlice = html.slice(current.index + current[0].length, nextStart);
    searchIndex.push({
      title: stripHtmlText(current[3]),
      id: current[2],
      section: page.id,
      text: stripHtmlText(bodySlice),
    });
  }
}

const categoryIds = new Map(categories.map((category, index) => [category, `apps-group-${index + 1}`]));
const appGroups = categories
  .map((category) => {
    const groupApps = apps.filter((item) => item.category === category);
    return `<section class="app-group"><h3 id="${categoryIds.get(category)}">${escapeHtml(category)}</h3><div class="app-grid">${groupApps
      .map(
        (item) =>
          `<a class="app-card" href="#${item.id}"><span class="app-number">${String(apps.indexOf(item) + 1).padStart(2, "0")}</span><span class="app-body"><strong>${escapeHtml(item.label)}</strong><small>${escapeHtml(item.description)}</small></span></a>`,
      )
      .join("")}</div></section>`;
  })
  .join("");
const appsIndexHtml = `<div class="apps-hero"><p class="eyebrow"><i></i> FLYSTAR 飞心 / AI APPS</p><h2 id="apps" tabindex="-1">AI 应用</h2><p>按应用类型收录飞心接入教程。选择一个应用查看它的地址、密钥和模型填写方式；每个教程都从最小可用配置开始。地址怎么拼、密钥在哪里创建等通用规则见 <a href="#quickstart">AI 文档 · 开始前准备</a>。</p><p class="apps-count">共 ${apps.length} 个应用 · ${categories.length} 个类别</p></div>${appGroups}`;
const appsOverview = {
  id: "apps",
  label: "应用总览",
  kind: "apps",
  title: "AI 应用",
  toc: categories.map((category) => ({ id: categoryIds.get(category), title: category })),
  html: appsIndexHtml,
};

const pages = [...guideSections, appsOverview, ...apps, ...docSections];

const rendered = new Map();
for (const page of pages) {
  if (page.html) {
    collectSearch(page, page.html);
    continue;
  }
  const html = renderPage(page);
  collectSearch(page, html);
  rendered.set(page.id, html);
}

const panelMarkup = pages
  .map((page) => {
    let html = rendered.get(page.id) ?? page.html;
    if (page.id === "quickstart") {
      html = `<!-- INTRO -->${html}`;
    }
    if (page.kind === "apps" && page.id !== "apps") {
      const wizardMap = {
        "app-claude-code": '<div class="wiz-root" data-wizard="claude"></div>',
        "app-codex-cli": '<div class="wiz-root" data-wizard="codex" data-default-use="cli"></div>',
        "app-codex-client": '<div class="wiz-root" data-wizard="codex" data-default-use="desktop"></div>',
      };
      const wizardHtml = wizardMap[page.id];
      if (wizardHtml) {
        const headingMatch = html.match(/^<h2\b[^>]*>[\s\S]*?<\/h2>/u);
        const headingHtml = headingMatch ? headingMatch[0] : "";
        const restHtml = headingMatch ? html.slice(headingHtml.length) : html;
        html = `<p class="app-kicker">${escapeHtml(page.category)} · 飞心接入教程</p>${headingHtml}${wizardHtml}<details class="guide-introduction wiz-raw-toggle"><summary>查看完整文本版说明</summary>${restHtml}</details>`;
      } else {
        html = `<p class="app-kicker">${escapeHtml(page.category)} · 飞心接入教程</p>${html}`;
      }
    }
    if (page.kind === "apps") {
      html = `${html}<p class="app-back"><a href="#apps">← 返回 AI 应用</a></p>`;
    }
    const toc = page.toc
      .map((item) => `<a href="#${item.id}">${escapeHtml(item.title)}</a>`)
      .join("");
    const siblings = pages.filter((item) => item.kind === page.kind);
    const siblingIndex = siblings.indexOf(page);
    const previous = siblings[siblingIndex - 1];
    const next = siblings[siblingIndex + 1];
    const pager = `<nav class="page-navigation" aria-label="章节翻页">${previous ? `<a href="#${previous.id}"><small>← 上一页</small><strong>${escapeHtml(previous.label)}</strong></a>` : "<span></span>"}${
      next
        ? `<a class="next-page" href="#${next.id}"><small>下一页 →</small><strong>${escapeHtml(next.label)}</strong></a>`
        : "<span></span>"
    }</nav>`;
    return `<section class="doc-panel" data-section="${page.id}" ${page.id === "apps" ? "" : "hidden"}><div class="document-layout"><div class="prose">${html}${pager}</div><aside class="on-this-page"><p>本页目录</p>${toc || (page.kind === "apps" ? `<a href="#apps">AI 应用总览</a>` : `<a href="#${page.id}">${escapeHtml(page.label)}</a>`)}<div class="aside-note">API 根地址<code>api.flystarai.com</code><a href="#quickstart">API 接入指南 ↗</a></div></aside></div></section>`;
  })
  .join("\n");

const navItem = (item, badge) =>
  `<a class="nav-item" href="#${item.id}" data-nav="${item.id}"><span class="nav-marker"></span>${escapeHtml(item.label)}${badge ? `<span class="nav-badge">${badge}</span>` : ""}</a>`;
const navigation = [
  { kind: "guide", title: "使用指南", items: guideSections },
  { kind: "apps", title: "AI 应用", items: [appsOverview, ...apps] },
  { kind: "docs", title: "开始接入", items: docSections.slice(0, 2) },
  { kind: "docs", title: "模型与接口", items: docSections.slice(2, 9) },
  { kind: "docs", title: "排障与参考", items: docSections.slice(9) },
]
  .map(
    (group) =>
      `<div class="nav-group" data-nav-group="${group.kind}"${group.kind === "apps" ? "" : " hidden"}><p>${group.title}</p>${group.items
        .map((item) => navItem(item, item.id === "apps" ? String(apps.length) : ""))
        .join("")}</div>`,
  )
  .join("");

const intro = await new Marked({
  gfm: true,
  renderer: {
    heading() {
      return "";
    },
    html(token) {
      return escapeHtml(token.text);
    },
  },
}).parse(introSource);
const rawClipboardTs = await readFile(
  new URL("../web/src/lib/copy-to-clipboard.ts", import.meta.url),
  "utf8",
);
// 兼容 Node 20（无内置 stripTypeScriptTypes）与 Node 22+
const clipboardSource =
  typeof nodeModule.stripTypeScriptTypes === "function"
    ? nodeModule.stripTypeScriptTypes(rawClipboardTs)
    : rawClipboardTs
        .replace(/function\s+fallbackCopyToClipboard\s*\(\s*text\s*:\s*string\s*\)\s*:\s*boolean/, "function fallbackCopyToClipboard(text)")
        .replace(/export\s+async\s+function\s+copyToClipboard\s*\(\s*text\s*:\s*string\s*\)\s*:\s*Promise<boolean>/, "export async function copyToClipboard(text)");
const template = await readFile(
  new URL("./model-api-guide.template.html", import.meta.url),
  "utf8",
);
const publicFont = await readFile(
  new URL(
    "../web/node_modules/@fontsource-variable/public-sans/files/public-sans-latin-wght-normal.woff2",
    import.meta.url,
  ),
);
const loraFont = await readFile(
  new URL(
    "../web/node_modules/@fontsource-variable/lora/files/lora-latin-wght-normal.woff2",
    import.meta.url,
  ),
);
const values = {
  PUBLIC_FONT: publicFont.toString("base64"),
  LORA_FONT: loraFont.toString("base64"),
  NAVIGATION: navigation,
  MARKDOWN_DOWNLOAD: `data:text/markdown;charset=utf-8;base64,${Buffer.from(downloadSource).toString("base64")}`,
  PANELS: panelMarkup.replace(
    "<!-- INTRO -->",
    `<details class="guide-introduction"><summary>阅读范围与模型约定</summary>${intro}</details>`,
  ),
  CLIPBOARD: clipboardSource,
  DATA: JSON.stringify({
    codeSamples,
    searchIndex,
    sections: pages.map(({ id, label, kind, toc }) => ({ id, label, kind, toc })),
  }).replaceAll("<", "\\u003c"),
};
const output = template.replaceAll(/@@([A-Z_]+)@@/gu, (_, name) => {
  if (!(name in values)) throw new Error(`Unknown template slot ${name}`);
  return values[name];
});
const outputPath = new URL("./model-api-guide.html", import.meta.url);
await writeFile(outputPath, output);
highlighter.dispose();
console.log(
  `Built ${fileURLToPath(outputPath)}: ${guideSections.length} guide sections, ${apps.length} apps, ${docSections.length} API sections, ${codeSamples.length} code samples, ${Math.round(Buffer.byteLength(output) / 1024)} KiB`,
);
