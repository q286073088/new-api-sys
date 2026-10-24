package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
)

func TestBuildTaskPluginViewRewritesOnlyStructuredTaskIDFields(t *testing.T) {
	const (
		privateTaskID = "upstream-task-123"
		publicTaskID  = "task_public_123"
		resultURL     = "https://cdn.example.com/results/upstream-task-123/video.mp4"
	)

	taskData, err := common.Marshal(map[string]any{
		"task_id": privateTaskID,
		"id":      privateTaskID,
		"taskId":  privateTaskID,
		"url":     resultURL,
		"message": "completed upstream-task-123",
		"nested": []any{
			map[string]any{
				"task_id": privateTaskID,
				"url":     resultURL,
			},
			privateTaskID,
		},
		privateTaskID: "opaque map key",
	})
	require.NoError(t, err)
	task := &model.Task{
		TaskID: publicTaskID,
		PrivateData: model.TaskPrivateData{
			UpstreamTaskID: privateTaskID,
		},
		Data: taskData,
	}

	view, err := BuildTaskPluginView(task)
	require.NoError(t, err)

	data, ok := view.Data.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, publicTaskID, data["task_id"])
	assert.Equal(t, publicTaskID, data["id"])
	assert.Equal(t, publicTaskID, data["taskId"])
	assert.Equal(t, resultURL, data["url"])
	assert.Equal(t, "completed upstream-task-123", data["message"])
	assert.Equal(t, "opaque map key", data[privateTaskID])

	nested, ok := data["nested"].([]any)
	require.True(t, ok)
	nestedData, ok := nested[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, publicTaskID, nestedData["task_id"])
	assert.Equal(t, resultURL, nestedData["url"])
	assert.Equal(t, privateTaskID, nested[1])

}

// Plugin renderers echo fail_reason to the API caller, so the persisted
// provider text must not travel through this view.
func TestBuildTaskPluginViewReplacesProviderFailureText(t *testing.T) {
	task := &model.Task{
		TaskID:     "task_failed_view",
		Status:     model.TaskStatusFailure,
		FailReason: "upstream said the prompt was rejected",
	}

	view, err := BuildTaskPluginView(task)
	require.NoError(t, err)
	assert.Equal(t, TaskFailureMessage(i18n.DefaultLang), view.FailReason)

	require.NoError(t, i18n.Init())
	localized, err := BuildTaskPluginView(task, i18n.LangZhCN)
	require.NoError(t, err)
	assert.Equal(t, "生成失败", localized.FailReason)

	succeeded, err := BuildTaskPluginView(&model.Task{TaskID: "task_ok", Status: model.TaskStatusSuccess})
	require.NoError(t, err)
	assert.Empty(t, succeeded.FailReason)
}

// A plugin renderer for /v1/videos echoes the persisted snapshot, so its error
// slot can still quote the provider after fail_reason became generic.
func TestPublicOpenAIVideoBodyRedactsProviderFailure(t *testing.T) {
	require.NoError(t, i18n.Init())
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/task_failed", nil)

	body := []byte(`{"id":"task_failed","status":"failed","error":{"code":"DataInspectionFailed","message":"upstream rejected the prompt"}}`)
	redacted := PublicOpenAIVideoBody(body, c)

	var payload map[string]any
	require.NoError(t, common.Unmarshal(redacted, &payload))
	assert.Equal(t, "task_failed", payload["id"])
	assert.Equal(t, "failed", payload["status"])
	assert.Equal(t, map[string]any{
		"code":    "video_generation_failed",
		"message": TaskFailureMessage(i18n.DefaultLang),
	}, payload["error"])
	assert.NotContains(t, string(redacted), "upstream rejected the prompt")
	assert.NotContains(t, string(redacted), "DataInspectionFailed")

	completed := []byte(`{"id":"task_ok","status":"completed","error":null}`)
	assert.JSONEq(t, string(completed), string(PublicOpenAIVideoBody(completed, c)))
}

func TestBuildTaskPluginViewOmitsPrivatePollState(t *testing.T) {
	task := &model.Task{
		TaskID: "task_public_view",
		Data:   []byte(`{"ok":true}`),
		PrivateData: model.TaskPrivateData{
			PluginState:  []byte(`{"req_key":"secret"}`),
			PollFailures: 7,
		},
	}

	view, err := BuildTaskPluginView(task)
	require.NoError(t, err)
	encoded, err := common.Marshal(view)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, common.Unmarshal(encoded, &payload))
	assert.NotContains(t, payload, "plugin_state")
	assert.NotContains(t, payload, "poll_failures")
	assert.NotContains(t, payload, "private_data")
}
