package middleware

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type turnstileTransportFunc func(*http.Request) (*http.Response, error)

func (f turnstileTransportFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestTurnstileCheckFailsClosed(t *testing.T) {
	oldEnabled, oldSecret, oldTransport := common.TurnstileCheckEnabled, common.TurnstileSecretKey, http.DefaultTransport
	oldWriter, oldErrorWriter := gin.DefaultWriter, gin.DefaultErrorWriter
	t.Cleanup(func() {
		common.TurnstileCheckEnabled, common.TurnstileSecretKey, http.DefaultTransport = oldEnabled, oldSecret, oldTransport
		gin.DefaultWriter, gin.DefaultErrorWriter = oldWriter, oldErrorWriter
	})
	for _, tc := range []struct {
		name, token, secret, response       string
		enabled, allowed, cancel, readError bool
		status                              int
		upstreamError                       error
		wantCalls                           int
	}{
		{name: "disabled", allowed: true},
		{name: "missing token", enabled: true, secret: "server-secret"},
		{name: "whitespace token", enabled: true, token: "  ", secret: "server-secret"},
		{name: "oversized token", enabled: true, token: strings.Repeat("t", 2049), secret: "server-secret"},
		{name: "missing secret", enabled: true, token: "client-token"},
		{name: "valid", enabled: true, token: "client-token", secret: "server-secret", response: `{"success":true}`, status: 200, allowed: true, wantCalls: 1},
		{name: "challenge failed", enabled: true, token: "client-token", secret: "server-secret", response: `{"success":false}`, status: 200, wantCalls: 1},
		{name: "expired", enabled: true, token: "client-token", secret: "server-secret", response: `{"success":false,"error-codes":["timeout-or-duplicate"]}`, status: 200, wantCalls: 1},
		{name: "invalid json", enabled: true, token: "client-token", secret: "server-secret", response: "invalid", status: 200, wantCalls: 1},
		{name: "missing success", enabled: true, token: "client-token", secret: "server-secret", response: `{}`, status: 200, wantCalls: 1},
		{name: "trailing garbage", enabled: true, token: "client-token", secret: "server-secret", response: `{"success":true}garbage`, status: 200, wantCalls: 1},
		{name: "oversized response", enabled: true, token: "client-token", secret: "server-secret", response: `{"success":true,"padding":"` + strings.Repeat("x", 64<<10) + `"}`, status: 200, wantCalls: 1},
		{name: "upstream unavailable", enabled: true, token: "client-token", secret: "server-secret", response: `{"success":true}`, status: 503, wantCalls: 1},
		{name: "redirect", enabled: true, token: "client-token", secret: "server-secret", response: `{"success":true}`, status: 307, wantCalls: 1},
		{name: "transport failure", enabled: true, token: "client-token", secret: "server-secret", upstreamError: errors.New("private client-token server-secret"), wantCalls: 1},
		{name: "body read failure", enabled: true, token: "client-token", secret: "server-secret", readError: true, status: 200, wantCalls: 1},
		{name: "timeout", enabled: true, token: "client-token", secret: "server-secret", upstreamError: context.DeadlineExceeded, wantCalls: 1},
		{name: "request canceled", enabled: true, token: "client-token", secret: "server-secret", cancel: true, wantCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			gin.DefaultWriter, gin.DefaultErrorWriter = &logs, &logs
			common.TurnstileCheckEnabled, common.TurnstileSecretKey = tc.enabled, tc.secret
			calls := 0
			http.DefaultTransport = turnstileTransportFunc(func(request *http.Request) (*http.Response, error) {
				calls++
				assert.Equal(t, "https://challenges.cloudflare.com/turnstile/v0/siteverify", request.URL.String())
				assert.Equal(t, http.MethodPost, request.Method)
				require.NoError(t, request.ParseForm())
				assert.Equal(t, tc.token, request.PostForm.Get("response"))
				assert.Equal(t, tc.secret, request.PostForm.Get("secret"))
				assert.Equal(t, "198.51.100.7", request.PostForm.Get("remoteip"))
				deadline, ok := request.Context().Deadline()
				require.True(t, ok, "external verification must have a bounded deadline")
				assert.LessOrEqual(t, time.Until(deadline), 10*time.Second)
				if tc.cancel {
					require.ErrorIs(t, request.Context().Err(), context.Canceled)
					return nil, request.Context().Err()
				}
				if tc.upstreamError != nil {
					return nil, tc.upstreamError
				}
				var responseBody io.Reader = strings.NewReader(tc.response)
				if tc.readError {
					responseBody = iotest.ErrReader(errors.New("private client-token server-secret"))
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://untrusted.invalid/"}}, Body: io.NopCloser(responseBody), Request: request}, nil
			})
			router := gin.New()
			require.NoError(t, router.SetTrustedProxies(nil))
			downstreamCalled := false
			router.POST("/api/user/register", TurnstileCheck(), func(c *gin.Context) {
				downstreamCalled = true
				c.JSON(http.StatusOK, gin.H{"success": true})
			})
			request := httptest.NewRequest(http.MethodPost, "/api/user/register?turnstile="+url.QueryEscape(tc.token), nil)
			request.RemoteAddr = "198.51.100.7:12345"
			if tc.cancel {
				ctx, cancel := context.WithCancel(request.Context())
				cancel()
				request = request.WithContext(ctx)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			assert.Equal(t, tc.wantCalls, calls)
			assert.Equal(t, tc.allowed, downstreamCalled)
			var result struct {
				Success bool `json:"success"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &result))
			assert.Equal(t, tc.allowed, result.Success)
			assert.NotContains(t, recorder.Body.String(), "client-token")
			assert.NotContains(t, recorder.Body.String(), "server-secret")
			assert.NotContains(t, recorder.Body.String(), "private")
			assert.NotContains(t, logs.String(), "client-token")
			assert.NotContains(t, logs.String(), "server-secret")
			assert.NotContains(t, logs.String(), "private")
		})
	}
}

func TestTurnstileRevalidatesEveryRequest(t *testing.T) {
	oldEnabled, oldSecret, oldTransport := common.TurnstileCheckEnabled, common.TurnstileSecretKey, http.DefaultTransport
	common.TurnstileCheckEnabled, common.TurnstileSecretKey = true, "server-secret"
	t.Cleanup(func() {
		common.TurnstileCheckEnabled, common.TurnstileSecretKey, http.DefaultTransport = oldEnabled, oldSecret, oldTransport
	})
	seen := make(map[string]bool)
	calls := 0
	http.DefaultTransport = turnstileTransportFunc(func(request *http.Request) (*http.Response, error) {
		calls++
		require.NoError(t, request.ParseForm())
		token := request.PostForm.Get("response")
		response := `{"success":true}`
		if seen[token] {
			response = `{"success":false,"error-codes":["timeout-or-duplicate"]}`
		}
		seen[token] = true
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(response)), Header: make(http.Header), Request: request}, nil
	})
	router := gin.New()
	router.POST("/api/user/register", TurnstileCheck(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"success": true})
	})
	for _, tc := range []struct {
		token   string
		success bool
	}{
		{"first-token", true}, {"first-token", false}, {"", false}, {"fresh-token", true},
	} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/user/register?turnstile="+tc.token, nil))
		var response struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		assert.Equal(t, tc.success, response.Success)
	}
	assert.Equal(t, 3, calls, "a prior successful request must not bypass Siteverify")
}

func TestTurnstileTokenIsNotLogged(t *testing.T) {
	oldWriter := gin.DefaultWriter
	var output bytes.Buffer
	gin.DefaultWriter = &output
	t.Cleanup(func() { gin.DefaultWriter = oldWriter })
	router := gin.New()
	SetUpLogger(router)
	router.POST("/api/user/register", func(c *gin.Context) {
		assert.Equal(t, "usable-challenge-token", c.Query("turnstile"))
		c.Status(http.StatusNoContent)
	})
	for _, key := range []string{"turnstile", "%74urnstile"} {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/user/register?"+key+"=usable-challenge-token&keep=ok", nil))
	}
	assert.NotContains(t, output.String(), "usable-challenge-token")
	assert.Contains(t, output.String(), "/api/user/register")
}
