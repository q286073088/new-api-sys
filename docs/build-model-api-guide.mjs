// Run with: node docs/build-model-api-guide.mjs
// The Chinese guide is the content source; the output is a self-contained HTML file.
// The app's React Markdown/CopyButton components require its runtime. This static
// document reuses marked, Shiki and the actual shared clipboard implementation.
import { readFile, writeFile } from "node:fs/promises";
import { createRequire, stripTypeScriptTypes } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";

const require = createRequire(new URL("../web/package.json", import.meta.url));
const { Marked, Renderer } = await import(pathToFileURL(require.resolve("marked")).href);
const { createHighlighter } = await import(pathToFileURL(require.resolve("shiki")).href);
const { JSDOM } = await import(pathToFileURL(require.resolve("jsdom")).href);
const source = await readFile(new URL("./model-api-guide.zh-CN.md", import.meta.url), "utf8");
const highlighter = await createHighlighter({
  themes: ["vitesse-dark"],
  langs: ["bash", "http", "python", "javascript", "json", "toml", "yaml"],
});
const codeSamples = [];
const sections = [];
const sectionIds = [
  "quickstart",
  "endpoints",
  "chat",
  "responses",
  "native",
  "images",
  "retrieval",
  "audio",
  "tasks",
  "coding-tools",
  "desktop-clients",
  "automation",
  "troubleshooting",
  "limits",
];
const sectionLabels = [
  "快速开始",
  "接口一览",
  "文本与视觉",
  "Responses",
  "Claude & Gemini",
  "图片生成与编辑",
  "向量与重排序",
  "语音与实时交互",
  "视频与异步任务",
  "AI 编程工具",
  "桌面客户端",
  "自动化平台",
  "错误与重试",
  "接入边界",
];
let currentSection = null;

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
      const number = token.text.match(/^(\d+(?:\.\d+)*)/u)?.[1] ?? "";
      const id =
        token.depth === 2
          ? currentSection.id
          : `${currentSection.id}-${number.replaceAll(".", "-")}`;
      if (token.depth === 3) {
        currentSection.toc.push({ id, title: token.text.replace(/^\d+(?:\.\d+)*\s*/u, "") });
      }
      return `<h${token.depth} id="${id}" tabindex="-1">${content}</h${token.depth}>`;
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
const tokens = markdown.lexer(source);
let introduction = "";
for (const token of tokens) {
  if (token.type === "heading" && token.depth === 2) {
    const index = sections.length;
    if (!sectionIds[index]) throw new Error("Add navigation metadata for the new Markdown section");
    currentSection = {
      id: sectionIds[index],
      label: sectionLabels[index],
      title: token.text,
      tokens: [],
      toc: [],
    };
    sections.push(currentSection);
  }
  if (currentSection) currentSection.tokens.push(token);
  else introduction += token.raw;
}
if (sections.length !== sectionIds.length) {
  throw new Error("The guide must match its navigation sections");
}

const searchIndex = [];
const panels = [];
for (const [index, section] of sections.entries()) {
  currentSection = section;
  const html = markdown.parser(section.tokens);
  const document = new JSDOM(html).window.document;
  for (const heading of document.querySelectorAll("h2, h3")) {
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
      section: section.id,
      text: content.replaceAll(/\s+/gu, " ").trim(),
    });
  }
  const toc = section.toc
    .map((item) => `<a href="#${item.id}">${escapeHtml(item.title)}</a>`)
    .join("");
  const previous = sections[index - 1];
  const next = sections[index + 1];
  const pager = `<nav class="page-navigation" aria-label="章节翻页">${previous ? `<a href="#${previous.id}"><small>← 上一章</small><strong>${previous.label}</strong></a>` : "<span></span>"}${next ? `<a class="next-page" href="#${next.id}"><small>下一章 →</small><strong>${next.label}</strong></a>` : "<span></span>"}</nav>`;
  panels.push(
    `<section class="doc-panel" data-section="${section.id}" ${index ? "hidden" : ""}><div class="document-layout"><div class="prose">${index === 0 ? "<!-- INTRO -->" : ""}${html}${pager}</div><aside class="on-this-page"><p>本页目录</p>${toc || `<a href="#${section.id}">${section.label}</a>`}<div class="aside-note">API 根地址<code>api.flystarai.com</code><a href="#images">图片编辑怎么调用？ ↗</a></div></aside></div></section>`,
  );
}
const groups = [
  { title: "开始接入", start: 0, end: 2 },
  { title: "模型与接口", start: 2, end: 9 },
  { title: "应用与集成", start: 9, end: 12 },
  { title: "排障与参考", start: 12, end: 14 },
];
const navigation = groups
  .map(
    (group) =>
      `<div class="nav-group"><p>${group.title}</p>${sections
        .slice(group.start, group.end)
        .map(
          (section) =>
            `<a class="nav-item" href="#${section.id}" data-nav="${section.id}"><span class="nav-marker"></span>${section.label}${section.id === "images" ? '<span class="nav-badge">EDIT</span>' : ""}</a>`,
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
  MARKDOWN_DOWNLOAD: `data:text/markdown;charset=utf-8;base64,${Buffer.from(source).toString("base64")}`,
  PANELS: panels
    .join("\n")
    .replace(
      "<!-- INTRO -->",
      `<details class="guide-introduction"><summary>阅读范围与模型约定</summary>${intro}</details>`,
    ),
  CLIPBOARD: clipboardSource,
  DATA: JSON.stringify({
    codeSamples,
    searchIndex,
    sections: sections.map(({ id, label, toc }) => ({ id, label, toc })),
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
  `Built ${fileURLToPath(outputPath)}: ${sections.length} sections, ${codeSamples.length} code samples, ${Math.round(Buffer.byteLength(output) / 1024)} KiB`,
);
