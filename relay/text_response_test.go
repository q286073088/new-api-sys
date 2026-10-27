package relay

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/relay/channel/claude"
	"github.com/QuantumNous/new-api/relay/channel/gemini"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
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
		// protocol terminal event, which must fail the request and refund it.
		truncated bool
	}{
		{name: "openai role and prompt usage", mode: relayconstant.RelayModeChatCompletions, format: types.RelayFormatOpenAI, handler: openai.OaiStreamHandler, body: "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":0,\"total_tokens\":100}}\n\ndata: [DONE]\n\n"},
		{name: "openai partial output then disconnect", mode: relayconstant.RelayModeChatCompletions, format: types.RelayFormatOpenAI, handler: openai.OaiStreamHandler, body: "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n", output: true, truncated: true},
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
			info.SetEstimatePromptTokens(100)
			finish := guardTextResponse(c)
			require.NoError(t, helper.PingData(c))
			require.False(t, c.Writer.Written(), "keepalive must not commit 200")
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(tc.body))}
			usage, apiErr := tc.handler(c, info, resp)
			apiErr = finish(apiErr)
			if tc.truncated {
				// Output reached the client, so the error frame must still name the
				// truncation instead of the request being billed as a success.
				require.NotNil(t, apiErr)
				assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
				assert.Equal(t, types.ErrorCodeBadResponse, apiErr.GetErrorCode())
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
			assert.False(t, c.Writer.Written())
			assert.Empty(t, recorder.Body.String())
			c.JSON(apiErr.StatusCode, gin.H{"error": apiErr.ToOpenAIError()})
			assert.Equal(t, http.StatusBadGateway, recorder.Code)
			assert.Contains(t, recorder.Header().Get("Content-Type"), "application/json")
			assert.NotContains(t, recorder.Body.String(), "[DONE]")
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
			t.Cleanup(func() { model.DB, model.LOG_DB = oldDB, oldLogDB; common.SetDatabaseTypes(oldMain, oldLog) })
			require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Channel{}, &model.Log{}))
			query := "select version()"
			if dialect == common.DatabaseTypeSQLite {
				query = "select sqlite_version()"
			}
			var version string
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database: %s", version)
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

// A truncated stream must be refunded: the failure happens before settlement, so
// the common failure policy returns the reservation instead of charging for a
// partial answer.
func TestTextResponseTruncatedStreamRefunds(t *testing.T) {
	oldRedis, oldBatch := common.RedisEnabled, common.BatchUpdateEnabled
	common.RedisEnabled, common.BatchUpdateEnabled = false, false
	t.Cleanup(func() { common.RedisEnabled, common.BatchUpdateEnabled = oldRedis, oldBatch })
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 5
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMain, oldLog := common.MainDatabaseType(), common.LogDatabaseType()
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Cleanup(func() { model.DB, model.LOG_DB = oldDB, oldLogDB; common.SetDatabaseTypes(oldMain, oldLog) })
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Channel{}, &model.Log{}))

	user := model.User{Username: "truncated_refund", Quota: 2000000, Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&user).Error)
	token := model.Token{UserId: user.Id, Key: "truncated-refund", Name: "truncated-refund", RemainQuota: 2000000, Status: common.TokenStatusEnabled}
	require.NoError(t, db.Create(&token).Error)
	channel := model.Channel{Name: "truncated-refund", Key: "unused", Status: common.ChannelStatusEnabled}
	require.NoError(t, db.Create(&channel).Error)
	t.Cleanup(func() {
		require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.Log{}).Error)
		require.NoError(t, db.Unscoped().Delete(&token).Error)
		require.NoError(t, db.Unscoped().Delete(&user).Error)
		require.NoError(t, db.Unscoped().Delete(&channel).Error)
	})

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{
		UserId: user.Id, TokenId: token.Id, TokenKey: token.Key, ForcePreConsume: true,
		UserSetting: dto.UserSetting{BillingPreference: "wallet_only"},
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channel.Id},
		RelayMode:   relayconstant.RelayModeChatCompletions, RelayFormat: types.RelayFormatOpenAI,
		OriginModelName: "truncated-refund-test", UsingGroup: "default", UserGroup: "default",
		StartTime: time.Now(), IsStream: true, DisablePing: true,
		PriceData: hosttypes.PriceData{GroupRatioInfo: hosttypes.GroupRatioInfo{GroupRatio: 1}},
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode: "tiered_expr", ExprString: "p * 2 + c * 4",
			ExprHash: billingexpr.ExprHashString("p * 2 + c * 4"), QuotaPerUnit: common.QuotaPerUnit, GroupRatio: 1,
		},
	}
	info.SetEstimatePromptTokens(100)
	require.Nil(t, service.PreConsumeBilling(c, 5000, info))
	require.True(t, info.Billing.NeedsRefund(), "the reservation must exist before the stream starts")

	// Output arrives, then upstream closes the connection without [DONE].
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\" world\"}}]}\n\n")),
	}
	finish := guardTextResponse(c)
	_, apiErr := openai.OaiStreamHandler(c, info, resp)
	apiErr = finish(apiErr)
	require.NotNil(t, apiErr)

	refunded := make(chan struct{}, 1)
	callback := "truncated_refund"
	require.NoError(t, db.Callback().Update().After("gorm:commit_or_rollback_transaction").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "tokens" && tx.Error == nil {
			select {
			case refunded <- struct{}{}:
			default:
			}
		}
	}))
	require.Same(t, apiErr, RefundFailedRequestBilling(c, info, apiErr))
	select {
	case <-refunded:
	case <-time.After(5 * time.Second):
		t.Fatal("refund did not finish")
	}
	require.NoError(t, db.Callback().Update().Remove(callback))

	require.NoError(t, db.First(&user, user.Id).Error)
	require.NoError(t, db.First(&token, token.Id).Error)
	assert.Equal(t, 2000000, user.Quota)
	assert.Equal(t, 2000000, token.RemainQuota)
	assert.Zero(t, user.UsedQuota)
	assert.Zero(t, user.RequestCount)
	var logs int64
	require.NoError(t, db.Model(&model.Log{}).Where("user_id = ?", user.Id).Count(&logs).Error)
	assert.Zero(t, logs, "a refunded truncation must not produce a consume log")
}

// A truncated stream must fail before any terminal frame reaches the client: a
// [DONE] followed by an error makes clients close the response as successful.
func TestTextResponseTruncatedStreamFailsBeforeTerminalFrame(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 5
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	cases := []struct {
		name    string
		body    string
		mode    int
		format  types.RelayFormat
		handler func(*gin.Context, *relaycommon.RelayInfo, *http.Response) (*dto.Usage, *types.NewAPIError)
	}{
		{
			name:    "openai chat",
			mode:    relayconstant.RelayModeChatCompletions,
			format:  types.RelayFormatOpenAI,
			handler: openai.OaiStreamHandler,
			// Two deltas: the chat handler sends each chunk one event late, so the
			// first answer fragment must reach the client before the truncation.
			body: "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\" world\"}}]}\n\n",
		},
		{
			name:    "openai responses",
			mode:    relayconstant.RelayModeResponses,
			format:  types.RelayFormatOpenAIResponses,
			handler: openai.OaiResponsesStreamHandler,
			body:    "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n",
		},
		{
			name:   "claude",
			format: types.RelayFormatClaude,
			handler: func(c *gin.Context, i *relaycommon.RelayInfo, r *http.Response) (*dto.Usage, *types.NewAPIError) {
				return claude.ClaudeStreamHandler(c, r, i)
			},
			body: "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"role\":\"assistant\",\"usage\":{\"input_tokens\":100,\"output_tokens\":0}}}\n\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n",
		},
		{
			name:   "gemini",
			mode:   relayconstant.RelayModeGemini,
			format: types.RelayFormatGemini,
			handler: func(c *gin.Context, i *relaycommon.RelayInfo, r *http.Response) (*dto.Usage, *types.NewAPIError) {
				return gemini.GeminiChatStreamHandler(c, i, r)
			},
			body: "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hello\"}]}}],\"usageMetadata\":{\"promptTokenCount\":100,\"candidatesTokenCount\":10,\"totalTokenCount\":110}}\n\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{
				RelayMode: tc.mode, RelayFormat: tc.format, IsStream: true, DisablePing: true,
				ChannelMeta:       &relaycommon.ChannelMeta{UpstreamModelName: "gpt-4o"},
				ClaudeConvertInfo: &relaycommon.ClaudeConvertInfo{},
			}
			info.SetEstimatePromptTokens(100)
			finish := guardTextResponse(c)
			require.NoError(t, helper.PingData(c))

			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(tc.body))}
			usage, apiErr := tc.handler(c, info, resp)
			apiErr = finish(apiErr)

			require.NotNil(t, apiErr)
			assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
			assert.Equal(t, types.ErrorCodeBadResponse, apiErr.GetErrorCode())
			assert.Nil(t, usage)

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
