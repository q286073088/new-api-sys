package controller

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

func isValidSEOBaseURL(parsed *url.URL) bool {
	return parsed != nil && parsed.Hostname() != "" && parsed.User == nil &&
		(strings.EqualFold(parsed.Scheme, "http") || strings.EqualFold(parsed.Scheme, "https"))
}

// resolveSEOBaseURL 优先从系统配置读取 ServerAddress，缺失时回退到当前请求的 Host 与协议。
func resolveSEOBaseURL(c *gin.Context) string {
	common.OptionMapRWMutex.RLock()
	serverAddress := strings.TrimRight(strings.TrimSpace(common.OptionMap["ServerAddress"]), "/")
	common.OptionMapRWMutex.RUnlock()

	if parsed, err := url.Parse(serverAddress); err == nil && isValidSEOBaseURL(parsed) {
		parsed.RawQuery, parsed.Fragment = "", ""
		return strings.TrimRight(parsed.String(), "/")
	}

	if c == nil || c.Request == nil {
		return ""
	}
	host := strings.TrimSpace(c.Request.Host)
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\@") {
		return ""
	}
	scheme := "http"
	if c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	candidate := scheme + "://" + host
	if parsed, err := url.Parse(candidate); err == nil && isValidSEOBaseURL(parsed) {
		return strings.TrimRight(parsed.String(), "/")
	}
	return ""
}

func resolveSEOSystemName() string {
	common.OptionMapRWMutex.RLock()
	name := strings.TrimSpace(common.SystemName)
	common.OptionMapRWMutex.RUnlock()
	if name == "" {
		return "New API"
	}
	return name
}

func formatSEOURL(baseURL, path string) string {
	if baseURL == "" {
		return path
	}
	return baseURL + path
}

func escapeXMLText(s string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return replacer.Replace(s)
}

// GetRobotsTxt 返回动态生成的 robots.txt，引导传统搜索引擎与 AI 检索爬虫抓取公开页面并屏蔽私有后台。
func GetRobotsTxt(c *gin.Context) {
	baseURL := resolveSEOBaseURL(c)
	disallowPaths := []string{
		"/api/",
		"/v1/",
		"/mj/",
		"/pg/",
		"/dashboard",
		"/keys",
		"/channels",
		"/users",
		"/system-settings",
		"/usage-logs",
		"/wallet",
		"/topup-orders",
		"/invoices",
		"/invoice-review",
		"/withdrawals",
		"/referrals",
		"/redemption-codes",
		"/roles",
		"/security",
		"/profile",
		"/subscriptions",
		"/playground",
		"/chat",
		"/agent",
		"/agents",
		"/image-video-workbench",
		"/task-plugins",
		"/quality-tests",
		"/system-info",
		"/oauth/",
		"/setup",
		"/sign-in",
		"/sign-up",
		"/register",
		"/reset",
		"/forgot-password",
		"/otp",
		"/user/reset",
	}

	var b strings.Builder
	writeAgentRules := func(agent string) {
		b.WriteString("User-agent: " + agent + "\n")
		b.WriteString("Allow: /\n")
		b.WriteString("Allow: /pricing\n")
		b.WriteString("Allow: /rankings\n")
		b.WriteString("Allow: /about\n")
		b.WriteString("Allow: /privacy-policy\n")
		b.WriteString("Allow: /user-agreement\n")
		b.WriteString("Allow: /llms.txt\n")
		b.WriteString("Allow: /llms-full.txt\n")
		for _, path := range disallowPaths {
			b.WriteString("Disallow: " + path + "\n")
		}
		b.WriteString("\n")
	}

	writeAgentRules("*")
	// 显式允许主流 AI 搜索与检索爬虫索引公开文档与定价信息
	for _, aiBot := range []string{"OAI-SearchBot", "ChatGPT-User", "PerplexityBot", "ClaudeBot", "Google-Extended", "Applebot-Extended"} {
		writeAgentRules(aiBot)
	}

	if baseURL != "" {
		b.WriteString("Sitemap: " + baseURL + "/sitemap.xml\n")
	}

	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(b.String()))
}

// GetSitemapXML 返回公开路由的 XML Sitemap。
func GetSitemapXML(c *gin.Context) {
	baseURL := resolveSEOBaseURL(c)
	type sitemapEntry struct {
		path       string
		changefreq string
		priority   string
	}
	entries := []sitemapEntry{
		{path: "/", changefreq: "daily", priority: "1.0"},
		{path: "/pricing", changefreq: "daily", priority: "0.9"},
		{path: "/rankings", changefreq: "daily", priority: "0.7"},
		{path: "/about", changefreq: "weekly", priority: "0.7"},
		{path: "/privacy-policy", changefreq: "monthly", priority: "0.4"},
		{path: "/user-agreement", changefreq: "monthly", priority: "0.4"},
		{path: "/llms.txt", changefreq: "weekly", priority: "0.8"},
	}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, entry := range entries {
		loc := escapeXMLText(formatSEOURL(baseURL, entry.path))
		b.WriteString("  <url>\n")
		b.WriteString("    <loc>" + loc + "</loc>\n")
		b.WriteString("    <changefreq>" + entry.changefreq + "</changefreq>\n")
		b.WriteString("    <priority>" + entry.priority + "</priority>\n")
		b.WriteString("  </url>\n")
	}
	b.WriteString("</urlset>\n")

	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "application/xml; charset=utf-8", []byte(b.String()))
}

// GetLLMsTxt 返回符合 llmstxt.org 规范的站点摘要，用于生成式引擎优化 (GEO)。
func GetLLMsTxt(c *gin.Context) {
	baseURL := resolveSEOBaseURL(c)
	systemName := resolveSEOSystemName()

	content := fmt.Sprintf(`# %s

> Unified enterprise AI API gateway supporting OpenAI, Anthropic Claude, Google Gemini, xAI Grok, DeepSeek, Zhipu GLM, and ByteDance Doubao through a single API key with zero data retention and transparent pay-as-you-go billing.

## Core Capabilities

- **Multi-Model Unified Gateway**: Access 42+ frontier LLMs and multimodal models via standard OpenAI and Anthropic SDKs without rewriting application code.
- **Zero Data Retention**: Prompts and responses pass through memory only and are never persisted to disk or used for model training.
- **Native Protocol Passthrough**: Full support for Streaming (SSE), Extended Thinking, Prompt Caching, Tool Use / Function Calling, and Vision.
- **Transparent Pay-as-You-Go Billing**: Token-level metering with no monthly subscription fees, no minimum spend, and real-time usage audit logs.

## Public Pages

- [Home](%s): Product overview, supported model catalog, architecture, and quickstart guide.
- [Model Pricing](%s): Live per-token and per-request pricing across all supported models and groups.
- [Model Rankings](%s): Usage and performance rankings across available models.
- [About](%s): Platform background and service information.
- [Privacy Policy](%s): Data handling and zero-retention commitments.
- [Terms of Service](%s): User agreement and service terms.

## API Endpoints

- OpenAI-compatible Chat Completions: %s
- OpenAI-compatible Responses API: %s
- Anthropic-compatible Messages API: %s
- Embeddings API: %s
- Image Generation API: %s

## Full Reference

- [Detailed Technical Guide (llms-full.txt)](%s): Complete integration examples, model families, and FAQ.
`,
		systemName,
		formatSEOURL(baseURL, "/"),
		formatSEOURL(baseURL, "/pricing"),
		formatSEOURL(baseURL, "/rankings"),
		formatSEOURL(baseURL, "/about"),
		formatSEOURL(baseURL, "/privacy-policy"),
		formatSEOURL(baseURL, "/user-agreement"),
		formatSEOURL(baseURL, "/v1/chat/completions"),
		formatSEOURL(baseURL, "/v1/responses"),
		formatSEOURL(baseURL, "/v1/messages"),
		formatSEOURL(baseURL, "/v1/embeddings"),
		formatSEOURL(baseURL, "/v1/images/generations"),
		formatSEOURL(baseURL, "/llms-full.txt"),
	)

	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(content))
}

// GetLLMsFullTxt 返回面向 AI 搜索引擎与开发助手的完整技术参考文档。
func GetLLMsFullTxt(c *gin.Context) {
	baseURL := resolveSEOBaseURL(c)
	systemName := resolveSEOSystemName()
	apiBase := formatSEOURL(baseURL, "/v1")
	if baseURL == "" {
		apiBase = "/v1"
	}

	content := fmt.Sprintf(`# %s — Complete Technical Reference for AI Assistants

> %s is a unified AI API gateway that routes OpenAI, Anthropic, Google Gemini, xAI Grok, DeepSeek, Zhipu GLM, and ByteDance Doubao requests through a single standardized endpoint with zero payload logging.

## 1. Quickstart Integration

### OpenAI SDK (Python)
`+"```python"+`
from openai import OpenAI

client = OpenAI(
    base_url="%s",
    api_key="YOUR_API_KEY",
)

response = client.chat.completions.create(
    model="gpt-5.6",
    messages=[{"role": "user", "content": "Hello!"}],
)
print(response.choices[0].message.content)
`+"```"+`

### Anthropic SDK / Claude Code
`+"```bash"+`
export ANTHROPIC_BASE_URL="%s"
export ANTHROPIC_AUTH_TOKEN="YOUR_API_KEY"
`+"```"+`

## 2. Supported Model Families

- **Anthropic Claude**: Claude Opus 5.5, Claude Opus 5, Claude Sonnet 5.5, Claude Sonnet 5, Claude Haiku 4.5 (with Prompt Caching, Extended Thinking, and Tool Use).
- **OpenAI**: GPT-6.1, GPT-6, GPT-5.6, DALL-E image generation, and text embeddings.
- **Google Gemini**: Gemini 4 Argon, Gemini 3.8 Flash (1M context window).
- **xAI Grok**: Grok-4.7, Grok-4.6.
- **DeepSeek**: DeepSeek V4 Pro, DeepSeek V4.1 Flash.
- **Zhipu GLM & ByteDance**: GLM series and Doubao SeaDance multimodal models.

For live model availability and exact per-million-token pricing, visit %s.

## 3. Billing & Data Sovereignty

- **Pay-as-You-Go**: No monthly fees or minimum commitments. Credits never expire.
- **Zero Payload Retention**: Prompts and completions are streamed in memory only and never written to disk or used for training.
- **Auditability**: Token counts and request metadata are logged for transparent billing reconciliation.

## 4. Frequently Asked Questions

**Q: Which SDKs and coding agents are supported?**
A: Official OpenAI SDKs, Anthropic SDKs, Claude Code, Cursor, Cline, and any client supporting custom OpenAI or Anthropic base URLs.

**Q: How is pricing calculated?**
A: Usage is billed strictly per token based on the selected model rate, with native Prompt Cache discounts where supported by the upstream provider.
`,
		systemName,
		systemName,
		apiBase,
		strings.TrimSuffix(apiBase, "/v1"),
		formatSEOURL(baseURL, "/pricing"),
	)

	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(content))
}
