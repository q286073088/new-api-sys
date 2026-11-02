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
	assert.Contains(t, rendered, `<meta name="description" content="`+defaultBrandDescription+`" />`)
	assert.Contains(t, rendered, `<meta property="og:description" content="`+defaultBrandDescription+`" />`)
	assert.Contains(t, rendered, `<meta name="twitter:description" content="`+defaultBrandDescription+`" />`)
	assert.Contains(t, rendered, `<meta property="og:url" content="https://api.example.com/" />`)
	assert.Contains(t, rendered, `<meta property="og:image" content="https://api.example.com/logo.png" />`)
	assert.NotContains(t, rendered, "Acme gateway for teams")
	assert.NotContains(t, rendered, "New API")
}

func TestRenderIndexPageFallsBackToUpstreamShell(t *testing.T) {
	setBrandForTest(t, "Acme", "", "", "")

	rendered := string(renderIndexPage([]byte(`<title>New API</title><meta name="title" content="New API" />`)))

	assert.Contains(t, rendered, "<title>Acme</title>")
	assert.Contains(t, rendered, `<meta name="title" content="Acme" />`)
	assert.False(t, strings.Contains(rendered, `<title>New API</title>`))
}

func TestRenderIndexPageUsesDefaultDescriptionInsteadOfAbout(t *testing.T) {
	setBrandForTest(t, "Acme", "", "<p>About Acme</p>", "")

	rendered := string(renderIndexPage([]byte("<!--brand-meta--><!--/brand-meta-->")))

	assert.Contains(t, rendered, `content="`+defaultBrandDescription+`"`)
	assert.NotContains(t, rendered, "About Acme")
}

func TestRenderIndexPageAddsCompleteMetadataToLegacyShell(t *testing.T) {
	setBrandForTest(t, "Acme", "/logo.png", "", "https://api.example.com")
	legacyShell := `<html><head><meta content="New API" property="og:title"><meta content="old description" name="description"><meta name="viewport" content="width=device-width"><title>New API</title></head><body></body></html>`

	rendered := string(renderIndexPage([]byte(legacyShell)))

	assert.NotContains(t, rendered, "New API")
	assert.Equal(t, 1, strings.Count(rendered, `<title>Acme</title>`))
	assert.Equal(t, 1, strings.Count(rendered, `<meta property="og:title" content="Acme" />`))
	assert.Contains(t, rendered, `<meta property="og:title" content="Acme" />`)
	assert.Contains(t, rendered, `<meta name="twitter:description" content="`+defaultBrandDescription+`" />`)
	assert.Contains(t, rendered, `<meta property="og:image" content="https://api.example.com/logo.png" />`)
	assert.Contains(t, rendered, `<meta name="viewport" content="width=device-width">`)
}

func TestRenderIndexPageRemovesLegacyMetadataRegardlessOfAttributeOrder(t *testing.T) {
	setBrandForTest(t, "Acme", "", "", "")
	legacyShell := `<html><head><meta name="viewport" property="og:title" content="New API"><meta property="description" name="theme-color" content="old description"><title>New API</title></head><body></body></html>`

	rendered := string(renderIndexPage([]byte(legacyShell)))

	assert.NotContains(t, rendered, `property="og:title" content="New API"`)
	assert.NotContains(t, rendered, `property="description" name="theme-color"`)
	assert.Equal(t, 1, strings.Count(rendered, `<title>Acme</title>`))
	assert.Equal(t, 1, strings.Count(rendered, `<meta name="description" content="`+defaultBrandDescription+`" />`))
}

func TestRenderIndexPageOnlyRemovesBrandMetadataFromHead(t *testing.T) {
	setBrandForTest(t, "Acme", "", "", "")
	legacyShell := `<html><head><title>New API</title><meta name="description" content="old description"><meta name="viewport" content="width=device-width"><meta name="theme-color" content="#fff"></head><body><script>const text = "<title>New API</title><meta name='description' content='keep'>";</script><title>New API</title></body></html>`

	rendered := string(renderIndexPage([]byte(legacyShell)))

	assert.Equal(t, 1, strings.Count(rendered, `<title>Acme</title>`))
	assert.Contains(t, rendered, `<meta name="viewport" content="width=device-width">`)
	assert.Contains(t, rendered, `<meta name="theme-color" content="#fff">`)
	assert.Contains(t, rendered, `<script>const text = "<title>New API</title><meta name='description' content='keep'>";</script>`)
	assert.Contains(t, rendered, `<title>New API</title></body>`)
	assert.NotContains(t, rendered, `<meta name="description" content="old description">`)
}

func TestRenderIndexPageUsesFallbackWhenSystemNameIsEmpty(t *testing.T) {
	setBrandForTest(t, "  ", "", "", "")

	rendered := string(renderIndexPage([]byte("<!--brand-meta--><!--/brand-meta-->")))

	assert.Contains(t, rendered, "<title>New API</title>")
}

func TestRenderIndexPageOmitsPreviewURLsWithoutAbsoluteServerAddress(t *testing.T) {
	for name, tc := range map[string]struct {
		logo      string
		address   string
		wantURL   string
		wantImage string
	}{
		"unset":                    {logo: "/logo.png"},
		"bare host":                {logo: "/logo.png", address: "example.com"},
		"valid absolute logo":      {logo: "https://cdn.example.com/logo.png", address: "https://api.example.com", wantURL: "https://api.example.com/", wantImage: "https://cdn.example.com/logo.png"},
		"valid relative logo":      {logo: "/logo.png", address: "https://api.example.com/base?tenant=1#dashboard", wantURL: "https://api.example.com/base/", wantImage: "https://api.example.com/logo.png"},
		"invalid absolute logo":    {logo: "https://", address: "https://api.example.com", wantURL: "https://api.example.com/"},
		"missing hostname in logo": {logo: "http:logo.png", address: "https://api.example.com", wantURL: "https://api.example.com/"},
		"credentialed logo":        {logo: "https://user:pass@example.com/logo.png", address: "https://api.example.com", wantURL: "https://api.example.com/"},
		"network path logo":        {logo: "//cdn.example.com/logo.png", address: "https://api.example.com", wantURL: "https://api.example.com/"},
		"data URI logo":            {logo: "data:image/png;base64,abc", address: "https://api.example.com", wantURL: "https://api.example.com/"},
	} {
		t.Run(name, func(t *testing.T) {
			setBrandForTest(t, "Acme", tc.logo, "", tc.address)

			rendered := string(renderIndexPage([]byte("<!--brand-meta--><!--/brand-meta-->")))

			if tc.wantURL != "" {
				assert.Contains(t, rendered, `<meta property="og:url" content="`+tc.wantURL+`" />`)
			} else {
				assert.NotContains(t, rendered, "og:url")
			}
			if tc.wantImage != "" {
				assert.Contains(t, rendered, `<meta property="og:image" content="`+tc.wantImage+`" />`)
			} else {
				assert.NotContains(t, rendered, "og:image")
			}
		})
	}
}
