package main

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderIndexPageUsesConfiguredBrand(t *testing.T) {
	previousName, previousLogo := common.SystemName, common.Logo
	previousAddress := system_setting.ServerAddress
	t.Cleanup(func() {
		common.SystemName, common.Logo = previousName, previousLogo
		system_setting.ServerAddress = previousAddress
	})
	common.SystemName = `Acme <AI>`
	common.Logo = "/logo.png"
	system_setting.ServerAddress = "https://api.example.com/"

	page := []byte("<!--brand-meta--><title>New API</title><!--/brand-meta-->")
	rendered := string(renderIndexPage(page))

	require.Contains(t, rendered, `<meta property="og:site_name" content="Acme &lt;AI&gt;" />`)
	require.Contains(t, rendered, `<meta name="twitter:title" content="Acme &lt;AI&gt;" />`)
	assert.Contains(t, rendered, `<meta property="og:image" content="https://api.example.com/logo.png" />`)
	assert.NotContains(t, rendered, "New API")
}

func TestRenderIndexPageFallsBackToUpstreamShell(t *testing.T) {
	previousName := common.SystemName
	t.Cleanup(func() { common.SystemName = previousName })
	common.SystemName = "Acme"

	rendered := string(renderIndexPage([]byte(`<title>New API</title><meta name="title" content="New API" />`)))

	assert.Contains(t, rendered, "<title>Acme</title>")
	assert.Contains(t, rendered, `<meta name="title" content="Acme" />`)
	assert.False(t, strings.Contains(rendered, `<title>New API</title>`))
}
