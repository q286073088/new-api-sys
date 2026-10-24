package common

import (
	"html"
	"strings"
	"time"
	"unicode"
)

// RenderEmailCodeBlock renders a verification code as a highlighted callout so
// codes stand out from the surrounding message body.
func RenderEmailCodeBlock(code string) string {
	return `<div style="margin:20px 0;padding:16px 20px;background:#f3f7fc;border-left:3px solid #123c68;border-radius:0 6px 6px 0;font-size:22px;line-height:1.4;font-weight:600;letter-spacing:.18em;color:#123c68;">` + html.EscapeString(code) + `</div>`
}

// RenderEmailHTML wraps an HTML fragment in the shared email layout so that
// verification codes, security notices, billing reminders and administrator
// messages share the same branding. The layout relies on tables and inline
// styles, which mainstream mail clients render consistently.
func RenderEmailHTML(subject, content string) string {
	trimmed := strings.TrimSpace(content)
	lowerContent := strings.ToLower(trimmed)
	if strings.HasPrefix(lowerContent, "<!doctype") || strings.HasPrefix(lowerContent, "<html") {
		return content
	}

	// Callers pass either an HTML fragment or (for notifications) plain text.
	bodyHTML := trimmed
	if !strings.Contains(trimmed, "</") && !strings.Contains(trimmed, "<br") {
		bodyHTML = "<p>" + strings.ReplaceAll(html.EscapeString(trimmed), "\n", "<br>") + "</p>"
	}

	name := strings.TrimSpace(SystemName)
	if name == "" {
		name = "New API"
	}

	OptionMapRWMutex.RLock()
	contactQQ := strings.TrimSpace(OptionMap["CustomerServiceQQ"])
	siteAddress := strings.TrimSpace(OptionMap["ServerAddress"])
	logoURL := strings.TrimSpace(OptionMap["Logo"])
	OptionMapRWMutex.RUnlock()
	if strings.ContainsAny(siteAddress, "\r\n") {
		siteAddress = ""
	}
	if strings.HasPrefix(logoURL, "/") && siteAddress != "" {
		logoURL = strings.TrimRight(siteAddress, "/") + logoURL
	}
	if logoURL != "" && !strings.HasPrefix(logoURL, "https://") && !strings.HasPrefix(logoURL, "http://") && !strings.HasPrefix(logoURL, "data:image/") {
		logoURL = ""
	}

	chinese := strings.ContainsFunc(subject+bodyHTML, func(r rune) bool {
		return unicode.Is(unicode.Han, r)
	})

	var footer strings.Builder
	footer.WriteString(`<div style="color:#123c68;font-size:13px;font-weight:600;">` + html.EscapeString(name) + `</div>`)
	footer.WriteString(`<div style="margin-top:2px;">` + time.Now().Format("2006-01-02") + `</div>`)
	if contactQQ != "" {
		if chinese {
			footer.WriteString(`<div style="margin-top:10px;">如需帮助，请联系客服 QQ：<strong style="color:#123c68;">` + html.EscapeString(contactQQ) + `</strong></div>`)
		} else {
			footer.WriteString(`<div style="margin-top:10px;">Need help? Contact our support team on QQ: <strong style="color:#123c68;">` + html.EscapeString(contactQQ) + `</strong></div>`)
		}
	}
	if siteAddress != "" {
		href := siteAddress
		if !strings.Contains(href, "://") {
			href = "https://" + href
		}
		label := "访问网站："
		if !chinese {
			label = "Website: "
		}
		footer.WriteString(`<div style="margin-top:4px;">` + label + `<a href="` + html.EscapeString(href) + `" style="color:#1d4f91;text-decoration:none;">` + html.EscapeString(siteAddress) + `</a></div>`)
	}
	if chinese {
		footer.WriteString(`<div style="margin-top:12px;color:#9ca3af;">此邮件由系统自动发送，请勿直接回复。</div>`)
	} else {
		footer.WriteString(`<div style="margin-top:12px;color:#9ca3af;">This message was sent automatically, please do not reply.</div>`)
	}

	langTag := "zh-CN"
	if !chinese {
		langTag = "en"
	}

	var page strings.Builder
	page.WriteString(`<!DOCTYPE html><html lang="` + langTag + `"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>`)
	page.WriteString(html.EscapeString(subject))
	page.WriteString(`</title></head><body style="margin:0;padding:24px 12px;background:#f4f6f9;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','Helvetica Neue',Arial,'PingFang SC','Microsoft YaHei',sans-serif;color:#1f2937;-webkit-text-size-adjust:100%;">`)
	page.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="border-collapse:collapse;"><tr><td align="center">`)
	page.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:600px;border-collapse:separate;background:#ffffff;border:1px solid #e5e9f0;border-radius:12px;">`)
	page.WriteString(`<tr><td style="background:#123c68;padding:26px 32px 24px;border-radius:12px 12px 0 0;">`)
	if logoURL != "" {
		page.WriteString(`<img src="` + html.EscapeString(logoURL) + `" alt="` + html.EscapeString(name) + `" height="28" style="display:block;height:28px;max-width:180px;border:0;outline:none;">`)
		page.WriteString(`<div style="margin-top:14px;font-size:11px;line-height:1.4;letter-spacing:.18em;text-transform:uppercase;color:#9fbde0;">`)
	} else {
		page.WriteString(`<div style="font-size:11px;line-height:1.4;letter-spacing:.18em;text-transform:uppercase;color:#9fbde0;">`)
	}
	page.WriteString(html.EscapeString(name))
	page.WriteString(`</div><div style="margin-top:10px;font-size:23px;line-height:1.35;font-weight:600;color:#ffffff;">`)
	page.WriteString(html.EscapeString(subject))
	page.WriteString(`</div></td></tr>`)
	page.WriteString(`<tr><td style="padding:28px 32px 30px;font-size:14px;line-height:1.8;color:#1f2937;">`)
	page.WriteString(bodyHTML)
	page.WriteString(`</td></tr>`)
	page.WriteString(`<tr><td style="padding:20px 32px 26px;border-top:1px solid #eef1f5;color:#6b7280;font-size:12px;line-height:1.9;">`)
	page.WriteString(footer.String())
	page.WriteString(`</td></tr></table></td></tr></table></body></html>`)
	return page.String()
}
