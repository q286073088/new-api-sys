package middleware

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

type turnstileCheckResponse struct {
	Success bool `json:"success"`
}

func rejectTurnstile(c *gin.Context, reason string) {
	// Do not log the token, secret, upstream body, or raw transport errors.
	common.SysLog(fmt.Sprintf("Turnstile verification rejected: reason=%s path=%s ip=%s", reason, c.FullPath(), c.ClientIP()))
	c.AbortWithStatusJSON(http.StatusOK, gin.H{
		"success": false,
		"message": "Turnstile 校验失败，请刷新重试！",
	})
}

func TurnstileCheck() gin.HandlerFunc {
	client := &http.Client{
		Timeout: 10 * time.Second,
		// A redirect must not forward the secret and token to another endpoint.
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return func(c *gin.Context) {
		if !common.TurnstileCheckEnabled {
			c.Next()
			return
		}
		token := strings.TrimSpace(c.Query("turnstile"))
		if token == "" || len(token) > 2048 {
			rejectTurnstile(c, "invalid_token")
			return
		}
		if strings.TrimSpace(common.TurnstileSecretKey) == "" {
			rejectTurnstile(c, "missing_secret")
			return
		}
		// Siteverify is authoritative for expiry and single use, on every request.
		// Never cache a successful verification in the browser session or by IP.
		body := url.Values{
			"secret":   {common.TurnstileSecretKey},
			"response": {token},
			"remoteip": {c.ClientIP()},
		}.Encode()
		request, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost,
			"https://challenges.cloudflare.com/turnstile/v0/siteverify", strings.NewReader(body))
		if err != nil {
			rejectTurnstile(c, "request_failed")
			return
		}
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		response, err := client.Do(request)
		if err != nil {
			rejectTurnstile(c, "verification_unavailable")
			return
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			rejectTurnstile(c, "upstream_status")
			return
		}
		const maxResponseSize = 64 << 10
		data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseSize+1))
		if err != nil || len(data) > maxResponseSize {
			rejectTurnstile(c, "invalid_response")
			return
		}
		var result turnstileCheckResponse
		if err := common.Unmarshal(data, &result); err != nil {
			rejectTurnstile(c, "invalid_response")
			return
		}
		if !result.Success {
			rejectTurnstile(c, "challenge_failed")
			return
		}
		c.Next()
	}
}
