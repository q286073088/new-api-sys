package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setSEOConfigForTest(t *testing.T, systemName, serverAddress string) {
	t.Helper()
	common.OptionMapRWMutex.Lock()
	prevName := common.SystemName
	prevOpts := common.OptionMap
	common.SystemName = systemName
	common.OptionMap = map[string]string{
		"ServerAddress": serverAddress,
	}
	common.OptionMapRWMutex.Unlock()

	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.SystemName = prevName
		common.OptionMap = prevOpts
		common.OptionMapRWMutex.Unlock()
	})
}

func performSEORequest(t *testing.T, path string, handler gin.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET(path, handler)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = "gateway.example.com"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestGetRobotsTxtIncludesAIAndSearchBots(t *testing.T) {
	setSEOConfigForTest(t, "FLYSTAR", "https://api.flystarglobal.com/")

	w := performSEORequest(t, "/robots.txt", GetRobotsTxt)
	require.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, "User-agent: *")
	assert.Contains(t, body, "User-agent: OAI-SearchBot")
	assert.Contains(t, body, "User-agent: PerplexityBot")
	assert.Contains(t, body, "User-agent: ClaudeBot")
	assert.Contains(t, body, "Allow: /llms.txt")
	assert.Contains(t, body, "Disallow: /dashboard")
	assert.Contains(t, body, "Disallow: /api/")
	assert.Contains(t, body, "Sitemap: https://api.flystarglobal.com/sitemap.xml")
}

func TestGetSitemapXMLUsesConfiguredBaseURL(t *testing.T) {
	setSEOConfigForTest(t, "FLYSTAR", "https://api.flystarglobal.com")

	w := performSEORequest(t, "/sitemap.xml", GetSitemapXML)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "application/xml")
	body := w.Body.String()
	assert.Contains(t, body, "<loc>https://api.flystarglobal.com/</loc>")
	assert.Contains(t, body, "<loc>https://api.flystarglobal.com/pricing</loc>")
	assert.Contains(t, body, "<loc>https://api.flystarglobal.com/llms.txt</loc>")
}

func TestGetLLMsTxtFallsBackToRequestHost(t *testing.T) {
	setSEOConfigForTest(t, "FLYSTAR", "")

	w := performSEORequest(t, "/llms.txt", GetLLMsTxt)
	require.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, "# FLYSTAR")
	assert.Contains(t, body, "http://gateway.example.com/pricing")
	assert.Contains(t, body, "http://gateway.example.com/llms-full.txt")
}

func TestGetLLMsFullTxtIncludesIntegrationGuide(t *testing.T) {
	setSEOConfigForTest(t, "FLYSTAR", "https://api.flystarglobal.com")

	w := performSEORequest(t, "/llms-full.txt", GetLLMsFullTxt)
	require.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, "# FLYSTAR — Complete Technical Reference")
	assert.Contains(t, body, `base_url="https://api.flystarglobal.com/v1"`)
	assert.Contains(t, body, `export ANTHROPIC_BASE_URL="https://api.flystarglobal.com"`)
}
