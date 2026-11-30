// Run with: node docs/build-model-api-guide.mjs
// Two Chinese Markdown sources are built into one self-contained HTML file:
// the API guide and the AI app setup guide. The app's React Markdown/CopyButton
// components require its runtime, so this static document reuses marked, Shiki
// and the actual shared clipboard implementation.
import { readFile, writeFile } from "node:fs/promises";
import { createRequire, stripTypeScriptTypes } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";

const require = createRequire(new URL("../web/package.json", import.meta.url));
const { Marked, Renderer } = await import(pathToFileURL(require.resolve("marked")).href);
const { createHighlighter } = await import(pathToFileURL(require.resolve("shiki")).href);
const { JSDOM } = await import(pathToFileURL(require.resolve("jsdom")).href);
const source = await readFile(new URL("./model-api-guide.zh-CN.md", import.meta.url), "utf8");
const [docsSource, appsSource] = source.split("<!-- apps -->");
const downloadSource = `${docsSource.trimEnd()}

${(appsSource ?? "").trim()}
`;
const highlighter = await createHighlighter({
  themes: ["vitesse-dark"],
  langs: ["bash", "http", "python", "javascript", "json", "powershell", "toml", "yaml"],
});
const codeSamples = [];
const sectionIndex = [];
let currentSection = null;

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
    table(token) {
      return `<div class="table-scroll" role="region" aria-label="参考表格" tabindex="0">${Renderer.prototype.table.call(this, token)}</div>`;
    },
  },
});

const docSections = [];
const docTokens = markdown.lexer(docsSource);
let introduction = "";
for (const token of docTokens) {
  if (token.type === "heading" && token.depth === 2) {
    const meta = docMeta[docSections.length];
    if (!meta) throw new Error(`Unexpected extra Markdown section: ${token.text}`);
    currentSection = {
      id: meta[0],
      label: meta[1],
      kind: "docs",
      title: token.text,
      tokens: [token],
      toc: [],
    };
    docSections.push(currentSection);
    continue;
  }
  if (docSections.length) docSections.at(-1).tokens.push(token);
  else introduction += token.raw;
}
if (docSections.length !== docMeta.length) {
  throw new Error("The guide must match its navigation sections");
}

const apps = [];
let app = null;
for (const token of markdown.lexer(appsSource ?? "")) {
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

function collectSearch(page, html) {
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
}

const cards = apps
  .map(
    (item, index) =>
      `<a class="app-card" href="#${item.id}"><span class="app-number">${String(index + 1).padStart(2, "0")}</span><span class="app-body"><strong>${escapeHtml(item.label)}</strong><small>${escapeHtml(item.description)}</small></span></a>`,
  )
  .join("");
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

const pages = [
  ...docSections,
  {
    id: "apps",
    label: "应用总览",
    kind: "apps",
    title: "AI 应用",
    toc: categories.map((category) => ({ id: categoryIds.get(category), title: category })),
    html: appsIndexHtml,
  },
  ...apps,
];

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
  .map((page, index) => {
    let html = rendered.get(page.id) ?? page.html;
    if (page.id === "quickstart") {
      html = `<!-- INTRO -->${html}`;
    }
    if (page.kind === "apps" && page.id !== "apps") {
      html = `<p class="app-kicker">${escapeHtml(page.category)} · 飞心接入教程</p>${html}`;
    }
    if (page.kind === "apps") {
      html = `${html}<p class="app-back"><a href="#apps">← 返回 AI 应用</a></p>`;
    }
    const toc = page.toc
      .map((item) => `<a href="#${item.id}">${escapeHtml(item.title)}</a>`)
      .join("");
    const previous = pages[index - 1];
    const next = pages[index + 1];
    const pager = `<nav class="page-navigation" aria-label="章节翻页">${previous ? `<a href="#${previous.id}"><small>← 上一页</small><strong>${escapeHtml(previous.label)}</strong></a>` : "<span></span>"}${
      next
        ? `<a class="next-page" href="#${next.id}"><small>下一页 →</small><strong>${escapeHtml(next.label)}</strong></a>`
        : "<span></span>"
    }</nav>`;
    return `<section class="doc-panel" data-section="${page.id}" ${index ? "hidden" : ""}><div class="document-layout"><div class="prose">${html}${pager}</div><aside class="on-this-page"><p>本页目录</p>${toc || (page.kind === "apps" ? `<a href="#apps">AI 应用总览</a>` : `<a href="#${page.id}">${escapeHtml(page.label)}</a>`)}<div class="aside-note">API 根地址<code>api.flystarai.com</code><a href="#quickstart">API 接入指南 ↗</a></div></aside></div></section>`;
  })
  .join("\n");

const navigation = [
  { title: "开始接入", items: docSections.slice(0, 2) },
  { title: "模型与接口", items: docSections.slice(2, 9) },
  { title: "排障与参考", items: docSections.slice(9) },
  { title: "AI 应用", items: [pages.find((page) => page.id === "apps"), ...apps] },
]
  .map(
    (group) =>
      `<div class="nav-group"><p>${group.title}</p>${group.items
        .map(
          (item) =>
            `<a class="nav-item" href="#${item.id}" data-nav="${item.id}"><span class="nav-marker"></span>${escapeHtml(item.label)}${item.id === "apps" ? `<span class="nav-badge">${apps.length}</span>` : ""}</a>`,
        )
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
}).parse(introduction);
const clipboardSource = stripTypeScriptTypes(
  await readFile(new URL("../web/src/lib/copy-to-clipboard.ts", import.meta.url), "utf8"),
);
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
  `Built ${fileURLToPath(outputPath)}: ${docSections.length} API sections, ${apps.length} apps, ${codeSamples.length} code samples, ${Math.round(Buffer.byteLength(output) / 1024)} KiB`,
);