package custom_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	taskplugin "github.com/QuantumNous/new-api/relay/channel/task/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayhelper "github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedanceObject(t *testing.T, value any) map[string]any {
	t.Helper()
	data, err := common.Marshal(value)
	require.NoError(t, err)
	var result map[string]any
	require.NoError(t, common.Unmarshal(data, &result))
	return result
}

func TestDoubaoSeedanceOpenAIVideoContract(t *testing.T) {
	source, err := os.ReadFile("doubao-seedance.js")
	require.NoError(t, err)
	plugin, err := jsplugin.NewRegistry().RegisterFactory(string(source), jsplugin.Options{Key: "doubao-seedance"})
	require.NoError(t, err)
	const model = "millu-sd-x-2-0-260801"
	const videoURL = "https://cdn.example.com/reference.mp4?sign-time=1;2&signature=example"

	t.Run("provider model is registered", func(t *testing.T) {
		assert.Contains(t, plugin.Meta.Models, model)
	})

	decode := func(body map[string]any) (map[string]any, error) {
		value, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
			"model": model, "body": body,
		})
		if err != nil {
			return nil, err
		}
		return seedanceObject(t, value), nil
	}
	submit := func(request map[string]any) (map[string]any, map[string]any) {
		ctx := map[string]any{
			"model": model, "upstreamModel": model, "baseUrl": "https://example.invalid", "apiKey": "test-key", "requestBody": request,
		}
		value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", ctx)
		require.NoError(t, err)
		body := seedanceObject(t, value)["body"].(map[string]any)
		facts, err := plugin.Engine.Call(t.Context(), "extractUsage", ctx)
		require.NoError(t, err)
		return body, seedanceObject(t, facts)
	}

	t.Run("workbench video reference", func(t *testing.T) {
		intent, err := decode(map[string]any{
			"kind": "multipart", "fields": map[string][]string{
				"model": {model}, "prompt": {"A running fox"}, "seconds": {"4"}, "size": {"1280x720"},
				"ratio": {"16:9"}, "resolution_name": {"720p"}, "mode": {"reference"},
				"metadata": {`{"resolution":"720p","ratio":"16:9","content":[{"type":"video_url","video_url":{"url":"` + videoURL + `"},"role":"reference_video"}]}`},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, "reference_to_video", intent["action"])
		body, facts := submit(intent["requestBody"].(map[string]any))
		assert.Equal(t, map[string]any{
			"model": model, "prompt": "A running fox", "seconds": "4", "size": "1280x720",
			"content": []any{map[string]any{"type": "video_url", "video_url": map[string]any{"url": videoURL}, "role": "reference_video"}},
		}, body)
		assert.Equal(t, map[string]any{"tokens": float64(302400), "resolution": "720p", "video_input": "video"}, facts)
	})

	t.Run("API reference URLs select the reservation multiplier", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			input      map[string]any
			wantTokens float64
			wantVideo  string
		}{
			{"video content", map[string]any{"content": []any{map[string]any{"type": "video_url", "video_url": map[string]any{"url": videoURL}, "role": "reference_video"}}}, 302400, "video"},
			{"multiple video URLs", map[string]any{"reference_videos": []string{videoURL, "https://cdn.example.com/second.mp4"}}, 302400, "video"},
			{"audio without video", map[string]any{"reference_audios": []string{"https://cdn.example.com/reference.mp3"}}, 86400, "none"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tc.input["model"] = model
				tc.input["prompt"] = "A running fox"
				intent, err := decode(map[string]any{"kind": "json", "value": tc.input})
				require.NoError(t, err)
				body, facts := submit(intent["requestBody"].(map[string]any))
				assert.Equal(t, "4", body["seconds"])
				assert.Equal(t, map[string]any{"tokens": tc.wantTokens, "resolution": "720p", "video_input": tc.wantVideo}, facts)
			})
		}
	})

	t.Run("completion bills upstream tokens without the reservation multiplier", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			usage map[string]any
		}{
			{"completion tokens", map[string]any{"completion_tokens": 303299, "total_tokens": 303299}},
			{"total tokens fallback", map[string]any{"total_tokens": 303299}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				facts, err := plugin.Engine.Call(t.Context(), "extractUsageOnComplete",
					map[string]any{"model": model, "action": "reference_to_video"},
					map[string]any{"status": "SUCCESS"},
					map[string]any{"status": "completed", "usage": tc.usage})
				require.NoError(t, err)
				assert.Equal(t, map[string]any{"tokens": float64(303299)}, seedanceObject(t, facts))
			})
		}
	})

	t.Run("gateway sends the video reference unchanged to the configured upstream", func(t *testing.T) {
		const alias = "doubao-seedance-2-0"
		gin.SetMode(gin.TestMode)
		service.InitHttpClient()
		type capturedRequest struct {
			method        string
			path          string
			authorization string
			contentType   string
			body          map[string]any
			err           error
		}
		captured := make(chan capturedRequest, 1)
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, readErr := io.ReadAll(r.Body)
			var body map[string]any
			if readErr == nil {
				readErr = json.Unmarshal(data, &body)
			}
			captured <- capturedRequest{
				method: r.Method, path: r.URL.Path, authorization: r.Header.Get("Authorization"),
				contentType: r.Header.Get("Content-Type"), body: body, err: readErr,
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"task-local"}`)
		}))
		defer upstream.Close()

		intent, err := decode(map[string]any{"kind": "json", "value": map[string]any{
			"model": alias, "prompt": "未来感雨夜列车进站，镜头沿站台边缘横移", "seconds": "4", "size": "1280x720", "resolution_name": "720p", "ratio": "16:9",
			"content": []any{map[string]any{
				"type": "video_url", "video_url": map[string]any{"url": videoURL}, "role": "reference_video",
			}},
		}})
		require.NoError(t, err)
		adaptor := taskplugin.New(plugin)
		info := &relaycommon.RelayInfo{
			ChannelMeta:     &relaycommon.ChannelMeta{ChannelBaseUrl: upstream.URL, ApiKey: "test-key", UpstreamModelName: alias},
			OriginModelName: alias,
			TaskRelayInfo:   &relaycommon.TaskRelayInfo{PublicTaskID: "task-local"},
		}
		adaptor.Init(info)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)
		modelMapping, err := common.Marshal(map[string]string{alias: model})
		require.NoError(t, err)
		c.Set("model_mapping", string(modelMapping))
		require.NoError(t, relayhelper.ModelMappedHelper(c, info, nil))
		c.Set("task_request", intent["requestBody"])
		body, err := adaptor.BuildRequestBody(c, info)
		require.NoError(t, err)
		submitURL, err := adaptor.BuildRequestURL(info)
		require.NoError(t, err)
		assert.Equal(t, upstream.URL+"/v1/videos", submitURL)
		response, err := adaptor.DoRequest(c, info, body)
		require.NoError(t, err)
		_, _ = io.Copy(io.Discard, response.Body)
		require.NoError(t, response.Body.Close())

		request := <-captured
		require.NoError(t, request.err)
		assert.Equal(t, http.MethodPost, request.method)
		assert.Equal(t, "/v1/videos", request.path)
		assert.Equal(t, "Bearer test-key", request.authorization)
		assert.Equal(t, "application/json", request.contentType)
		assert.Equal(t, map[string]any{
			"model": model, "prompt": "未来感雨夜列车进站，镜头沿站台边缘横移", "seconds": "4", "size": "1280x720",
			"content": []any{map[string]any{
				"type": "video_url", "video_url": map[string]any{"url": videoURL}, "role": "reference_video",
			}},
		}, request.body)
	})

	t.Run("channel model mapping is authoritative", func(t *testing.T) {
		const alias = "doubao-seedance-2-0"
		for _, tc := range []struct {
			name         string
			upstream     string
			requestModel string
			want         string
		}{
			{"configured mapping", model, alias, model},
			{"future provider model", "provider-next-model", alias, "provider-next-model"},
			{"declared alias target", "doubao-seedance-2-0-fast", alias, "doubao-seedance-2-0-fast"},
			{"without mapping", alias, alias, alias},
			{"request model fallback", "", model, model},
			{"context model fallback", "", "", alias},
		} {
			t.Run(tc.name, func(t *testing.T) {
				value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
					"model": alias, "upstreamModel": tc.upstream, "baseUrl": "https://example.invalid/v1/", "apiKey": "test-key",
					"requestBody": map[string]any{
						"model": tc.requestModel, "prompt": "A running fox", "seconds": 4, "size": "1280x720",
						"content": []any{map[string]any{"type": "video_url", "video_url": map[string]any{"url": videoURL}, "role": "reference_video"}},
					},
				})
				require.NoError(t, err)
				request := seedanceObject(t, value)
				assert.Equal(t, "https://example.invalid/v1/videos", request["url"])
				assert.Equal(t, tc.want, request["body"].(map[string]any)["model"])
			})
		}
	})

	t.Run("duration defaults to four seconds and preserves explicit values", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			fields     map[string]any
			want       string
			wantTokens float64
		}{
			{"default", nil, "4", 86400},
			{"numeric seconds", map[string]any{"seconds": 4}, "4", 86400},
			{"string seconds", map[string]any{"seconds": "4"}, "4", 86400},
			{"duration", map[string]any{"duration": 4}, "4", 86400},
			{"metadata duration", map[string]any{"metadata": map[string]any{"duration": 4}}, "4", 86400},
			{"explicit eight seconds", map[string]any{"seconds": "8"}, "8", 172800},
		} {
			t.Run(tc.name, func(t *testing.T) {
				request := map[string]any{"model": model, "prompt": "A running fox", "size": "1280x720"}
				for key, value := range tc.fields {
					request[key] = value
				}
				intent, err := decode(map[string]any{"kind": "json", "value": request})
				require.NoError(t, err)
				body, facts := submit(intent["requestBody"].(map[string]any))
				assert.Equal(t, tc.want, body["seconds"])
				assert.Equal(t, tc.wantTokens, facts["tokens"])
			})
		}
	})

	t.Run("async submission returns a task id for GET polling", func(t *testing.T) {
		value, err := plugin.Engine.Call(t.Context(), "parseSubmitResponse", map[string]any{}, map[string]any{
			"body": map[string]any{"id": "video-task-123", "status": "queued"},
		})
		require.NoError(t, err)
		assert.Equal(t, "video-task-123", seedanceObject(t, value)["taskId"])

		query, err := plugin.Engine.Call(t.Context(), "buildQueryRequest", map[string]any{
			"baseUrl": "https://example.invalid", "apiKey": "test-key", "taskId": "video-task-123",
		})
		require.NoError(t, err)
		request := seedanceObject(t, query)
		assert.Equal(t, "GET", request["method"])
		assert.Equal(t, "https://example.invalid/v1/videos/video-task-123", request["url"])
	})

	t.Run("image references and frames", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			input    map[string]any
			wantRole string
		}{
			{"single image shorthand", map[string]any{"input_reference": map[string]any{"image_url": "https://cdn.example.com/reference.jpg"}}, "reference_image"},
			{"single first frame", map[string]any{"content": []any{map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example.com/reference.jpg"}, "role": "first_frame"}}}, "first_frame"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tc.input["model"] = model
				tc.input["prompt"] = "A running fox"
				intent, err := decode(map[string]any{"kind": "json", "value": tc.input})
				require.NoError(t, err)
				body, facts := submit(intent["requestBody"].(map[string]any))
				assert.Equal(t, []any{map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example.com/reference.jpg"}, "role": tc.wantRole}}, body["content"])
				assert.Equal(t, "none", facts["video_input"])
				assert.Equal(t, float64(86400), facts["tokens"])
			})
		}
		_, err := decode(map[string]any{"kind": "json", "value": map[string]any{
			"model": model, "prompt": "A running fox", "last_frame": "https://cdn.example.com/end.jpg",
		}})
		assert.ErrorContains(t, err, "last_frame")
	})

	t.Run("size and billing stay aligned", func(t *testing.T) {
		intent, err := decode(map[string]any{"kind": "json", "value": map[string]any{
			"model": model, "prompt": "A running fox", "seconds": 6, "size": "720x1280", "ratio": "9:16",
		}})
		require.NoError(t, err)
		body, facts := submit(intent["requestBody"].(map[string]any))
		assert.Equal(t, "720x1280", body["size"])
		assert.Equal(t, "720p", facts["resolution"])
		assert.Equal(t, float64(129600), facts["tokens"])

		for _, size := range []string{"720x720", "1920x1080", "3840x2160", "1792x1024", "1024x1792"} {
			_, err := decode(map[string]any{"kind": "json", "value": map[string]any{
				"model": model, "prompt": "A running fox", "size": size,
			}})
			assert.ErrorContains(t, err, "size", size)
		}
		_, err = decode(map[string]any{"kind": "json", "value": map[string]any{
			"model": model, "prompt": "A running fox", "size": "1280x720", "resolution_name": "1080p",
		}})
		assert.ErrorContains(t, err, "resolution")
		_, err = decode(map[string]any{"kind": "json", "value": map[string]any{
			"model": model, "prompt": "A running fox", "size": "1280x720", "ratio": "9:16",
		}})
		assert.ErrorContains(t, err, "ratio")

		intent, err = decode(map[string]any{"kind": "json", "value": map[string]any{
			"model": model, "prompt": "A running fox", "seconds": 1, "resolution_name": "480", "size": "480",
		}})
		require.NoError(t, err)
		body, facts = submit(intent["requestBody"].(map[string]any))
		assert.Equal(t, "854x480", body["size"])
		assert.Equal(t, "480p", facts["resolution"])
		assert.Equal(t, float64(9608), facts["tokens"])
	})

	t.Run("undocumented nondefault controls do not silently change output", func(t *testing.T) {
		for _, field := range []map[string]any{{"generate_audio": false}, {"watermark": true}, {"prompt_extend": true}} {
			for name := range field {
				field["model"] = model
				field["prompt"] = "A running fox"
				_, err := decode(map[string]any{"kind": "json", "value": field})
				assert.ErrorContains(t, err, name)
				break
			}
		}
	})
}
