package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetStatusReturnsEffectiveOIDCDisplayName(t *testing.T) {
	settings := system_setting.GetOIDCSettings()
	originalDisplayName := settings.DisplayName
	originalOptionMap := common.OptionMap
	t.Cleanup(func() {
		settings.DisplayName = originalDisplayName
		common.OptionMap = originalOptionMap
	})
	common.OptionMap = map[string]string{}

	tests := []struct {
		name        string
		displayName string
		want        string
	}{
		{
			name:        "custom name is trimmed",
			displayName: "  Acme SSO  ",
			want:        "Acme SSO",
		},
		{
			name:        "whitespace-only name falls back",
			displayName: "   ",
			want:        "OIDC",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings.DisplayName = tt.displayName
			response := httptest.NewRecorder()
			context, _ := gin.CreateTestContext(response)
			context.Request = httptest.NewRequest(http.MethodGet, "/api/status", nil)

			GetStatus(context)

			var payload struct {
				Success bool           `json:"success"`
				Data    map[string]any `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
			require.True(t, payload.Success)
			assert.Equal(t, tt.want, payload.Data["oidc_display_name"])
		})
	}
}

func TestGetStatusExposesEmailPolicyForRegistration(t *testing.T) {
	originalOptionMap := common.OptionMap
	originalDomainRestriction := common.EmailDomainRestrictionEnabled
	originalAliasRestriction := common.EmailAliasRestrictionEnabled
	originalWhitelist := common.EmailDomainWhitelist
	t.Cleanup(func() {
		common.OptionMap = originalOptionMap
		common.EmailDomainRestrictionEnabled = originalDomainRestriction
		common.EmailAliasRestrictionEnabled = originalAliasRestriction
		common.EmailDomainWhitelist = originalWhitelist
	})
	common.OptionMap = map[string]string{}
	common.EmailDomainWhitelist = []string{"qq.com", "gmail.com"}

	tests := []struct {
		name              string
		domainRestriction bool
		aliasRestriction  bool
		wantWhitelist     any
	}{
		{name: "restriction enabled exposes allowed domains", domainRestriction: true, aliasRestriction: true, wantWhitelist: []any{"qq.com", "gmail.com"}},
		{name: "restriction disabled hides unused whitelist", domainRestriction: false, aliasRestriction: false, wantWhitelist: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			common.EmailDomainRestrictionEnabled = tt.domainRestriction
			common.EmailAliasRestrictionEnabled = tt.aliasRestriction
			response := httptest.NewRecorder()
			context, _ := gin.CreateTestContext(response)
			context.Request = httptest.NewRequest(http.MethodGet, "/api/status", nil)

			GetStatus(context)

			var payload struct {
				Success bool           `json:"success"`
				Data    map[string]any `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
			require.True(t, payload.Success)
			assert.Equal(t, tt.wantWhitelist, payload.Data["email_domain_whitelist"])
			assert.Equal(t, tt.aliasRestriction, payload.Data["email_alias_restriction"])
		})
	}
}
