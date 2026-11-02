package main

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setBrandForTest(t *testing.T, name, logo, about, serverAddress string) {
	t.Helper()
	common.OptionMapRWMutex.Lock()
	previousName, previousLogo := common.SystemName, common.Logo
	previousOptions := common.OptionMap
	common.SystemName, common.Logo = name, logo
	common.OptionMap = map[string]string{"About": about, "ServerAddress": serverAddress}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.SystemName, common.Logo = previousName, previousLogo
		common.OptionMap = previousOptions
		common.OptionMapRWMutex.Unlock()
	})
}

func TestRenderIndexPageUsesConfiguredBrand(t *testing.T) {
	setBrandForTest(t, `Acme <AI>`, "/logo.png", "Acme gateway for teams", "https://api.example.com/")

	page := []byte("<!--brand-meta--><title>New API</title><!--/brand-meta-->")
	rendered := string(renderIndexPage(page))

	require.Contains(t, rendered, `<meta property="og:site_name" content="Acme &lt;AI&gt;" />`)
	require.Contains(t, rendered, `<meta name="twitter:title" content="Acme &lt;AI&gt;" />`)
	assert.Contains(t, rendered, `<meta name="description" content="Acme gateway for teams" />`)
	assert.Contains(t, rendered, `<meta property="og:url" content="https://api.example.com/" />`)
	assert.Contains(t, rendered, `<meta property="og:image" content="https://api.example.com/logo.png" />`)
	assert.NotContains(t, rendered, "New API")
}

func TestRenderIndexPageFallsBackToUpstreamShell(t *testing.T) {
	setBrandForTest(t, "Acme", "", "", "")

	rendered := string(renderIndexPage([]byte(`<title>New API</title><meta name="title" content="New API" />`)))

	assert.Contains(t, rendered, "<title>Acme</title>")
	assert.Contains(t, rendered, `<meta name="title" content="Acme" />`)
	assert.False(t, strings.Contains(rendered, `<title>New API</title>`))
}

func TestRenderIndexPageSkipsHtmlAboutAndFallsBackToBrandDescription(t *testing.T) {
	setBrandForTest(t, "Acme", "", "<p>About Acme</p>", "")

	rendered := string(renderIndexPage([]byte("<!--brand-meta--><!--/brand-meta-->")))

	assert.Contains(t, rendered, `content="Acme — Unified AI API gateway and admin dashboard."`)
	assert.NotContains(t, rendered, "About Acme")
}

func TestRenderIndexPageUsesFallbackWhenSystemNameIsEmpty(t *testing.T) {
	setBrandForTest(t, "  ", "", "", "")

	rendered := string(renderIndexPage([]byte("<!--brand-meta--><!--/brand-meta-->")))

	assert.Contains(t, rendered, "<title>New API</title>")
}

func TestRenderIndexPageOmitsPreviewURLsWithoutAbsoluteServerAddress(t *testing.T) {
	for name, address := range map[string]string{"unset": "", "bare host": "example.com"} {
		t.Run(name, func(t *testing.T) {
			setBrandForTest(t, "Acme", "/logo.png", "", address)

			rendered := string(renderIndexPage([]byte("<!--brand-meta--><!--/brand-meta-->")))

			assert.NotContains(t, rendered, "og:url")
			assert.NotContains(t, rendered, "og:image")
		})
	}
}
