package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdateOptionMapNormalizesEmailDomainWhitelist(t *testing.T) {
	originalOptionMap := common.OptionMap
	originalWhitelist := common.EmailDomainWhitelist
	t.Cleanup(func() {
		common.OptionMap = originalOptionMap
		common.EmailDomainWhitelist = originalWhitelist
	})
	common.OptionMap = map[string]string{}

	tests := []struct {
		name  string
		value string
		want  []string
	}{
		{name: "entries are trimmed and lower-cased", value: " QQ.com ,,Gmail.COM,", want: []string{"qq.com", "gmail.com"}},
		{name: "empty value clears the whitelist", value: "", want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, updateOptionMap("EmailDomainWhitelist", tt.value))
			assert.Equal(t, tt.want, common.EmailDomainWhitelist)
		})
	}
}
