package custom_test

import (
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedanceVideoBuildContentRequest(t *testing.T) {
	source, err := os.ReadFile("seedance-video.js")
	require.NoError(t, err)
	plugin, err := jsplugin.NewRegistry().RegisterFactory(string(source), jsplugin.Options{Key: "seedance-video"})
	require.NoError(t, err)

	for _, tc := range []struct {
		name           string
		data           map[string]any
		upstreamTaskID string
		method         string
		wantURL        string
		wantAuth       string
		wantErr        string
	}{
		{
			name:           "authenticated content endpoint",
			data:           map[string]any{"status": "completed", "url": "https://api.buaga.dpdns.org/v1/videos/382942214732832768/content"},
			upstreamTaskID: "task_ND0gtMaA0h4uBKrFx2HVMyREjCNXG8kj",
			method:         "GET",
			wantURL:        "https://aixoras.com/v1/videos/task_ND0gtMaA0h4uBKrFx2HVMyREjCNXG8kj/content",
			wantAuth:       "Bearer channel-key",
		},
		{
			name:           "authenticated content endpoint with query",
			data:           map[string]any{"status": "completed", "url": "https://api.buaga.dpdns.org/v1/videos/382942214732832768/content?download=1"},
			upstreamTaskID: "task_ND0gtMaA0h4uBKrFx2HVMyREjCNXG8kj",
			method:         "GET",
			wantURL:        "https://aixoras.com/v1/videos/task_ND0gtMaA0h4uBKrFx2HVMyREjCNXG8kj/content",
			wantAuth:       "Bearer channel-key",
		}, {
			name:    "public CDN URL",
			data:    map[string]any{"status": "completed", "url": "https://cdn.example.com/video.mp4?signature=abc"},
			method:  "HEAD",
			wantURL: "https://cdn.example.com/video.mp4?signature=abc",
		},
		{
			name:    "authenticated endpoint requires upstream task ID",
			data:    map[string]any{"status": "completed", "url": "https://api.buaga.dpdns.org/v1/videos/382942214732832768/content"},
			method:  "GET",
			wantErr: "artifact_gone",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := plugin.Engine.Call(t.Context(), "buildContentRequest", map[string]any{
				"artifactKey":    "video",
				"baseUrl":        "https://aixoras.com",
				"apiKey":         "channel-key",
				"upstreamTaskId": tc.upstreamTaskID,
				"data":           tc.data,
				"clientRequest":  map[string]any{"method": tc.method},
			})
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)

			encoded, err := common.Marshal(value)
			require.NoError(t, err)
			var request map[string]any
			require.NoError(t, common.Unmarshal(encoded, &request))

			assert.Equal(t, tc.wantURL, request["url"])
			assert.Equal(t, tc.method, request["method"])
			if tc.wantAuth != "" {
				headers, ok := request["headers"].(map[string]any)
				require.True(t, ok)
				assert.Equal(t, tc.wantAuth, headers["Authorization"])
				assert.NotContains(t, request, "credentialless")
			} else {
				assert.Equal(t, true, request["credentialless"])
				assert.NotContains(t, request, "headers")
			}
		})
	}
}
