package controller

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPerfMetricsVisibleGroupsHidePrivateGroups(t *testing.T) {
	previousRatios := ratio_setting.GroupRatio2JSONString()
	previousUsable := setting.UserUsableGroups2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(previousRatios))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(previousUsable))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"private-vip":0.5}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default"}`))

	visibleGroups := func(role int, group string, statisticsGranted bool) []string {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		if role > 0 {
			c.Set("role", role)
			c.Set("group", group)
		}
		c.Set("authorization_subject", &authz.Subject{Permissions: authz.PermissionsMap{"statistics": {"read": statisticsGranted}}})
		return perfMetricsVisibleGroups(c)
	}

	assert.ElementsMatch(t, []string{"default", "auto"}, visibleGroups(0, "", false), "visitors only see public groups")
	assert.ElementsMatch(t, []string{"default", "auto"}, visibleGroups(common.RoleCommonUser, "default", false))
	assert.ElementsMatch(t, []string{"default", "private-vip", "auto"}, visibleGroups(common.RoleCommonUser, "private-vip", false), "members may see their own group")
	assert.ElementsMatch(t, []string{"default", "auto"}, visibleGroups(common.RoleAdminUser, "default", false), "staff identity alone grants no private group access")
	assert.ElementsMatch(t, []string{"default", "private-vip", "auto"}, visibleGroups(common.RoleAdminUser, "default", true))
}

// Emulate a client that closes the request after reading the complete response,
// or disconnects while the body is still being written. No timing race or sleep.
type perfClientDisconnectWriter struct {
	gin.ResponseWriter
	cancel  context.CancelFunc
	partial bool
}

func (w *perfClientDisconnectWriter) Write(data []byte) (int, error) {
	if w.partial {
		w.cancel()
		n, _ := w.ResponseWriter.Write(data[:len(data)/2])
		return n, io.ErrClosedPipe
	}
	return w.ResponseWriter.Write(data)
}

func (w *perfClientDisconnectWriter) Flush() {
	w.ResponseWriter.Flush()
	w.cancel()
}

func TestMappedNonStreamingRelayPerformance(t *testing.T) {
	oldLog, oldExport := common.LogConsumeEnabled, common.DataExportEnabled
	common.LogConsumeEnabled, common.DataExportEnabled = true, false
	t.Cleanup(func() { common.LogConsumeEnabled, common.DataExportEnabled = oldLog, oldExport })
	for _, tc := range []struct {
		name, model, upstream          string
		channelType                    int
		embedding, disconnect, partial bool
	}{
		{name: "mapped chat", model: "doubao-seed-2-1-turbo", upstream: "doubao-seed-2-1-turbo-260628", channelType: constant.ChannelTypeVolcEngine},
		{name: "completed turbo then disconnect", model: "doubao-seed-2-1-turbo", upstream: "doubao-seed-2-1-turbo-260628", channelType: constant.ChannelTypeVolcEngine, disconnect: true},
		{name: "completed pro then disconnect", model: "doubao-seed-2-1-pro", upstream: "mapped-pro", channelType: constant.ChannelTypeVolcEngine, disconnect: true},
		{name: "completed embedding then disconnect", model: "text-embedding-3-large", upstream: "mapped-embedding", channelType: constant.ChannelTypeOpenAI, embedding: true, disconnect: true},
		{name: "disconnect during body", model: "doubao-seed-2-1-turbo", upstream: "doubao-seed-2-1-turbo-260628", channelType: constant.ChannelTypeVolcEngine, disconnect: true, partial: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user, token := setupResponsesWSRequestTest(t)
			db := model.DB
			require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.PerfMetric{}, &model.UserSubscription{}))
			require.NoError(t, model.LOG_DB.AutoMigrate(&model.Log{}))
			require.NoError(t, db.Model(user).Update("quota", 10000000).Error)
			require.NoError(t, db.Model(token).Update("remain_quota", 10000000).Error)
			group := "perf-" + common.GetUUID()
			require.NoError(t, db.Model(user).Update("group", group).Error)
			require.NoError(t, db.Model(token).Update("group", group).Error)
			previousRatios := ratio_setting.GroupRatio2JSONString()
			require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(common.GetJsonString(map[string]int{group: 1})))
			t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(previousRatios)) })
			withTieredBillingConfig(t, map[string]string{tc.model: "tiered_expr"}, map[string]string{tc.model: "p + c"})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request map[string]any
				assert.NoError(t, common.DecodeJson(r.Body, &request))
				assert.Equal(t, tc.upstream, request["model"])
				w.Header().Set("Content-Type", "application/json")
				if tc.embedding {
					_, _ = io.WriteString(w, `{"object":"list","model":"`+tc.upstream+`","data":[{"object":"embedding","index":0,"embedding":[0.1,0.2]}],"usage":{"prompt_tokens":2,"total_tokens":2}}`)
					return
				}
				_, _ = io.WriteString(w, `{"id":"test","model":"`+tc.upstream+`","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5}}`)
			}))
			defer upstream.Close()
			mapping := common.GetJsonString(map[string]string{tc.model: tc.upstream})
			channel := &model.Channel{Name: "mapped-metrics", Type: tc.channelType, Key: "test-key", BaseURL: &upstream.URL, Models: tc.model, ModelMapping: &mapping, Group: group, Status: common.ChannelStatusEnabled}
			require.NoError(t, db.Create(channel).Error)
			require.NoError(t, channel.AddAbilities(db))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			path, format := "/v1/chat/completions", types.RelayFormatOpenAI
			body := `{"model":"` + tc.model + `","stream":false,"messages":[{"role":"user","content":"test"}]}`
			if tc.embedding {
				path, format = "/v1/embeddings", types.RelayFormatEmbedding
				body = `{"model":"` + tc.model + `","input":"test"}`
			}
			engine := gin.New()
			engine.Use(middleware.RequestId(), middleware.BodyStorageCleanup())
			engine.POST(path, middleware.TokenAuth(), middleware.Distribute(), func(c *gin.Context) {
				if tc.disconnect {
					c.Writer = &perfClientDisconnectWriter{ResponseWriter: c.Writer, cancel: cancel, partial: tc.partial}
				}
				Relay(c, format)
			})
			request := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(body))
			request.Header.Set("Authorization", "Bearer sk-"+token.Key)
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			if !tc.partial {
				assert.Contains(t, recorder.Body.String(), tc.upstream)
				var logs []model.Log
				require.NoError(t, model.LOG_DB.Where("channel_id = ? AND type = ?", channel.Id, model.LogTypeConsume).Find(&logs).Error)
				require.Len(t, logs, 1, "the successful request is already present in consumption logs")
				assert.Equal(t, tc.model, logs[0].ModelName)
				assert.False(t, logs[0].IsStream)
			}
			metrics, err := perfmetrics.QuerySummaryAll(24, []string{group})
			require.NoError(t, err)
			if tc.partial {
				assert.Empty(t, metrics.Models, "a partial response remains a client cancellation")
				return
			}
			require.Len(t, metrics.Models, 1, "complete non-stream responses must reach the model square even if the client closes before bookkeeping finishes")
			assert.Equal(t, tc.model, metrics.Models[0].ModelName, "statistics belong to the requested model, not the upstream mapping")
			assert.EqualValues(t, 1, metrics.Models[0].RequestCount)
			assert.Equal(t, 100.0, metrics.Models[0].SuccessRate)
		})
	}
}
