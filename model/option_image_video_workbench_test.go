package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateImageVideoWorkbenchURL(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "empty disables workbench"},
		{name: "configured template", value: "https://huabu.ykxai.top/?apiKey={key}&baseUrl={address}"},
		{name: "key-only template", value: "https://workbench.example/?apiKey={key}"},
		{name: "plain embedded page", value: "https://workbench.example/editor"},
		{name: "http is rejected", value: "http://workbench.example/?apiKey={key}", wantErr: true},
		{name: "relative URL is rejected", value: "/editor?apiKey={key}", wantErr: true},
		{name: "credentials are rejected", value: "https://user:pass@workbench.example/?apiKey={key}", wantErr: true},
		{name: "placeholder in host is rejected", value: "https://{key}.example/?x=1", wantErr: true},
		{name: "placeholder in path is rejected", value: "https://workbench.example/{key}", wantErr: true},
		{name: "placeholder in parameter name is rejected", value: "https://workbench.example/?{key}=1", wantErr: true},
		{name: "repeated placeholder in parameter name is rejected", value: "https://workbench.example/?{key}=1&apiKey={key}", wantErr: true},
		{name: "placeholder in fragment is rejected", value: "https://workbench.example/?x=1#{key}", wantErr: true},
		{name: "query-looking text in fragment is rejected", value: "https://workbench.example/#fragment?key={key}", wantErr: true},
		{name: "unknown placeholder is rejected", value: "https://workbench.example/?x={secret}", wantErr: true},
		{name: "encoded placeholder is rejected", value: "https://workbench.example/?apiKey=%7Bkey%7D", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateImageVideoWorkbenchURL(test.value)
			if test.wantErr {
				require.Error(t, err)
				return
			}
			assert.NoError(t, err)
		})
	}
}
