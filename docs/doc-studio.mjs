// 启动命令: node docs/doc-studio.mjs
// 本地文档可视化编辑台后端：提供文档章节读写、Markdown 实时预览、触发构建及腾讯云 COS 直传能力。
import http from "node:http";
import crypto from "node:crypto";
import path from "node:path";
import { readFile, writeFile, mkdir, stat } from "node:fs/promises";
import { spawn } from "node:child_process";
import { fileURLToPath, pathToFileURL } from "node:url";
import { createRequire } from "node:module";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const DOCS_DIR = __dirname;
const EDITOR_DIR = path.join(DOCS_DIR, "editor");
const DOC_PATH = path.join(DOCS_DIR, "model-api-guide.zh-CN.md");
const HTML_PATH = path.join(DOCS_DIR, "model-api-guide.html");
const COS_CONFIG_PATH = path.join(DOCS_DIR, ".cos-config.json");
const LOCAL_SCREENSHOTS_DIR = path.join(DOCS_DIR, "screenshots");

const PORT = Number(process.env.DOC_STUDIO_PORT || 4173);

// 复用 web/node_modules 中的 marked 进行轻量服务端预览渲染
const require = createRequire(path.join(DOCS_DIR, "../web/package.json"));
const { Marked } = await import(pathToFileURL(require.resolve("marked")).href);
const marked = new Marked({ gfm: true, breaks: false });

const MIME_TYPES = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".js": "application/javascript; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".png": "image/png",
  ".jpg": "image/jpeg",
  ".jpeg": "image/jpeg",
  ".webp": "image/webp",
  ".gif": "image/gif",
  ".svg": "image/svg+xml",
};

/**
 * 读取 JSON 请求体
 */
async function readJsonBody(req, maxBytes = 25 * 1024 * 1024) {
  const chunks = [];
  let total = 0;
  for await (const chunk of req) {
    total += chunk.length;
    if (total > maxBytes) {
      throw new Error("请求体过大，单次上传限制 25MB");
    }
    chunks.push(chunk);
  }
  const text = Buffer.concat(chunks).toString("utf8");
  return text ? JSON.parse(text) : {};
}

function sendJson(res, status, data) {
  const body = JSON.stringify(data);
  res.writeHead(status, {
    "Content-Type": "application/json; charset=utf-8",
    "Cache-Control": "no-store",
  });
  res.end(body);
}

/**
 * 将完整 Markdown 按 <!-- guide --> / <!-- apps --> / <!-- docs --> 及 ## 标题拆分为可独立编辑的章节
 */
function parseDocumentSections(raw) {
  const markers = [
    { key: "intro", label: "前言与约定", marker: null },
    { key: "guide", label: "使用指南", marker: "<!-- guide -->" },
    { key: "apps", label: "AI 应用", marker: "<!-- apps -->" },
    { key: "docs", label: "API 文档", marker: "<!-- docs -->" },
  ];

  const guideIdx = raw.indexOf("<!-- guide -->");
  const appsIdx = raw.indexOf("<!-- apps -->");
  const docsIdx = raw.indexOf("<!-- docs -->");

  if (guideIdx === -1 || appsIdx === -1 || docsIdx === -1) {
    return {
      mode: "single",
      sections: [
        {
          id: "full",
          group: "docs",
          groupLabel: "完整文档",
          title: "model-api-guide.zh-CN.md",
          content: raw,
        },
      ],
    };
  }

  const blocks = [
    { group: "intro", groupLabel: "前言与约定", text: raw.slice(0, guideIdx) },
    {
      group: "guide",
      groupLabel: "使用指南",
      text: raw.slice(guideIdx + "<!-- guide -->".length, appsIdx),
    },
    {
      group: "apps",
      groupLabel: "AI 应用",
      text: raw.slice(appsIdx + "<!-- apps -->".length, docsIdx),
    },
    {
      group: "docs",
      groupLabel: "API 文档",
      text: raw.slice(docsIdx + "<!-- docs -->".length),
    },
  ];

  const sections = [];
  let indexCounter = 0;

  for (const block of blocks) {
    if (block.group === "intro") {
      sections.push({
        id: "intro-0",
        group: "intro",
        groupLabel: "前言与约定",
        title: "文档前言与模型约定",
        content: block.text.trim(),
      });
      continue;
    }

    // 按行扫描二级标题（## ），避开代码块内的 ##
    const lines = block.text.split(/\r?\n/);
    let inFence = false;
    let currentTitle = null;
    let currentLines = [];
    let preambleLines = [];

    const flush = () => {
      if (currentTitle !== null) {
        sections.push({
          id: `${block.group}-${indexCounter++}`,
          group: block.group,
          groupLabel: block.groupLabel,
          title: currentTitle,
          content: currentLines.join("\n").trim(),
        });
      }
    };

    for (const line of lines) {
      if (/^```/.test(line.trim())) {
        inFence = !inFence;
      }
      if (!inFence && /^##\s+(.+)$/.test(line)) {
        flush();
        currentTitle = line.replace(/^##\s+/, "").trim();
        currentLines = [line];
      } else if (currentTitle === null) {
        preambleLines.push(line);
      } else {
        currentLines.push(line);
      }
    }
    flush();

    // 若该大块存在前置说明（例如 apps 块开头的分类引导），也保留为独立节点
    const preamble = preambleLines.join("\n").trim();
    if (preamble) {
      sections.unshift({
        id: `${block.group}-preamble`,
        group: block.group,
        groupLabel: block.groupLabel,
        title: `${block.groupLabel} · 导语`,
        content: preamble,
      });
    }
  }

  return { mode: "split", sections };
}

/**
 * 将编辑后的章节列表重新拼装回完整的 model-api-guide.zh-CN.md
 */
function assembleDocumentSections(sections) {
  const byGroup = { intro: [], guide: [], apps: [], docs: [] };
  for (const sec of sections) {
    if (byGroup[sec.group]) {
      byGroup[sec.group].push(sec.content.trim());
    }
  }

  const parts = [];
  if (byGroup.intro.length) {
    parts.push(byGroup.intro.join("\n\n"));
  }
  parts.push("<!-- guide -->\n\n" + byGroup.guide.join("\n\n"));
  parts.push("<!-- apps -->\n\n" + byGroup.apps.join("\n\n"));
  parts.push("<!-- docs -->\n\n" + byGroup.docs.join("\n\n"));

  return parts.join("\n\n") + "\n";
}

/**
 * 扫描全文中所有图片引用，特别标记尚未替换的 screenshots/ 占位符
 */
function scanImages(raw) {
  const regex = /!\[([^\]]*)\]\(([^)\s]+)(?:\s+"([^"]*)")?\)/g;
  const items = [];
  let match;
  while ((match = regex.exec(raw)) !== null) {
    const [, alt, url] = match;
    items.push({
      alt: alt || "未命名图片",
      url,
      isPlaceholder: url.startsWith("screenshots/"),
      index: match.index,
    });
  }
  return items;
}

/**
 * 读取/脱敏 COS 配置
 */
async function loadCosConfig() {
  try {
    const text = await readFile(COS_CONFIG_PATH, "utf8");
    return JSON.parse(text);
  } catch {
    return {
      secretId: "",
      secretKey: "",
      bucket: "",
      region: "ap-guangzhou",
      prefix: "docs/screenshots/",
      customDomain: "",
    };
  }
}

/**
 * 腾讯云 COS V5 签名计算（仅签 host 头，简单可靠）
 */
function buildCosAuthorization({ secretId, secretKey, method, pathname, host }) {
  const now = Math.floor(Date.now() / 1000);
  const signTime = `${now - 60};${now + 600}`;
  const signKey = crypto.createHmac("sha1", secretKey).update(signTime).digest("hex");

  const cleanPath = pathname.startsWith("/") ? pathname : `/${pathname}`;
  const httpString = `${method.toLowerCase()}\n${cleanPath}\n\nhost=${host.toLowerCase()}\n`;
  const httpStringSha1 = crypto.createHash("sha1").update(httpString).digest("hex");
  const stringToSign = `sha1\n${signTime}\n${httpStringSha1}\n`;
  const signature = crypto.createHmac("sha1", signKey).update(stringToSign).digest("hex");

  return [
    "q-sign-algorithm=sha1",
    `q-ak=${secretId}`,
    `q-sign-time=${signTime}`,
    `q-key-time=${signTime}`,
    "q-header-list=host",
    "q-url-param-list=",
    `q-signature=${signature}`,
  ].join("&");
}

/**
 * 上传二进制 Buffer 到腾讯云 COS
 */
async function uploadBufferToCos(buffer, objectKey, contentType, config) {
  const { secretId, secretKey, bucket, region, customDomain } = config;
  if (!secretId || !secretKey || !bucket || !region) {
    throw new Error("腾讯云 COS 配置不完整，请先在右上角「COS 设置」中填写密钥与存储桶信息");
  }

  const normalizedKey = objectKey.replace(/^\/+/, "");
  const host = `${bucket}.cos.${region}.myqcloud.com`;
  const pathname = `/${normalizedKey}`;
  const authorization = buildCosAuthorization({
    secretId,
    secretKey,
    method: "PUT",
    pathname,
    host,
  });

  const targetUrl = `https://${host}${pathname}`;
  const response = await fetch(targetUrl, {
    method: "PUT",
    headers: {
      Host: host,
      "Content-Type": contentType || "image/png",
      "Content-Length": String(buffer.length),
      Authorization: authorization,
    },
    body: buffer,
  });

  if (!response.ok) {
    const errText = await response.text();
    throw new Error(`腾讯云 COS 上传失败 (${response.status}): ${errText.slice(0, 300)}`);
  }

  const baseDomain = customDomain ? customDomain.replace(/\/+$/, "") : `https://${host}`;
  return `${baseDomain}/${normalizedKey}`;
}

/**
 * 执行构建脚本 build-model-api-guide.mjs
 */
function runBuildScript() {
  return new Promise((resolve) => {
    const started = Date.now();
    const child = spawn(process.execPath, [path.join(DOCS_DIR, "build-model-api-guide.mjs")], {
      cwd: path.join(DOCS_DIR, ".."),
      stdio: ["ignore", "pipe", "pipe"],
    });
    let stdout = "";
    let stderr = "";
    child.stdout.on("data", (d) => (stdout += d.toString()));
    child.stderr.on("data", (d) => (stderr += d.toString()));
    child.on("close", (code) => {
      resolve({
        ok: code === 0,
        code,
        durationMs: Date.now() - started,
        stdout: stdout.trim(),
        stderr: stderr.trim(),
      });
    });
  });
}

const server = http.createServer(async (req, res) => {
  try {
    const urlObj = new URL(req.url, `http://127.0.0.1:${PORT}`);
    const pathname = urlObj.pathname;

    // 1. 获取文档拆分章节与占位图统计
    if (req.method === "GET" && pathname === "/api/doc") {
      const raw = await readFile(DOC_PATH, "utf8");
      const parsed = parseDocumentSections(raw);
      const images = scanImages(raw);
      const cosConfig = await loadCosConfig();
      const cosConfigured = Boolean(
        cosConfig.secretId && cosConfig.secretKey && cosConfig.bucket && cosConfig.region,
      );
      return sendJson(res, 200, {
        mode: parsed.mode,
        sections: parsed.sections,
        raw,
        images,
        cosConfigured,
      });
    }

    // 2. 渲染 Markdown 预览
    if (req.method === "POST" && pathname === "/api/preview") {
      const { markdown } = await readJsonBody(req);
      const html = await marked.parse(markdown || "");
      return sendJson(res, 200, { html });
    }

    // 3. 保存文档（支持按章节拼装或全文保存）并可选触发 HTML 构建
    if (req.method === "POST" && pathname === "/api/save") {
      const body = await readJsonBody(req);
      let nextRaw = "";
      if (typeof body.raw === "string") {
        nextRaw = body.raw;
      } else if (Array.isArray(body.sections)) {
        nextRaw = assembleDocumentSections(body.sections);
      } else {
        return sendJson(res, 400, { error: "缺少有效的文档内容" });
      }

      await writeFile(DOC_PATH, nextRaw, "utf8");
      const buildResult = body.build ? await runBuildScript() : null;
      const images = scanImages(nextRaw);
      return sendJson(res, 200, {
        ok: true,
        bytes: Buffer.byteLength(nextRaw, "utf8"),
        images,
        buildResult,
      });
    }

    // 4. 单独触发构建
    if (req.method === "POST" && pathname === "/api/build") {
      const buildResult = await runBuildScript();
      return sendJson(res, buildResult.ok ? 200 : 500, buildResult);
    }

    // 5. 获取/保存 COS 配置（返回时隐藏 secretKey 明文）
    if (req.method === "GET" && pathname === "/api/cos-config") {
      const cfg = await loadCosConfig();
      return sendJson(res, 200, {
        secretId: cfg.secretId || "",
        hasSecretKey: Boolean(cfg.secretKey),
        bucket: cfg.bucket || "",
        region: cfg.region || "ap-guangzhou",
        prefix: cfg.prefix ?? "docs/screenshots/",
        customDomain: cfg.customDomain || "",
      });
    }

    if (req.method === "POST" && pathname === "/api/cos-config") {
      const body = await readJsonBody(req);
      const oldCfg = await loadCosConfig();
      const nextCfg = {
        secretId: (body.secretId ?? oldCfg.secretId).trim(),
        secretKey: body.secretKey ? body.secretKey.trim() : oldCfg.secretKey,
        bucket: (body.bucket ?? oldCfg.bucket).trim(),
        region: (body.region ?? oldCfg.region ?? "ap-guangzhou").trim(),
        prefix: (body.prefix ?? oldCfg.prefix ?? "docs/screenshots/").trim(),
        customDomain: (body.customDomain ?? oldCfg.customDomain ?? "").trim(),
      };
      await writeFile(COS_CONFIG_PATH, JSON.stringify(nextCfg, null, 2), "utf8");
      return sendJson(res, 200, {
        ok: true,
        cosConfigured: Boolean(
          nextCfg.secretId && nextCfg.secretKey && nextCfg.bucket && nextCfg.region,
        ),
      });
    }

    // 6. 上传图片（支持直传腾讯云 COS 或本地暂存到 docs/screenshots/）
    if (req.method === "POST" && pathname === "/api/upload-image") {
      const { dataUrl, fileName, target = "cos", customKey } = await readJsonBody(req);
      if (!dataUrl || typeof dataUrl !== "string") {
        return sendJson(res, 400, { error: "缺少图片数据" });
      }
      const match = /^data:(image\/[a-zA-Z0-9+.-]+);base64,(.+)$/.exec(dataUrl);
      if (!match) {
        return sendJson(res, 400, { error: "图片格式无效，需为 Base64 DataURL" });
      }
      const contentType = match[1];
      const buffer = Buffer.from(match[2], "base64");
      const ext = contentType.split("/")[1]?.replace("jpeg", "jpg") || "png";
      const safeName = (fileName || `img-${Date.now()}.${ext}`)
        .replace(/[^a-zA-Z0-9._-]/g, "-")
        .replace(/-+/g, "-");

      if (target === "local") {
        await mkdir(LOCAL_SCREENSHOTS_DIR, { recursive: true });
        const localFile = customKey ? path.basename(customKey) : safeName;
        await writeFile(path.join(LOCAL_SCREENSHOTS_DIR, localFile), buffer);
        return sendJson(res, 200, {
          ok: true,
          url: `screenshots/${localFile}`,
          target: "local",
        });
      }

      const cosConfig = await loadCosConfig();
      const prefix = (cosConfig.prefix || "docs/screenshots/").replace(/^\/+|\/+$/g, "");
      const objectKey = customKey
        ? `${prefix ? prefix + "/" : ""}${customKey.replace(/^screenshots\//, "")}`
        : `${prefix ? prefix + "/" : ""}${Date.now()}-${safeName}`;

      const url = await uploadBufferToCos(buffer, objectKey, contentType, cosConfig);
      return sendJson(res, 200, { ok: true, url, target: "cos", objectKey });
    }

    // 7. 成品 HTML 预览
    if (req.method === "GET" && pathname === "/built-guide") {
      try {
        await stat(HTML_PATH);
        const html = await readFile(HTML_PATH, "utf8");
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
        return res.end(html);
      } catch {
        res.writeHead(404, { "Content-Type": "text/plain; charset=utf-8" });
        return res.end("尚未找到 model-api-guide.html，请先点击保存并编译。");
      }
    }

    // 8. 本地截图静态文件访问（用于本地暂存模式预览）
    if (req.method === "GET" && pathname.startsWith("/screenshots/")) {
      const rel = pathname.replace("/screenshots/", "");
      const targetPath = path.join(LOCAL_SCREENSHOTS_DIR, path.basename(rel));
      try {
        const data = await readFile(targetPath);
        const ext = path.extname(targetPath).toLowerCase();
        res.writeHead(200, { "Content-Type": MIME_TYPES[ext] || "application/octet-stream" });
        return res.end(data);
      } catch {
        res.writeHead(404);
        return res.end("Not Found");
      }
    }

    // 9. 托管编辑台静态资源
    const safeRel = pathname === "/" ? "index.html" : pathname.replace(/^\/+/, "");
    const filePath = path.join(EDITOR_DIR, safeRel);
    if (!filePath.startsWith(EDITOR_DIR)) {
      res.writeHead(403);
      return res.end("Forbidden");
    }
    try {
      const data = await readFile(filePath);
      const ext = path.extname(filePath).toLowerCase();
      res.writeHead(200, { "Content-Type": MIME_TYPES[ext] || "application/octet-stream" });
      return res.end(data);
    } catch {
      res.writeHead(404);
      return res.end("Not Found");
    }
  } catch (err) {
    console.error("[doc-studio error]", err);
    return sendJson(res, 500, { error: err?.message || String(err) });
  }
});

server.listen(PORT, "127.0.0.1", () => {
  const url = `http://127.0.0.1:${PORT}`;
  console.log(`\n[Doc Studio] 文档可视化编辑台已启动: ${url}`);
  console.log(`[Doc Studio] 编辑目标: ${DOC_PATH}\n`);
  if (process.platform === "win32" && !process.env.NO_OPEN) {
    spawn("cmd", ["/c", "start", "", url], { detached: true, stdio: "ignore" }).unref();
  }
});
