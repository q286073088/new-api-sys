package relay

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/claude"
	"github.com/QuantumNous/new-api/relay/channel/gemini"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	hosttypes "github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
)

func TestInterruptedTextBillingModelFamily(t *testing.T) {
	for _, tc := range []struct {
		model string
		want  bool
	}{
		{model: "gpt-6.2-sol", want: true},
		{model: "proxy/gpt-6.2-sol", want: true},
		{model: "CLAUDE-opus-5-5", want: true},
		{model: "proxy/claude-opus-5-5", want: true},
		{model: "gemini-2.5-flash", want: true},
		{model: "models/gemini-2.5-flash", want: true},
		{model: "GROK-4.1-fast", want: true},
		{model: "proxy/vendor/GROK-4.1-fast", want: true},
		{model: "deepseek-chat"},
		{model: "vendor/deepseek/deepseek-v3"},
		{model: "gptfoo"},
		{model: "proxy/gemini"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			assert.Equal(t, tc.want, service.IsInterruptedTextBillingModel(tc.model))
		})
	}
}

func TestTextResponseRejectsPromptOnlyUsage(t *testing.T) {
	for _, mode := range []int{relayconstant.RelayModeChatCompletions, relayconstant.RelayModeCompletions, relayconstant.RelayModeResponses, relayconstant.RelayModeGemini} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		info := &relaycommon.RelayInfo{RelayMode: mode, ChannelMeta: &relaycommon.ChannelMeta{}}
		err := service.ValidateTextUsage(c, info, &dto.Usage{PromptTokens: 100, TotalTokens: 100})
		require.NotNil(t, err, "prompt-only generation must not succeed")
		assert.Equal(t, http.StatusBadGateway, err.StatusCode)
	}
}

func TestTextResponseEmptyJSONDoesNotCommitSuccess(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeChatCompletions, RelayFormat: types.RelayFormatOpenAI, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-4o"}}
	resp := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":0,"total_tokens":100}}`))}
	_, err := openai.OpenaiHandler(c, info, resp)
	require.NotNil(t, err)
	assert.False(t, c.Writer.Written())
	c.JSON(err.StatusCode, gin.H{"error": err.ToOpenAIError()})
	assert.Equal(t, http.StatusBadGateway, recorder.Code)
}

func TestTextResponseStreamOutcome(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 5
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	for _, tc := range []struct {
		name, body string
		mode       int
		format     types.RelayFormat
		handler    func(*gin.Context, *relaycommon.RelayInfo, *http.Response) (*dto.Usage, *types.NewAPIError)
		output     bool
		// truncated marks bodies that deliver output and then stop without the
		// protocol terminal event, which must fail the request.
		truncated bool
	}{
		{name: "openai role and prompt usage", mode: relayconstant.RelayModeChatCompletions, format: types.RelayFormatOpenAI, handler: openai.OaiStreamHandler, body: "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":0,\"total_tokens\":100}}\n\ndata: [DONE]\n\n"},
		{name: "openai partial output then disconnect", mode: relayconstant.RelayModeChatCompletions, format: types.RelayFormatOpenAI, handler: openai.OaiStreamHandler, body: "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\" world\"}}]}\n\n", output: true, truncated: true},
		{name: "responses created then disconnect", mode: relayconstant.RelayModeResponses, format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, body: "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\"}}\n\n"},
		{name: "responses completed without output", mode: relayconstant.RelayModeResponses, format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, body: "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\"}}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":100,\"output_tokens\":0}}}\n\n"},
		{name: "responses partial reasoning", mode: relayconstant.RelayModeResponses, format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, body: "data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"thinking\"}\n\n", output: true, truncated: true},
		{name: "claude start then disconnect", format: types.RelayFormatClaude, handler: func(c *gin.Context, i *relaycommon.RelayInfo, r *http.Response) (*dto.Usage, *types.NewAPIError) {
			return claude.ClaudeStreamHandler(c, r, i)
		}, body: "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"role\":\"assistant\",\"usage\":{\"input_tokens\":100,\"output_tokens\":0}}}\n\n"},
		{name: "gemini prompt only", mode: relayconstant.RelayModeGemini, format: types.RelayFormatGemini, handler: func(c *gin.Context, i *relaycommon.RelayInfo, r *http.Response) (*dto.Usage, *types.NewAPIError) {
			return gemini.GeminiChatStreamHandler(c, i, r)
		}, body: "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":100,\"candidatesTokenCount\":0,\"totalTokenCount\":100}}\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{RelayMode: tc.mode, RelayFormat: tc.format, IsStream: true, DisablePing: true, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-4o"}, ClaudeConvertInfo: &relaycommon.ClaudeConvertInfo{}}
			info.UpstreamModelName = "gpt-4o"
			info.SetEstimatePromptTokens(100)
			finish := guardTextResponse(c)
			helper.SetEventStreamHeaders(c)
			require.NoError(t, helper.PingData(c))
			require.True(t, c.Writer.Written(), "the keepalive must reach the downstream connection")
			require.Equal(t, ": PING\n\n", recorder.Body.String())
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(tc.body))}
			usage, apiErr := tc.handler(c, info, resp)
			apiErr = finish(apiErr)
			if tc.truncated {
				// A truncated response must fail even if some output was received,
				// while returning the partial usage for the caller to settle.
				require.NotNil(t, apiErr)
				assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
				assert.Equal(t, service.ErrorCodeStreamIncomplete, apiErr.GetErrorCode())
				require.NotNil(t, usage)
				assert.Positive(t, usage.CompletionTokens)
				assert.Equal(t, recorder.Body.String() != ": PING\n\n", types.IsSkipRetryError(apiErr), "retry depends on whether output reached the downstream")
				assert.True(t, info.StreamStatus.ProtocolIncomplete())
				assert.False(t, info.StreamStatus.IsNormalEnd())
				return
			}
			if tc.output {
				require.Nil(t, apiErr)
				require.NotNil(t, usage)
				assert.Positive(t, usage.CompletionTokens)
				assert.Equal(t, http.StatusOK, recorder.Code)
				assert.NotEmpty(t, recorder.Body.String())
				return
			}
			require.NotNil(t, apiErr)
			assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
			assert.True(t, c.Writer.Written())
			assert.False(t, types.IsSkipRetryError(apiErr), "a keepalive alone must not suppress retry")
			assert.Equal(t, http.StatusOK, recorder.Code)
			assert.Equal(t, ": PING\n\n", recorder.Body.String())
		})
	}
}

func TestTextResponsePreludeReleasesOnRealOutput(t *testing.T) {
	for _, data := range []string{
		`{"choices":[{"delta":{"content":"answer"}}]}`,
		`{"choices":[{"delta":{"reasoning_content":"thinking"}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"function":{"name":"lookup"}}]}}]}`,
		`{"type":"content_block_delta","delta":{"type":"text_delta","text":"answer"}}`,
		`{"type":"response.function_call_arguments.delta","delta":"{}"}`,
		`{"candidates":[{"content":{"parts":[{"text":"answer"}]}}]}`,
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest("POST", "/", nil)
		finish := guardTextResponse(c)
		helper.SetEventStreamHeaders(c)
		require.NoError(t, helper.StringData(c, `{"choices":[{"delta":{"role":"assistant","content":[]}}]}`))
		require.False(t, c.Writer.Written())
		// Exercise partial writes so JSON split across Write calls is not lost.
		_, err := c.Writer.Write([]byte("data: " + data[:len(data)/2]))
		require.NoError(t, err)
		require.False(t, c.Writer.Written())
		_, err = c.Writer.Write([]byte(data[len(data)/2:] + "\n\n"))
		require.NoError(t, err)
		c.Writer.Flush()
		assert.True(t, c.Writer.Written())
		assert.Contains(t, recorder.Body.String(), data)
		require.Nil(t, finish(nil))
	}
}

// Real reservation/refund and settlement, using isolated databases supplied by CI.
func TestTextResponseAccountingMatrix(t *testing.T) {
	oldRedis, oldBatch := common.RedisEnabled, common.BatchUpdateEnabled
	common.RedisEnabled, common.BatchUpdateEnabled = false, false
	t.Cleanup(func() { common.RedisEnabled, common.BatchUpdateEnabled = oldRedis, oldBatch })
	for _, dialect := range []common.DatabaseType{common.DatabaseTypeSQLite, common.DatabaseTypeMySQL, common.DatabaseTypePostgreSQL} {
		t.Run(string(dialect), func(t *testing.T) {
			db := textResponseAccountingDB(t, dialect)
			for index, tc := range []struct {
				name, expression   string
				output, mode, want int
				stream             bool
			}{
				{name: "input only token pricing", expression: "p * 2 + c * 4", mode: relayconstant.RelayModeChatCompletions},
				{name: "input only fixed pricing", expression: `tier("request", fixed(0.01))`, mode: relayconstant.RelayModeChatCompletions},
				{name: "input only stream", expression: "p * 2 + c * 4", mode: relayconstant.RelayModeChatCompletions, stream: true},
				{name: "responses no output", expression: "p * 2 + c * 4", mode: relayconstant.RelayModeResponses},
				{name: "partial output stream", expression: "p * 2 + c * 4", mode: relayconstant.RelayModeChatCompletions, output: 10, stream: true, want: 120},
				{name: "embedding input remains billable", expression: "p * 2", mode: relayconstant.RelayModeEmbeddings, want: 100},
			} {
				t.Run(tc.name, func(t *testing.T) {
					user := model.User{Username: fmt.Sprintf("zero_output_%d", index), Quota: 2000000, Status: common.UserStatusEnabled}
					require.NoError(t, db.Create(&user).Error)
					token := model.Token{UserId: user.Id, Key: fmt.Sprintf("zero-output-%d", index), Name: "zero-output", RemainQuota: 2000000, Status: common.TokenStatusEnabled}
					require.NoError(t, db.Create(&token).Error)
					channel := model.Channel{Name: "zero-output", Key: "unused", Status: common.ChannelStatusEnabled}
					require.NoError(t, db.Create(&channel).Error)
					t.Cleanup(func() {
						require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.Log{}).Error)
						require.NoError(t, db.Unscoped().Delete(&token).Error)
						require.NoError(t, db.Unscoped().Delete(&user).Error)
						require.NoError(t, db.Unscoped().Delete(&channel).Error)
					})
					c, _ := gin.CreateTestContext(httptest.NewRecorder())
					c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
					info := &relaycommon.RelayInfo{UserId: user.Id, TokenId: token.Id, TokenKey: token.Key, ForcePreConsume: true, UserSetting: dto.UserSetting{BillingPreference: "wallet_only"}, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channel.Id}, RelayMode: tc.mode, RelayFormat: types.RelayFormatOpenAI, OriginModelName: "zero-output-test", UsingGroup: "default", UserGroup: "default", StartTime: time.Now(), IsStream: tc.stream, PriceData: hosttypes.PriceData{GroupRatioInfo: hosttypes.GroupRatioInfo{GroupRatio: 1}}, TieredBillingSnapshot: &billingexpr.BillingSnapshot{BillingMode: "tiered_expr", ExprString: tc.expression, ExprHash: billingexpr.ExprHashString(tc.expression), QuotaPerUnit: common.QuotaPerUnit, GroupRatio: 1}}
					require.Nil(t, service.PreConsumeBilling(c, 5000, info))
					apiErr := service.PostTextConsumeQuota(c, info, &dto.Usage{PromptTokens: 100, CompletionTokens: tc.output, TotalTokens: 100 + tc.output}, nil)
					if tc.want == 0 {
						require.NotNil(t, apiErr)
						assert.Equal(t, types.ErrorCode("empty_response"), apiErr.GetErrorCode())
						assert.True(t, info.Billing.NeedsRefund())
						refunded := make(chan struct{}, 1)
						callback := fmt.Sprintf("zero_output_refund_%d", index)
						require.NoError(t, db.Callback().Update().After("gorm:commit_or_rollback_transaction").Register(callback, func(tx *gorm.DB) {
							if tx.Statement.Table == "tokens" && tx.Error == nil {
								select {
								case refunded <- struct{}{}:
								default:
								}
							}
						}))
						require.Same(t, apiErr, RefundFailedRequestBilling(c, info, apiErr))
						RefundFailedRequestBilling(c, info, apiErr)
						select {
						case <-refunded:
						case <-time.After(5 * time.Second):
							t.Fatal("refund did not finish")
						}
						require.NoError(t, db.Callback().Update().Remove(callback))
					} else {
						require.Nil(t, apiErr)
						assert.False(t, info.Billing.NeedsRefund())
						require.NoError(t, info.Billing.Settle(tc.want))
					}
					require.NoError(t, db.First(&user, user.Id).Error)
					require.NoError(t, db.First(&token, token.Id).Error)
					require.NoError(t, db.First(&channel, channel.Id).Error)
					assert.Equal(t, 2000000-tc.want, user.Quota)
					assert.Equal(t, 2000000-tc.want, token.RemainQuota)
					assert.Equal(t, tc.want, user.UsedQuota)
					assert.EqualValues(t, tc.want, channel.UsedQuota)
					var logs int64
					require.NoError(t, db.Model(&model.Log{}).Where("user_id = ?", user.Id).Count(&logs).Error)
					if tc.want == 0 {
						assert.Zero(t, logs)
						assert.Zero(t, user.RequestCount)
					} else {
						assert.EqualValues(t, 1, logs)
						assert.Equal(t, 1, user.RequestCount)
					}
				})
			}
		})
	}
}

// Only keepalives may escape failed attempts; their preludes must never be replayed.
func TestTextResponseKeepaliveRetryDiscardsPreludes(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	for attempt := range 2 {
		finish := guardTextResponse(c)
		helper.SetEventStreamHeaders(c)
		require.NoError(t, helper.StringData(c, fmt.Sprintf(`{"type":"response.created","response":{"id":"failed-%d"}}`, attempt)))
		if attempt == 0 {
			require.NoError(t, helper.PingData(c))
		}
		apiErr := types.NewOpenAIError(fmt.Errorf("attempt failed"), types.ErrorCodeBadResponse, http.StatusBadGateway)
		apiErr = finish(apiErr)
		assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
		assert.False(t, types.IsSkipRetryError(apiErr))
		assert.Equal(t, "retry", service.DecideRelayRetry(c, apiErr, 2).Action)
		assert.Equal(t, ": PING\n\n", recorder.Body.String())
	}

	finish := guardTextResponse(c)
	helper.SetEventStreamHeaders(c)
	require.NoError(t, helper.StringData(c, `{"type":"response.output_text.delta","delta":"answer"}`))
	require.Nil(t, finish(nil))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.NotContains(t, recorder.Body.String(), "failed-")
	assert.Contains(t, recorder.Body.String(), "answer")
}

func TestTextResponseKeepaliveThenPayloadStopsChannelErrorRetry(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	finish := guardTextResponse(c)
	helper.SetEventStreamHeaders(c)
	require.NoError(t, helper.PingData(c))
	require.NoError(t, helper.StringData(c, `{"type":"response.output_text.delta","delta":"answer"}`))
	apiErr := finish(types.NewOpenAIError(fmt.Errorf("upstream error"), types.ErrorCodeChannelResponseTimeExceeded, http.StatusBadGateway))
	assert.Contains(t, recorder.Body.String(), "answer")
	assert.True(t, types.IsSkipRetryError(apiErr))
	assert.Equal(t, "stop", service.DecideRelayRetry(c, apiErr, 2).Action)
}

func TestTextResponseKeepaliveAfterExistingOutputCannotRetry(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	_, err := c.Writer.Write([]byte("already written"))
	require.NoError(t, err)
	finish := guardTextResponse(c)
	require.NoError(t, helper.PingData(c))
	apiErr := finish(types.NewOpenAIError(fmt.Errorf("attempt failed"), types.ErrorCodeBadResponse, http.StatusBadGateway))
	assert.True(t, types.IsSkipRetryError(apiErr))
}

func TestTextResponseFastErrorPreservesHTTPStatus(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	finish := guardTextResponse(c)
	helper.SetEventStreamHeaders(c)
	apiErr := finish(types.NewOpenAIError(fmt.Errorf("upstream rate limit"), types.ErrorCodeBadResponse, http.StatusTooManyRequests))
	require.False(t, c.Writer.Written())
	c.JSON(apiErr.StatusCode, gin.H{"error": apiErr.ToOpenAIError()})
	assert.Equal(t, http.StatusTooManyRequests, recorder.Code)
	assert.Contains(t, recorder.Header().Get("Content-Type"), "application/json")
}

func TestTextResponseRetryDiscardsPrelude(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("POST", "/", nil)
	first := guardTextResponse(c)
	helper.SetEventStreamHeaders(c)
	require.NoError(t, helper.StringData(c, `{"type":"response.created","response":{"id":"failed-attempt"}}`))
	info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeResponses}
	apiErr := service.ValidateTextOutput(c, info, &dto.Usage{PromptTokens: 100})
	require.NotNil(t, apiErr)
	apiErr.StatusCode = http.StatusOK // A channel status mapping cannot turn this failure back into 200.
	require.Equal(t, http.StatusBadGateway, first(apiErr).StatusCode)
	require.False(t, c.Writer.Written())
	second := guardTextResponse(c)
	helper.SetEventStreamHeaders(c)
	require.NoError(t, helper.StringData(c, `{"type":"response.output_text.delta","delta":"answer"}`))
	require.Nil(t, second(nil))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.NotContains(t, recorder.Body.String(), "failed-attempt")
	assert.Contains(t, recorder.Body.String(), "answer")
}

// Text streams from supported model families settle delivered partial output;
// other models and keepalive-only responses still refund the reservation.

func textResponseAccountingDB(t *testing.T, dialect common.DatabaseType) *gorm.DB {
	t.Helper()
	var driver gorm.Dialector = sqlite.Open(":memory:")
	switch dialect {
	case common.DatabaseTypeMySQL:
		dsn := os.Getenv("TEST_FIXED_MYSQL_DSN")
		if dsn == "" {
			t.Skip("TEST_FIXED_MYSQL_DSN not configured")
		}
		driver = mysql.Open(dsn)
	case common.DatabaseTypePostgreSQL:
		dsn := os.Getenv("TEST_FIXED_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("TEST_FIXED_POSTGRES_DSN not configured")
		}
		driver = postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true})
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMain, oldLog := common.MainDatabaseType(), common.LogDatabaseType()
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(dialect, dialect)
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.SetDatabaseTypes(oldMain, oldLog)
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Channel{}, &model.Log{}, &model.SubscriptionPlan{}, &model.UserSubscription{}, &model.SubscriptionPreConsumeRecord{}))
	query := "select version()"
	if dialect == common.DatabaseTypeSQLite {
		query = "select sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(query).Scan(&version).Error)
	t.Logf("database: %s", version)
	return db
}

type cancelAfterTextResponseWriter struct {
	gin.ResponseWriter
	cancel context.CancelFunc
}

func (w *cancelAfterTextResponseWriter) cancelAfterWrite(data string) {
	if strings.Contains(data, "partial answer") {
		w.cancel()
	}
}

func (w *cancelAfterTextResponseWriter) Write(data []byte) (int, error) {
	n, err := w.ResponseWriter.Write(data)
	w.cancelAfterWrite(string(data))
	return n, err
}

func (w *cancelAfterTextResponseWriter) WriteString(data string) (int, error) {
	n, err := w.ResponseWriter.WriteString(data)
	w.cancelAfterWrite(data)
	return n, err
}

type failAfterTextResponseWriter struct {
	gin.ResponseWriter
	cancel context.CancelFunc
	needle string
}

func (w *failAfterTextResponseWriter) Write(data []byte) (int, error) {
	if strings.Contains(string(data), w.needle) {
		if w.cancel != nil {
			w.cancel()
		}
		return 0, io.ErrClosedPipe
	}
	return w.ResponseWriter.Write(data)
}

func (w *failAfterTextResponseWriter) WriteString(data string) (int, error) {
	return w.Write([]byte(data))
}

// Exercise real reservation and settlement for wallet and subscription funding.
func TestTextResponseTruncatedStreamSettlement(t *testing.T) {
	oldRedis, oldBatch := common.RedisEnabled, common.BatchUpdateEnabled
	common.RedisEnabled, common.BatchUpdateEnabled = false, false
	t.Cleanup(func() { common.RedisEnabled, common.BatchUpdateEnabled = oldRedis, oldBatch })
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 5
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	for _, dialect := range []common.DatabaseType{common.DatabaseTypeSQLite, common.DatabaseTypeMySQL, common.DatabaseTypePostgreSQL} {
		t.Run(string(dialect), func(t *testing.T) {
			db := textResponseAccountingDB(t, dialect)
			for _, preference := range []string{"wallet_only", "subscription_only"} {
				for _, ending := range []string{"eof", "read_error", "downstream_cancel", "target_partial", "keepalive_only", "client_cancel_partial", "responses_cancel_partial", "responses_cancel_write_error_partial", "responses_cancel_write_error_without_context", "responses_cancel_drain_usage", "responses_cancel_drain_complete", "responses_cancel_no_output", "client_cancel_no_output", "client_cancel_drain_partial", "client_cancel_drain_usage", "client_cancel_write_error_partial"} {
					t.Run(preference+"/"+ending, func(t *testing.T) {
						key := preference + "_" + ending
						isResponsesCancel := strings.HasPrefix(ending, "responses_cancel_")
						isClientCancel := strings.HasPrefix(ending, "client_cancel_") || isResponsesCancel
						mappedModelName := "deepseek-v3"
						if ending == "target_partial" || ending == "keepalive_only" {
							mappedModelName = "gpt-4o"
						} else if isClientCancel {
							mappedModelName = "claude-opus-5-5"
						}
						user := model.User{Username: key, Quota: 2000000, Status: common.UserStatusEnabled}
						require.NoError(t, db.Create(&user).Error)
						token := model.Token{UserId: user.Id, Key: key, Name: key, RemainQuota: 2000000, Status: common.TokenStatusEnabled}
						require.NoError(t, db.Create(&token).Error)
						channel := model.Channel{Name: key, Key: "unused", Status: common.ChannelStatusEnabled}
						require.NoError(t, db.Create(&channel).Error)
						plan := model.SubscriptionPlan{Title: key}
						sub := model.UserSubscription{}
						if preference == "subscription_only" {
							require.NoError(t, db.Create(&plan).Error)
							sub = model.UserSubscription{UserId: user.Id, PlanId: plan.Id, AmountTotal: 2000000, AmountUsed: 123, Status: "active", EndTime: common.GetTimestamp() + 3600}
							require.NoError(t, db.Create(&sub).Error)
						}
						t.Cleanup(func() {
							require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.Log{}).Error)
							require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.SubscriptionPreConsumeRecord{}).Error)
							if sub.Id != 0 {
								require.NoError(t, db.Delete(&sub).Error)
								require.NoError(t, db.Delete(&plan).Error)
								model.InvalidateSubscriptionPlanCache(plan.Id)
							}
							require.NoError(t, db.Unscoped().Delete(&token).Error)
							require.NoError(t, db.Unscoped().Delete(&user).Error)
							require.NoError(t, db.Unscoped().Delete(&channel).Error)
						})
						recorder := httptest.NewRecorder()
						c, _ := gin.CreateTestContext(recorder)
						c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
						info := &relaycommon.RelayInfo{
							UserId: user.Id, TokenId: token.Id, TokenKey: token.Key, ForcePreConsume: true, RequestId: key,
							UserSetting: dto.UserSetting{BillingPreference: preference}, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channel.Id, UpstreamModelName: mappedModelName},
							RelayMode: relayconstant.RelayModeChatCompletions, RelayFormat: types.RelayFormatOpenAI,
							OriginModelName: "truncated-refund-test", UsingGroup: "default", UserGroup: "default",
							StartTime: time.Now(), IsStream: true, DisablePing: true,
							PriceData:             hosttypes.PriceData{GroupRatioInfo: hosttypes.GroupRatioInfo{GroupRatio: 1}},
							TieredBillingSnapshot: &billingexpr.BillingSnapshot{BillingMode: "tiered_expr", ExprString: "p * 2 + c * 4", ExprHash: billingexpr.ExprHashString("p * 2 + c * 4"), QuotaPerUnit: common.QuotaPerUnit, GroupRatio: 1},
						}
						if isClientCancel {
							info.ClaudeConvertInfo = &relaycommon.ClaudeConvertInfo{}
						}
						if isResponsesCancel {
							info.RelayMode = relayconstant.RelayModeResponses
							info.RelayFormat = types.RelayFormatOpenAIResponses
							c.Request.URL.Path = "/v1/responses"
						}
						info.UpstreamModelName = mappedModelName
						info.SetEstimatePromptTokens(100)
						require.Nil(t, service.PreConsumeBilling(c, 5000, info))
						require.True(t, info.Billing.NeedsRefund())
						if sub.Id != 0 {
							require.NoError(t, db.First(&sub, sub.Id).Error)
							require.EqualValues(t, 5123, sub.AmountUsed)
						}
						const claudeResponsesMessageStart = `data: {"type":"message_start","message":{"id":"msg_1","role":"assistant","model":"claude-opus-5-5","usage":{"input_tokens":100,"output_tokens":0}}}` + "\n\n"
						const claudeResponsesTextBlockStart = `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n"
						const claudeResponsesPartialDelta = `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello partial answer"}}` + "\n\n"
						claudeResponsesTailDelta := `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" never delivered ` + strings.Repeat("upstream tail ", 30) + `"}}` + "\n\n"
						const claudeResponsesUsageDelta = `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":11}}` + "\n\n"
						var body string
						var drainAfterCancel string
						switch ending {
						case "keepalive_only":
							body = "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n"
						case "target_partial":
							body = "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello\"}}]}\n\n" +
								"data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\" world\"}}],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":0,\"total_tokens\":100}}\n\n"
						case "responses_cancel_partial":
							body = claudeResponsesMessageStart + claudeResponsesTextBlockStart + claudeResponsesPartialDelta
							drainAfterCancel = claudeResponsesTailDelta
						case "responses_cancel_write_error_partial", "responses_cancel_write_error_without_context":
							body = claudeResponsesMessageStart + claudeResponsesTextBlockStart + claudeResponsesPartialDelta + claudeResponsesTailDelta
						case "responses_cancel_drain_usage":
							body = claudeResponsesMessageStart + claudeResponsesTextBlockStart + claudeResponsesPartialDelta
							drainAfterCancel = claudeResponsesTailDelta + claudeResponsesUsageDelta
						case "responses_cancel_drain_complete":
							body = claudeResponsesMessageStart + claudeResponsesTextBlockStart + claudeResponsesPartialDelta
							drainAfterCancel = claudeResponsesTailDelta + claudeResponsesUsageDelta + "data: {\"type\":\"message_stop\"}\n\n"
						case "responses_cancel_no_output":
							body = claudeResponsesMessageStart
						case "client_cancel_partial":
							body = "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"role\":\"assistant\",\"model\":\"claude-opus-5-5\",\"usage\":{\"input_tokens\":100,\"output_tokens\":0}}}\n\n" +
								"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n" +
								"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello partial answer\"}}\n\n"
						case "client_cancel_no_output":
							body = "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"role\":\"assistant\",\"model\":\"claude-opus-5-5\",\"usage\":{\"input_tokens\":100,\"output_tokens\":0}}}\n\n"
						case "client_cancel_drain_partial":
							body = "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"role\":\"assistant\",\"model\":\"claude-opus-5-5\",\"usage\":{\"input_tokens\":100,\"output_tokens\":0}}}\n\n" +
								"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hello partial answer\"}}\n\n" +
								"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\" never delivered " + strings.Repeat("upstream tail ", 30) + "\"}}\n\n"
						case "client_cancel_write_error_partial":
							body = "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"role\":\"assistant\",\"model\":\"claude-opus-5-5\",\"usage\":{\"input_tokens\":100,\"output_tokens\":0}}}\n\n" +
								"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hello partial answer\"}}\n\n" +
								"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\" never delivered " + strings.Repeat("upstream tail ", 30) + "\"}}\n\n"
						case "client_cancel_drain_usage":
							body = "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"role\":\"assistant\",\"model\":\"claude-opus-5-5\",\"usage\":{\"input_tokens\":100,\"output_tokens\":0}}}\n\n" +
								"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hello partial answer\"}}\n\n" +
								"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\" never delivered " + strings.Repeat("upstream tail ", 30) + "\"}}\n\n" +
								"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":11}}\n\n"
						default:
							body = "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello\"}}]}\n\n" +
								"data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\" world\"}}],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":10,\"total_tokens\":110}}\n\n"
						}
						var responseBody io.ReadCloser = io.NopCloser(strings.NewReader(body))
						if ending == "read_error" {
							responseBody = io.NopCloser(io.MultiReader(strings.NewReader(body), failedStreamReader{}))
						}
						if ending == "downstream_cancel" {
							ctx, cancel := context.WithCancel(c.Request.Context())
							c.Request = c.Request.WithContext(ctx)
							cancel()
						}
						if ending == "client_cancel_no_output" || ending == "responses_cancel_no_output" {
							ctx, cancel := context.WithCancel(c.Request.Context())
							c.Request = c.Request.WithContext(ctx)
							cancel()
						}
						if isClientCancel && ending != "client_cancel_no_output" && ending != "responses_cancel_no_output" {
							ctx, cancel := context.WithCancel(c.Request.Context())
							c.Request = c.Request.WithContext(ctx)
							if ending == "client_cancel_write_error_partial" || ending == "responses_cancel_write_error_partial" || ending == "responses_cancel_write_error_without_context" {
								writerCancel := cancel
								if ending == "responses_cancel_write_error_without_context" {
									writerCancel = nil
								}
								c.Writer = &failAfterTextResponseWriter{ResponseWriter: c.Writer, cancel: writerCancel, needle: "never delivered"}
							} else {
								c.Writer = &cancelAfterTextResponseWriter{ResponseWriter: c.Writer, cancel: cancel}
							}
							t.Cleanup(cancel)
							if ending != "responses_cancel_write_error_without_context" {
								pipeReader, pipeWriter := io.Pipe()
								responseBody = pipeReader
								go func() {
									_, _ = io.WriteString(pipeWriter, body)
									<-ctx.Done()
									if drainAfterCancel != "" {
										_, _ = io.WriteString(pipeWriter, drainAfterCancel)
									}
									_ = pipeWriter.Close()
								}()
							}
						}
						finish := guardTextResponse(c)
						if ending == "keepalive_only" {
							helper.SetEventStreamHeaders(c)
							require.NoError(t, helper.PingData(c))
						}
						resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: responseBody}
						var usage *dto.Usage
						var apiErr *types.NewAPIError
						if isResponsesCancel {
							usage, apiErr = claude.ClaudeResponsesStreamHandler(c, resp, info)
						} else if isClientCancel {
							usage, apiErr = claude.ClaudeStreamHandler(c, resp, info)
						} else {
							usage, apiErr = openai.OaiStreamHandler(c, info, resp)
						}

						if ending == "responses_cancel_partial" || ending == "responses_cancel_write_error_partial" || ending == "responses_cancel_write_error_without_context" {
							assert.NotContains(t, recorder.Body.String(), "never delivered")
							assert.NotContains(t, recorder.Body.String(), "upstream tail")
						}
						if ending == "target_partial" || ending == "keepalive_only" || isClientCancel {
							settleInterruptedTextResponse(c, info, mappedModelName, usage, apiErr)
						}
						if ending == "responses_cancel_drain_complete" && apiErr == nil {
							require.Nil(t, ConsumeResponsesQuota(c, info, usage))
						}
						apiErr = finish(apiErr)
						wantCharge := 0
						if ending == "responses_cancel_drain_complete" {
							require.NotNil(t, info.StreamStatus.Diagnostics)
							assert.True(t, info.StreamStatus.Diagnostics.DrainedAfterClientGone)
							assert.True(t, info.StreamStatus.Diagnostics.TerminalEventSeen)
							require.Nil(t, apiErr)
							require.NotNil(t, usage)
							assert.Equal(t, 11, usage.CompletionTokens)
							require.NotNil(t, usage.BillingUsage)
							assert.False(t, usage.BillingUsage.Estimated)
							assert.False(t, info.Billing.NeedsRefund())
							require.NoError(t, db.First(&token, token.Id).Error)
							wantCharge = 2000000 - token.RemainQuota
							assert.Positive(t, wantCharge)
							assert.Less(t, wantCharge, 5000)
						} else if ending == "downstream_cancel" {
							require.Nil(t, apiErr)
							require.NotNil(t, usage)
							require.Nil(t, service.PostTextConsumeQuota(c, info, usage, nil))
							wantCharge = 120
							assert.False(t, info.Billing.NeedsRefund())
						} else if ending == "target_partial" || (isClientCancel && ending != "client_cancel_no_output" && ending != "responses_cancel_no_output") {
							require.NotNil(t, apiErr)
							require.Equal(t, service.ErrorCodeStreamIncomplete, apiErr.GetErrorCode())
							if isClientCancel && ending != "client_cancel_no_output" && ending != "responses_cancel_no_output" {
								require.NotNil(t, info.StreamStatus.Diagnostics)
								if ending == "responses_cancel_write_error_without_context" {
									assert.True(t, info.StreamStatus.Diagnostics.ClientGoneAt.IsZero())
								} else {
									assert.False(t, info.StreamStatus.Diagnostics.ClientGoneAt.IsZero())
								}
								if isResponsesCancel {
									assert.False(t, info.StreamStatus.Diagnostics.TerminalEventSeen)
									switch ending {
									case "responses_cancel_partial", "responses_cancel_drain_usage":
										assert.True(t, info.StreamStatus.Diagnostics.DrainedAfterClientGone)
									}
								}
								require.NotNil(t, usage)
								assert.Positive(t, usage.CompletionTokens)
								require.NotNil(t, usage.BillingUsage)
								if ending == "client_cancel_drain_usage" || ending == "responses_cancel_drain_usage" {
									assert.Equal(t, 11, usage.CompletionTokens, "the upstream usage delta must override any estimate")
									assert.False(t, usage.BillingUsage.Estimated)
								} else {
									assert.True(t, usage.BillingUsage.Estimated)
								}
								if ending == "client_cancel_write_error_partial" {
									assert.Equal(t, service.EstimateTokenByModel(mappedModelName, "hello partial answer"), usage.CompletionTokens,
										"an output frame whose downstream write failed must not be charged")
								}
								if ending == "client_cancel_drain_partial" || ending == "responses_cancel_partial" || ending == "responses_cancel_write_error_partial" || ending == "responses_cancel_write_error_without_context" {
									assert.Equal(t, service.EstimateTokenByModel(mappedModelName, "hello partial answer"), usage.CompletionTokens,
										"text consumed only from the upstream drain after disconnect must not be charged")
								}
							}
							assert.Equal(t, http.StatusOK, recorder.Code, "the already committed stream status must remain 200")
							assert.True(t, types.IsSkipRetryError(apiErr), "delivered output must prevent retry")
							assert.False(t, info.Billing.NeedsRefund(), "the delivered partial output must settle the reservation")
							require.NoError(t, db.First(&token, token.Id).Error)
							wantCharge = 2000000 - token.RemainQuota
							assert.Positive(t, wantCharge)
							assert.Less(t, wantCharge, 5000, "settle only the estimated usage, not the full reservation")
							// Settlement is terminal: the common failure path can run more than once
							// without refunding an already charged partial response.
							assert.Same(t, apiErr, RefundFailedRequestBilling(c, info, apiErr))
							RefundFailedRequestBilling(c, info, apiErr)
						} else {
							require.NotNil(t, apiErr)
							require.Equal(t, service.ErrorCodeStreamIncomplete, apiErr.GetErrorCode())
							if ending == "keepalive_only" {
								assert.Equal(t, http.StatusOK, recorder.Code)
								assert.False(t, types.IsSkipRetryError(apiErr), "keepalive alone must not be charged or suppress retry")
							}
							refunded := make(chan struct{}, 1)
							require.NoError(t, db.Callback().Update().After("gorm:commit_or_rollback_transaction").Register("stream_refund", func(tx *gorm.DB) {
								if tx.Statement.Table == "tokens" && tx.Error == nil {
									select {
									case refunded <- struct{}{}:
									default:
									}
								}
							}))
							require.Same(t, apiErr, RefundFailedRequestBilling(c, info, apiErr))
							RefundFailedRequestBilling(c, info, apiErr)
							select {
							case <-refunded:
							case <-time.After(5 * time.Second):
								t.Fatal("refund did not finish")
							}
							require.NoError(t, db.Callback().Update().Remove("stream_refund"))
						}
						require.NoError(t, db.First(&user, user.Id).Error)
						require.NoError(t, db.First(&token, token.Id).Error)
						assert.Equal(t, 2000000-wantCharge, token.RemainQuota)
						assert.Equal(t, wantCharge, user.UsedQuota)
						if sub.Id != 0 {
							require.NoError(t, db.First(&sub, sub.Id).Error)
							assert.EqualValues(t, 123+wantCharge, sub.AmountUsed)
							assert.Equal(t, 2000000, user.Quota, "subscription must not charge the wallet")
							var record model.SubscriptionPreConsumeRecord
							require.NoError(t, db.Where("request_id = ?", info.RequestId).First(&record).Error)
							if wantCharge == 0 {
								assert.Equal(t, "refunded", record.Status)
							} else {
								assert.Equal(t, "settled", record.Status)
							}
						} else {
							assert.Equal(t, 2000000-wantCharge, user.Quota)
						}
						if wantCharge == 0 {
							var logs int64
							require.NoError(t, db.Model(&model.Log{}).Where("user_id = ?", user.Id).Count(&logs).Error)
							assert.Zero(t, logs)
							assert.Zero(t, user.RequestCount)
						}
					})
				}
			}
		})
	}
}

// A truncated stream must fail before any terminal frame reaches the client: a
// [DONE] followed by an error makes clients close the response as successful.
func TestTextResponseTruncatedStreamFailsBeforeTerminalFrame(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service.InitTokenEncoders()
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 5
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	cases := []struct {
		name    string
		body    string
		model   string
		mode    int
		format  types.RelayFormat
		handler func(*gin.Context, *relaycommon.RelayInfo, *http.Response) (*dto.Usage, *types.NewAPIError)
	}{
		{
			name:    "openai chat",
			model:   "gpt-6.2-sol",
			mode:    relayconstant.RelayModeChatCompletions,
			format:  types.RelayFormatOpenAI,
			handler: openai.OaiStreamHandler,
			// Two deltas: the chat handler sends each chunk one event late, so the
			// first answer fragment must reach the client before the truncation.
			body: "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\" world\"}}]}\n\n",
		},
		{
			name:    "openai responses",
			model:   "proxy/gpt-6.2-sol",
			mode:    relayconstant.RelayModeResponses,
			format:  types.RelayFormatOpenAIResponses,
			handler: openai.OaiResponsesStreamHandler,
			body:    "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n",
		},
		{
			name:   "claude",
			model:  "claude-opus-5-5",
			format: types.RelayFormatClaude,
			handler: func(c *gin.Context, i *relaycommon.RelayInfo, r *http.Response) (*dto.Usage, *types.NewAPIError) {
				return claude.ClaudeStreamHandler(c, r, i)
			},
			body: "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"role\":\"assistant\",\"usage\":{\"input_tokens\":100,\"output_tokens\":0}}}\n\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n",
		},
		{
			name:   "gemini",
			model:  "gemini-2.5-flash",
			mode:   relayconstant.RelayModeGemini,
			format: types.RelayFormatGemini,
			handler: func(c *gin.Context, i *relaycommon.RelayInfo, r *http.Response) (*dto.Usage, *types.NewAPIError) {
				return gemini.GeminiChatStreamHandler(c, i, r)
			},
			body: "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hello\"}]}}],\"usageMetadata\":{\"promptTokenCount\":100,\"candidatesTokenCount\":0,\"totalTokenCount\":100}}\n\n",
		},
		{
			name:    "grok chat",
			model:   "proxy/grok-4.1-fast",
			mode:    relayconstant.RelayModeChatCompletions,
			format:  types.RelayFormatOpenAI,
			handler: openai.OaiStreamHandler,
			body:    "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\" world\"}}]}\n\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{
				RelayMode: tc.mode, RelayFormat: tc.format, IsStream: true, DisablePing: true,
				ChannelMeta:       &relaycommon.ChannelMeta{UpstreamModelName: tc.model},
				ClaudeConvertInfo: &relaycommon.ClaudeConvertInfo{},
			}
			info.UpstreamModelName = tc.model
			info.SetEstimatePromptTokens(100)
			finish := guardTextResponse(c)
			require.NoError(t, helper.PingData(c))

			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(tc.body))}
			usage, apiErr := tc.handler(c, info, resp)
			apiErr = finish(apiErr)

			require.NotNil(t, apiErr)
			assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
			assert.Equal(t, service.ErrorCodeStreamIncomplete, apiErr.GetErrorCode())
			require.NotNil(t, usage)
			assert.Positive(t, usage.CompletionTokens)

			// The output the client already received is preserved, but no terminal
			// frame was appended, so clients cannot treat the reply as complete.
			body := recorder.Body.String()
			assert.Contains(t, body, "hello")
			assert.NotContains(t, body, "[DONE]")
			assert.NotContains(t, body, "message_stop")

			assert.True(t, info.StreamStatus.ProtocolIncomplete())
			assert.False(t, info.StreamStatus.IsNormalEnd())
			assert.Equal(t, relaycommon.IncompleteReasonMissingTerminal, info.StreamStatus.IncompleteReason())
		})
	}
}

func TestTextResponsePreservesNonGenerationBilling(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	for _, mode := range []int{relayconstant.RelayModeEmbeddings, relayconstant.RelayModeModerations, relayconstant.RelayModeRerank, relayconstant.RelayModeAlphaSearch, relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeAudioSpeech} {
		require.Nil(t, service.ValidateTextOutput(c, &relaycommon.RelayInfo{RelayMode: mode}, &dto.Usage{PromptTokens: 100}))
	}
	info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeGemini, Request: &dto.GeminiEmbeddingRequest{}}
	require.Nil(t, service.ValidateTextOutput(c, info, &dto.Usage{PromptTokens: 100}))
	info = &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeResponses, ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{BuiltInTools: map[string]*relaycommon.BuildInToolInfo{dto.BuildInToolImageGeneration: {CallCount: 1}}}}
	require.Nil(t, service.ValidateTextOutput(c, info, &dto.Usage{PromptTokens: 100}))
}

func TestTextResponseEstimatesDeliveredOutput(t *testing.T) {
	for _, message := range []string{`{"role":"assistant","content":"hello"}`, `{"role":"assistant","reasoning_content":"thinking"}`, `{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{}"}}]}`} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
		info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeChatCompletions, RelayFormat: types.RelayFormatOpenAI, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-4o"}}
		body := `{"choices":[{"message":` + message + `,"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":0,"total_tokens":100}}`
		resp := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
		usage, err := openai.OpenaiHandler(c, info, resp)
		require.Nil(t, err)
		require.NotNil(t, usage)
		assert.Positive(t, usage.CompletionTokens)
		assert.Equal(t, 100, usage.PromptTokens)
		assert.Equal(t, usage.PromptTokens+usage.CompletionTokens, usage.TotalTokens)
		assert.Equal(t, http.StatusOK, recorder.Code)
	}
}

func TestTextResponseProtocolCompletion(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 5
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	chatText := "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello\"}}]}\n\n"
	chatStop := "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":3,\"total_tokens\":5}}\n\n"
	responsesText := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n"
	responsesDone := "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":2,\"output_tokens\":3,\"total_tokens\":5}}}\n\n"
	for _, tc := range []struct {
		name, body string
		mode       int
		format     types.RelayFormat
		handler    func(*gin.Context, *relaycommon.RelayInfo, *http.Response) (*dto.Usage, *types.NewAPIError)
		choices    int
		incomplete bool
	}{
		{"chat finish reason without DONE", chatText + chatStop, relayconstant.RelayModeChatCompletions, types.RelayFormatOpenAI, openai.OaiStreamHandler, 1, false},
		{"chat converted to responses without DONE", chatText + chatStop, relayconstant.RelayModeResponses, types.RelayFormatOpenAIResponses, openai.OaiChatToResponsesStreamHandler, 1, false},
		{"tool finish converted to responses", "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"lookup\",\"arguments\":\"{}\"}}]}}]}\n\n" + strings.ReplaceAll(chatStop, "\"stop\"", "\"tool_calls\""), relayconstant.RelayModeResponses, types.RelayFormatOpenAIResponses, openai.OaiChatToResponsesStreamHandler, 1, false},
		{"unfinished second choice", chatText + "data: {\"choices\":[{\"index\":1,\"delta\":{\"content\":\"pending\"}}]}\n\n" + chatStop, relayconstant.RelayModeChatCompletions, types.RelayFormatOpenAI, openai.OaiStreamHandler, 2, true},
		{"missing requested second choice", chatText + chatStop, relayconstant.RelayModeChatCompletions, types.RelayFormatOpenAI, openai.OaiStreamHandler, 2, true},
		{"responses converted to chat without DONE", responsesText + responsesDone, relayconstant.RelayModeChatCompletions, types.RelayFormatOpenAI, openai.OaiResponsesToChatStreamHandler, 1, false},
		{"responses bare DONE is insufficient", responsesText + "data: [DONE]\n\n", relayconstant.RelayModeResponses, types.RelayFormatOpenAIResponses, openai.OaiResponsesStreamHandler, 1, true},
		{"foreign message_stop cannot complete chat", chatText + "data: {\"type\":\"message_stop\"}\n\n", relayconstant.RelayModeChatCompletions, types.RelayFormatOpenAI, openai.OaiStreamHandler, 1, true},
		{"legitimate responses output limit", responsesText + "data: {\"type\":\"response.incomplete\",\"response\":{\"status\":\"incomplete\",\"incomplete_details\":{\"reason\":\"max_output_tokens\"},\"usage\":{\"input_tokens\":2,\"output_tokens\":3,\"total_tokens\":5}}}\n\n", relayconstant.RelayModeResponses, types.RelayFormatOpenAIResponses, openai.OaiResponsesStreamHandler, 1, false},
		{"gemini finish reason at EOF", "data: {\"candidates\":[{\"index\":0,\"content\":{\"parts\":[{\"text\":\"hello\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":2,\"candidatesTokenCount\":3,\"totalTokenCount\":5}}\n\n", relayconstant.RelayModeGemini, types.RelayFormatGemini, gemini.GeminiChatStreamHandler, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			info := &relaycommon.RelayInfo{
				RelayMode: tc.mode, RelayFormat: tc.format, IsStream: true, DisablePing: true,
				ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-4o"},
				Request:     &dto.GeneralOpenAIRequest{N: &tc.choices},
			}
			info.SetEstimatePromptTokens(2)
			finish := guardTextResponse(c)
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(tc.body))}
			usage, apiErr := tc.handler(c, info, resp)
			apiErr = finish(apiErr)
			if tc.incomplete {
				require.NotNil(t, apiErr)
				assert.Equal(t, service.ErrorCodeStreamIncomplete, apiErr.GetErrorCode())
				assert.Equal(t, perfmetrics.OutcomeFailure, perfmetrics.ClassifyRelayOutcome(c.Request.Context(), info, apiErr))
				return
			}
			require.Nil(t, apiErr)
			require.NotNil(t, usage)
			assert.Positive(t, usage.CompletionTokens)
			assert.Equal(t, perfmetrics.OutcomeSuccess, perfmetrics.ClassifyRelayOutcome(c.Request.Context(), info, apiErr))
		})
	}
}

func TestTextResponseTerminalBeforeTransportFailure(t *testing.T) {
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 1
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })

	responsesText := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n"
	responsesCompleted := "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":2,\"output_tokens\":3,\"total_tokens\":5}}}\n\n"
	responsesInProgress := "data: {\"type\":\"response.in_progress\",\"response\":{\"status\":\"in_progress\",\"usage\":{\"input_tokens\":2,\"output_tokens\":3,\"total_tokens\":5}}}\n\n"
	chatText := "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello\"}}]}\n\n"
	chatFinished := "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":3,\"total_tokens\":5}}\n\n"
	claudeText := "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"role\":\"assistant\",\"model\":\"claude-test\",\"usage\":{\"input_tokens\":2,\"output_tokens\":0}}}\n\n" +
		"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n" +
		"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":3}}\n\n"
	claudeStop := "data: {\"type\":\"message_stop\"}\n\n"
	claudeHandler := func(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
		return claude.ClaudeStreamHandler(c, resp, info)
	}
	claudeResponsesHandler := func(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
		return claude.ClaudeResponsesStreamHandler(c, resp, info)
	}

	for _, tc := range []struct {
		name, body  string
		format      types.RelayFormat
		handler     func(*gin.Context, *relaycommon.RelayInfo, *http.Response) (*dto.Usage, *types.NewAPIError)
		wantOutcome relaycommon.ResponseOutcome
		wantFailure relaycommon.StreamEndReason
		stall       bool
	}{
		{name: "responses completed then reset", body: responsesText + responsesCompleted, format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "responses done alias then reset", body: responsesText + strings.ReplaceAll(responsesCompleted, "response.completed", "response.done"), format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "responses completion without status", body: responsesText + strings.ReplaceAll(responsesCompleted, `"status":"completed",`, ""), format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "responses converted to chat", body: responsesText + responsesCompleted, format: types.RelayFormatOpenAI, handler: openai.OaiResponsesToChatStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "responses converted to claude", body: responsesText + responsesCompleted, format: types.RelayFormatClaude, handler: openai.OaiResponsesToChatStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "responses converted to gemini", body: responsesText + responsesCompleted, format: types.RelayFormatGemini, handler: openai.OaiResponsesToChatStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "claude completed then reset", body: claudeText + claudeStop, format: types.RelayFormatClaude, handler: claudeHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "claude converted to responses", body: claudeText + claudeStop, format: types.RelayFormatOpenAIResponses, handler: claudeResponsesHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "chat DONE then reset", body: chatText + chatFinished + "data: [DONE]\n\n", format: types.RelayFormatOpenAI, handler: openai.OaiStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "chat bare DONE then reset", body: chatText + chatFinished + "[DONE]\n\n", format: types.RelayFormatOpenAI, handler: openai.OaiStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "foreign claude event cannot cut off chat usage", body: chatText + claudeStop + chatFinished + "data: [DONE]\n\n", format: types.RelayFormatOpenAI, handler: openai.OaiStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "foreign responses event cannot cut off chat usage", body: chatText + responsesCompleted + chatFinished + "data: [DONE]\n\n", format: types.RelayFormatOpenAI, handler: openai.OaiStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "foreign claude event cannot cut off responses", body: responsesText + claudeStop + responsesCompleted, format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted},
		{name: "completed response does not wait for EOF", body: responsesText + responsesCompleted, format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted, stall: true},
		{name: "responses usage without terminal still fails", body: responsesText + responsesInProgress, format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantFailure: relaycommon.StreamEndReasonScannerErr},
		{name: "claude usage without terminal still fails", body: claudeText, format: types.RelayFormatClaude, handler: claudeHandler, wantFailure: relaycommon.StreamEndReasonScannerErr},
		{name: "chat finish reason retains transport failures", body: chatText + chatFinished, format: types.RelayFormatOpenAI, handler: openai.OaiStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted, wantFailure: relaycommon.StreamEndReasonScannerErr},
		{name: "gemini finish reason retains transport failures", body: "data: {\"candidates\":[{\"index\":0,\"content\":{\"parts\":[{\"text\":\"hello\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":2,\"candidatesTokenCount\":3,\"totalTokenCount\":5}}\n\n", format: types.RelayFormatGemini, handler: gemini.GeminiChatStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted, wantFailure: relaycommon.StreamEndReasonScannerErr},
		{name: "failed response remains failure", body: responsesText + strings.ReplaceAll(responsesCompleted, "completed", "failed"), format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantOutcome: relaycommon.ResponseOutcomeFailed, wantFailure: relaycommon.StreamEndReasonScannerErr},
		{name: "cancelled response remains cancelled", body: responsesText + strings.ReplaceAll(responsesCompleted, "completed", "cancelled"), format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCancelled, wantFailure: relaycommon.StreamEndReasonScannerErr},
		{name: "canceled alias remains cancelled", body: responsesText + strings.ReplaceAll(responsesCompleted, "response.completed", "response.canceled"), format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCancelled, wantFailure: relaycommon.StreamEndReasonScannerErr},
		{name: "done with failed status still fails", body: responsesText + strings.ReplaceAll(strings.ReplaceAll(responsesCompleted, "response.completed", "response.done"), `"status":"completed"`, `"status":"failed"`), format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantOutcome: relaycommon.ResponseOutcomeFailed, wantFailure: relaycommon.StreamEndReasonScannerErr},
		{name: "completion with timeout status still fails", body: responsesText + strings.ReplaceAll(responsesCompleted, `"status":"completed"`, `"status":"incomplete","incomplete_details":{"reason":"timeout"}`), format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantOutcome: relaycommon.ResponseOutcomeIncomplete, wantFailure: relaycommon.StreamEndReasonScannerErr},
		{name: "completion without response still fails", body: responsesText + "data: {\"type\":\"response.completed\"}\n\n", format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantOutcome: relaycommon.ResponseOutcomeCompleted, wantFailure: relaycommon.StreamEndReasonScannerErr},
		{name: "DONE prefix cannot complete chat", body: chatText + "data: [DONE]garbage\n\n", format: types.RelayFormatOpenAI, handler: openai.OaiStreamHandler, wantFailure: relaycommon.StreamEndReasonScannerErr},
		{name: "responses idle timeout still fails", body: responsesText + responsesInProgress, format: types.RelayFormatOpenAIResponses, handler: openai.OaiResponsesStreamHandler, wantFailure: relaycommon.StreamEndReasonTimeout, stall: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader, writer := io.Pipe()
			t.Cleanup(func() {
				_ = reader.Close()
				_ = writer.Close()
			})
			go func() {
				_, _ = io.WriteString(writer, tc.body)
				if !tc.stall {
					_ = writer.CloseWithError(fmt.Errorf("stream error: stream ID 15; INTERNAL_ERROR; received from peer"))
				}
			}()
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			info := &relaycommon.RelayInfo{
				RelayMode: relayconstant.RelayModeResponses, RelayFormat: tc.format, IsStream: true, DisablePing: true,
				ChannelMeta:       &relaycommon.ChannelMeta{UpstreamModelName: "gpt-4o"},
				ClaudeConvertInfo: &relaycommon.ClaudeConvertInfo{},
			}
			info.SetEstimatePromptTokens(2)
			finish := guardTextResponse(c)
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: reader}

			usage, apiErr := tc.handler(c, info, resp)
			apiErr = finish(apiErr)

			require.NotNil(t, info.StreamStatus)
			require.NotNil(t, info.StreamStatus.Diagnostics)
			assert.Equal(t, string(tc.wantOutcome), info.StreamStatus.ResponseOutcome())
			failure, _ := info.StreamStatus.TransportFailure()
			assert.Equal(t, tc.wantFailure, failure)
			if tc.wantFailure != relaycommon.StreamEndReasonNone {
				require.NotNil(t, apiErr)
				require.NotNil(t, usage, "partial usage is returned only for the interrupted-settlement path")
				assert.GreaterOrEqual(t, usage.CompletionTokens, 0)
				validationErr := service.ValidateTextOutput(c, info, usage)
				require.NotNil(t, validationErr, "normal settlement must still reject an interrupted stream")
				assert.Equal(t, service.ErrorCodeStreamIncomplete, validationErr.GetErrorCode())
				assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
				assert.Equal(t, service.ErrorCodeStreamIncomplete, apiErr.GetErrorCode())
				assert.False(t, info.StreamStatus.IsNormalEnd())
				assert.True(t, types.IsSkipRetryError(apiErr), "delivered output must not be replayed")
				assert.Equal(t, perfmetrics.OutcomeFailure, perfmetrics.ClassifyRelayOutcome(c.Request.Context(), info, apiErr))
				assert.NotContains(t, recorder.Body.String(), "[DONE]\n\n", "no synthetic success terminal after failure")
				return
			}
			require.Nil(t, apiErr)
			require.NotNil(t, usage)
			assert.Equal(t, 2, usage.PromptTokens)
			assert.Equal(t, 3, usage.CompletionTokens)
			assert.Equal(t, 5, usage.TotalTokens)
			assert.Contains(t, recorder.Body.String(), "hello")
			assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
			assert.True(t, info.StreamStatus.IsNormalEnd())
			assert.NoError(t, info.StreamStatus.Diagnostics.UpstreamReadError)
			assert.Equal(t, perfmetrics.OutcomeSuccess, perfmetrics.ClassifyRelayOutcome(c.Request.Context(), info, apiErr))
		})
	}
}

type failedStreamReader struct{ panicOnRead bool }

func (r failedStreamReader) Read(_ []byte) (int, error) {
	if r.panicOnRead {
		panic("test upstream reader panic")
	}
	return 0, io.ErrUnexpectedEOF
}

func TestTextResponseStreamTransportFailures(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 1
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	body := "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello\"}}]}\n\n" +
		"data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\" world\"}}],\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":3,\"total_tokens\":5}}\n\n"
	for _, reason := range []relaycommon.StreamEndReason{relaycommon.StreamEndReasonScannerErr, relaycommon.StreamEndReasonPanic, relaycommon.StreamEndReasonTimeout} {
		t.Run(string(reason), func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeChatCompletions, RelayFormat: types.RelayFormatOpenAI, IsStream: true, DisablePing: true, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-4o"}}
			info.SetEstimatePromptTokens(2)
			var reader io.ReadCloser = io.NopCloser(io.MultiReader(strings.NewReader(body), failedStreamReader{panicOnRead: reason == relaycommon.StreamEndReasonPanic}))
			if reason == relaycommon.StreamEndReasonTimeout {
				pipe, writer := io.Pipe()
				reader = pipe
				go func() { _, _ = io.WriteString(writer, body) }()
				t.Cleanup(func() { _ = writer.Close() })
			}
			finish := guardTextResponse(c)
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: reader}
			usage, apiErr := openai.OaiStreamHandler(c, info, resp)
			apiErr = finish(apiErr)
			require.NotNil(t, apiErr)
			require.NotNil(t, usage)
			assert.Positive(t, usage.CompletionTokens)
			validationErr := service.ValidateTextOutput(c, info, usage)
			require.NotNil(t, validationErr, "normal settlement must still reject a transport failure")
			assert.Equal(t, service.ErrorCodeStreamIncomplete, validationErr.GetErrorCode())
			assert.Equal(t, service.ErrorCodeStreamIncomplete, apiErr.GetErrorCode())
			assert.Equal(t, reason, info.StreamStatus.EndReason)
			assert.Contains(t, recorder.Body.String(), "hello")
			assert.NotContains(t, recorder.Body.String(), "[DONE]")
			assert.True(t, types.IsSkipRetryError(apiErr), "partial output must never be replayed")
			assert.Equal(t, perfmetrics.OutcomeFailure, perfmetrics.ClassifyRelayOutcome(c.Request.Context(), info, apiErr))
		})
	}
}

func TestTextResponseTruncatedMappingPreservesRetry(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 5
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeResponses, RelayFormat: types.RelayFormatOpenAIResponses, IsStream: true, DisablePing: true, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-4o"}}
	finish := guardTextResponse(c)
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: {\"type\":\"response.created\",\"response\":{\"id\":\"failed-attempt\"}}\n\n"))}
	_, apiErr := openai.OaiResponsesStreamHandler(c, info, resp)
	require.NotNil(t, apiErr)
	service.ResetStatusCode(apiErr, "{\"502\":200}")
	apiErr = finish(apiErr)
	assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
	assert.False(t, c.Writer.Written())
	assert.Empty(t, recorder.Body.String())
	assert.Equal(t, "retry", service.DecideRelayRetry(c, apiErr, 2).Action)
}

type keepaliveIdleConnection struct {
	net.Conn
	idleTimeout time.Duration
}

func (c keepaliveIdleConnection) Read(p []byte) (int, error) {
	_ = c.Conn.SetReadDeadline(time.Now().Add(c.idleTimeout))
	return c.Conn.Read(p)
}

func TestGuardedResponsesKeepaliveWithIdleTimeout(t *testing.T) {
	cases := []struct {
		name                   string
		path                   string
		userAgent              string
		ping                   string
		configuredInterval     int
		idleTimeout            time.Duration
		headerDelay            time.Duration
		retryBeforeHeaders     bool
		beforeHeaderHeartbeats int
		afterHeaderHeartbeats  int
	}{
		{"headers before first heartbeat", "/v1/responses", "Codex Desktop/test", "event: ping\ndata: {\"type\":\"ping\"}\n\n", 1, 1400 * time.Millisecond, 850 * time.Millisecond, false, 0, 2},
		{"headers after heartbeats", "/v1/responses", "Codex Desktop/test", "event: ping\ndata: {\"type\":\"ping\"}\n\n", 1, 1400 * time.Millisecond, 850 * time.Millisecond, false, 2, 2},
		{"generic responses with configured interval", "/v1/responses", "generic-client", ": PING\n\n", 3, 4500 * time.Millisecond, 2550 * time.Millisecond, false, 1, 1},
		{"generic chat with configured interval", "/v1/chat/completions", "another-client", ": PING\n\n", 3, 4500 * time.Millisecond, 2550 * time.Millisecond, false, 1, 1},
		{"retry before first heartbeat", "/v1/responses", "generic-client", ": PING\n\n", 1, 1400 * time.Millisecond, 850 * time.Millisecond, true, 1, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			service.InitHttpClient()
			oldTimeout := constant.StreamingTimeout
			constant.StreamingTimeout = 15
			t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
			settings := operation_setting.GetGeneralSetting()
			oldEnabled, oldInterval := settings.PingIntervalEnabled, settings.PingIntervalSeconds
			t.Cleanup(func() { settings.PingIntervalEnabled, settings.PingIntervalSeconds = oldEnabled, oldInterval })
			settings.PingIntervalEnabled = true
			settings.PingIntervalSeconds = tc.configuredInterval
			releaseHeaders := make(chan struct{})
			releaseBody := make(chan struct{})
			scannerStarted := make(chan struct{})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Has("first-attempt") {
					timer := time.NewTimer(tc.headerDelay)
					defer timer.Stop()
					select {
					case <-timer.C:
						w.WriteHeader(http.StatusServiceUnavailable)
					case <-r.Context().Done():
					}
					return
				}
				if tc.beforeHeaderHeartbeats == 0 {
					timer := time.NewTimer(tc.headerDelay)
					defer timer.Stop()
					select {
					case <-timer.C:
					case <-r.Context().Done():
						return
					}
				} else {
					select {
					case <-releaseHeaders:
					case <-r.Context().Done():
						return
					}
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-Codex-Turn-State", "test-turn-state")
				w.Header().Set("X-Reasoning-Included", "true")
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				select {
				case <-releaseBody:
					_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"upstream-completed\"}\n\n")
				case <-r.Context().Done():
				}
			}))
			gin.SetMode(gin.TestMode)
			engine := gin.New()
			engine.POST(tc.path, func(c *gin.Context) {
				finish := guardTextResponse(c)
				defer func() { finish(nil) }()
				req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, upstream.URL, strings.NewReader("{}"))
				if err != nil {
					c.AbortWithStatus(http.StatusInternalServerError)
					return
				}
				info := &relaycommon.RelayInfo{IsStream: true, ChannelMeta: &relaycommon.ChannelMeta{}}
				if tc.retryBeforeHeaders {
					firstReq, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, upstream.URL+"?first-attempt=1", strings.NewReader("{}"))
					if err != nil {
						c.AbortWithStatus(http.StatusInternalServerError)
						return
					}
					firstResp, err := channel.DoRequest(c, firstReq, info)
					if err != nil {
						c.AbortWithStatus(http.StatusBadGateway)
						return
					}
					_ = firstResp.Body.Close()
					if firstResp.StatusCode != http.StatusServiceUnavailable {
						c.AbortWithStatus(http.StatusBadGateway)
						return
					}
				}
				resp, err := channel.DoRequest(c, req, info)
				if err != nil {
					c.AbortWithStatus(http.StatusBadGateway)
					return
				}
				defer resp.Body.Close()
				close(scannerStarted)
				helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
					if err := helper.StringData(c, data); err != nil {
						sr.Stop(err)
					}
				})
			})
			gateway := httptest.NewServer(engine)
			headersReleased, bodyReleased := tc.beforeHeaderHeartbeats == 0, false
			t.Cleanup(func() {
				if !headersReleased {
					close(releaseHeaders)
				}
				if !bodyReleased {
					close(releaseBody)
				}
				gateway.Close()
				upstream.Close()
			})
			transport := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				conn, err := (&net.Dialer{}).DialContext(ctx, network, addr)
				if err != nil {
					return nil, err
				}
				return keepaliveIdleConnection{Conn: conn, idleTimeout: tc.idleTimeout}, nil
			}}
			t.Cleanup(transport.CloseIdleConnections)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, gateway.URL+tc.path, strings.NewReader("{}"))
			require.NoError(t, err)
			req.Header.Set("User-Agent", tc.userAgent)
			resp, err := (&http.Client{Transport: transport}).Do(req)
			require.NoError(t, err, "client should receive bytes before the downstream idle timeout")
			defer resp.Body.Close()
			if tc.beforeHeaderHeartbeats == 0 {
				assert.Equal(t, "test-turn-state", resp.Header.Get("X-Codex-Turn-State"))
				assert.Equal(t, "true", resp.Header.Get("X-Reasoning-Included"))
			} else {
				assert.Empty(t, resp.Header.Get("X-Codex-Turn-State"))
				assert.Empty(t, resp.Header.Get("X-Reasoning-Included"))
			}
			for range tc.beforeHeaderHeartbeats {
				ping := make([]byte, len(tc.ping))
				_, err = io.ReadFull(resp.Body, ping)
				require.NoError(t, err, "each heartbeat must arrive before the downstream idle timeout")
				require.Equal(t, tc.ping, string(ping))
			}
			if tc.beforeHeaderHeartbeats > 0 {
				// Release headers late in a heartbeat interval while the client is waiting.
				headerTimer := time.AfterFunc(tc.headerDelay, func() { close(releaseHeaders) })
				headersReleased = true
				t.Cleanup(func() {
					if headerTimer.Stop() {
						close(releaseHeaders)
					}
				})
			}
			for range tc.afterHeaderHeartbeats {
				ping := make([]byte, len(tc.ping))
				_, err = io.ReadFull(resp.Body, ping)
				require.NoError(t, err, "heartbeats must continue while waiting for upstream stream data")
				require.Equal(t, tc.ping, string(ping))
			}
			select {
			case <-scannerStarted:
			case <-ctx.Done():
				t.Fatal("gateway did not begin scanning the upstream stream")
			}
			close(releaseBody)
			bodyReleased = true
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.Contains(t, string(body), "upstream-completed")
		})
	}
}

type textDiagnosticsProbeWriter struct {
	gin.ResponseWriter
	captured chan struct{}
}

func (w *textDiagnosticsProbeWriter) TextResponseDiagnostics() relaycommon.TextResponseDiagnostics {
	snapshot := w.ResponseWriter.(interface {
		TextResponseDiagnostics() relaycommon.TextResponseDiagnostics
	}).TextResponseDiagnostics()
	select {
	case w.captured <- struct{}{}:
	default:
	}
	return snapshot
}

func TestTextResponseDisconnectDiagnosticsPreserveSnapshot(t *testing.T) {
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
	for _, withOutput := range []bool{false, true} {
		t.Run(fmt.Sprintf("output=%t", withOutput), func(t *testing.T) {
			clientCtx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader("private request body")).WithContext(clientCtx)
			finish := guardTextResponse(c)
			captured := make(chan struct{}, 1)
			c.Writer = &textDiagnosticsProbeWriter{ResponseWriter: c.Writer, captured: captured}
			reader, upstream := io.Pipe()
			defer upstream.Close()
			info := &relaycommon.RelayInfo{StartTime: time.Now(), IsStream: true, DisablePing: true, ChannelMeta: &relaycommon.ChannelMeta{}}
			handled := make(chan error, 16)
			finished := make(chan struct{})
			go func() {
				defer close(finished)
				helper.StreamScannerHandler(c, &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: reader}, info, func(data string, _ *helper.StreamResult) {
					handled <- helper.StringData(c, data)
				})
			}()
			_, err := io.WriteString(upstream, "data: {\"type\":\"response.created\",\"response\":{\"secret\":\"private response body\"}}\n\n")
			require.NoError(t, err)
			select {
			case err := <-handled:
				require.NoError(t, err)
			case <-time.After(5 * time.Second):
				t.Fatal("prelude was not handled")
			}
			if withOutput {
				_, err = io.WriteString(upstream, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"private output\"}\n\n")
				require.NoError(t, err)
				select {
				case err := <-handled:
					require.NoError(t, err)
				case <-time.After(5 * time.Second):
					t.Fatal("output was not handled")
				}
			}
			cancel()
			select {
			case <-captured:
			case <-time.After(5 * time.Second):
				t.Fatal("disconnect snapshot was not captured")
			}
			for range 9 {
				_, err = io.WriteString(upstream, "data: {\"type\":\"response.in_progress\"}\n\n")
				require.NoError(t, err)
			}
			_, err = io.WriteString(upstream, "data: [DONE]\n\n")
			require.NoError(t, err)
			select {
			case <-finished:
			case <-time.After(5 * time.Second):
				t.Fatal("stream did not finish after upstream terminal")
			}
			require.NotNil(t, finish(types.NewOpenAIError(io.EOF, types.ErrorCodeBadResponse, http.StatusBadGateway)))
			other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 1, 0, 1)
			var logged map[string]any
			require.NoError(t, common.UnmarshalJsonStr(other.JSONString(), &logged))
			admin, ok := logged["admin_info"].(map[string]any)
			require.True(t, ok)
			diagnostics, ok := admin["request_diagnostics"].(map[string]any)
			require.True(t, ok)
			first, ok := diagnostics["first_upstream_event"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "response.created", first["type"])
			atDisconnect, ok := diagnostics["upstream_events_at_client_gone"].([]any)
			require.True(t, ok)
			require.NotEmpty(t, atDisconnect)
			assert.Equal(t, "response.created", atDisconnect[0].(map[string]any)["type"])
			recent, ok := diagnostics["recent_upstream_events"].([]any)
			require.True(t, ok)
			require.Len(t, recent, 8)
			assert.Equal(t, "[DONE]", recent[len(recent)-1].(map[string]any)["type"])
			assert.NotEqual(t, "response.created", recent[0].(map[string]any)["type"])
			assert.Contains(t, diagnostics, "text_response", "final diagnostics survive restoring the original response writer")
			snapshot, ok := diagnostics["text_response_at_client_gone"].(map[string]any)
			require.True(t, ok)
			assert.NotEmpty(t, snapshot["snapshot_at"])
			if withOutput {
				assert.Equal(t, float64(0), snapshot["buffered_bytes"])
				assert.NotEmpty(t, snapshot["first_output_observed_at"])
				assert.NotEmpty(t, snapshot["first_output_write_completed_at"])
			} else {
				assert.Greater(t, snapshot["buffered_bytes"].(float64), float64(0))
				assert.NotContains(t, snapshot, "first_output_observed_at")
				assert.NotContains(t, snapshot, "first_output_write_completed_at")
			}
			assert.NotContains(t, logged, "request_diagnostics")
			assert.NotContains(t, other.JSONString(), "private request body")
			assert.NotContains(t, other.JSONString(), "private response body")
			assert.NotContains(t, other.JSONString(), "private output")
		})
	}
}

type textDiagnosticsFailureWriter struct {
	gin.ResponseWriter
	short bool
}

func (w *textDiagnosticsFailureWriter) Write(p []byte) (int, error) {
	if w.short {
		return len(p) - 1, nil
	}
	return 0, io.ErrClosedPipe
}

func TestTextResponseDiagnosticsFailedOutputWrite(t *testing.T) {
	for _, short := range []bool{false, true} {
		t.Run(fmt.Sprintf("short=%t", short), func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			c.Writer = &textDiagnosticsFailureWriter{ResponseWriter: c.Writer, short: short}
			finish := guardTextResponse(c)
			defer finish(types.NewOpenAIError(io.EOF, types.ErrorCodeBadResponse, http.StatusBadGateway))
			c.Writer.Header().Set("Content-Type", "text/event-stream")
			_, err := c.Writer.Write([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"output\"}\n\n"))
			require.Error(t, err)
			snapshot := c.Writer.(interface {
				TextResponseDiagnostics() relaycommon.TextResponseDiagnostics
			}).TextResponseDiagnostics()
			assert.False(t, snapshot.FirstOutputObservedAt.IsZero())
			assert.True(t, snapshot.FirstOutputWrittenAt.IsZero())
		})
	}
}

type textDiagnosticsBlockingWriter struct {
	gin.ResponseWriter
	entered chan struct{}
	proceed chan struct{}
}

func (w *textDiagnosticsBlockingWriter) Write(p []byte) (int, error) {
	close(w.entered)
	<-w.proceed
	return w.ResponseWriter.Write(p)
}

func TestTextResponseDiagnosticsWhileOutputWriteBlocked(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	blocked := &textDiagnosticsBlockingWriter{ResponseWriter: c.Writer, entered: make(chan struct{}), proceed: make(chan struct{})}
	c.Writer = blocked
	finish := guardTextResponse(c)
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	writer := c.Writer
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(blocked.proceed) }) }
	defer release()
	defer func() { release(); finish(nil) }()
	written := make(chan error, 1)
	go func() {
		_, err := writer.Write([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"output\"}\n\n"))
		written <- err
	}()
	select {
	case <-blocked.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("downstream write did not start")
	}
	captured := make(chan relaycommon.TextResponseDiagnostics, 1)
	go func() {
		captured <- writer.(interface {
			TextResponseDiagnostics() relaycommon.TextResponseDiagnostics
		}).TextResponseDiagnostics()
	}()
	select {
	case snapshot := <-captured:
		assert.False(t, snapshot.FirstOutputObservedAt.IsZero())
		assert.True(t, snapshot.FirstOutputWrittenAt.IsZero())
		assert.Positive(t, snapshot.BufferedBytes)
	case <-time.After(5 * time.Second):
		t.Fatal("diagnostics blocked behind the downstream write")
	}
	release()
	select {
	case err := <-written:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("downstream write did not finish")
	}
}

func TestTextResponseSlowFirstOutputRetainsDiagnostics(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	finish := guardTextResponse(c)
	defer finish(nil)
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	start := time.Now().Add(-11 * time.Second)
	info := &relaycommon.RelayInfo{StartTime: start, FirstResponseTime: start.Add(time.Second), IsStream: true, ChannelMeta: &relaycommon.ChannelMeta{}}
	_, err := c.Writer.Write([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"output\"}\n\n"))
	require.NoError(t, err)
	other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 1, 0, 1)
	var logged map[string]any
	require.NoError(t, common.UnmarshalJsonStr(other.JSONString(), &logged))
	admin := logged["admin_info"].(map[string]any)
	diagnostics, ok := admin["request_diagnostics"].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, diagnostics["slow_stages"], "downstream_first_output")
	text, ok := diagnostics["text_response"].(map[string]any)
	require.True(t, ok)
	assert.NotEmpty(t, text["first_output_write_completed_at"])
	assert.NotContains(t, logged, "request_diagnostics")
}
