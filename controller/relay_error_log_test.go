package controller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func setupRelayErrorLogDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	gin.SetMode(gin.TestMode)
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousRedisEnabled := common.RedisEnabled
	previousMainDatabaseType := common.MainDatabaseType()
	previousLogDatabaseType := common.LogDatabaseType()
	previousErrorLogEnabled := constant.ErrorLogEnabled

	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, database.AutoMigrate(&model.User{}, &model.Log{}, &model.Channel{}))
	model.DB, model.LOG_DB = database, database
	common.RedisEnabled = false
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	constant.ErrorLogEnabled = true
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.RedisEnabled = previousRedisEnabled
		common.SetDatabaseTypes(previousMainDatabaseType, previousLogDatabaseType)
		constant.ErrorLogEnabled = previousErrorLogEnabled
		require.NoError(t, sqlDB.Close())
	})

	return database
}

func TestProcessChannelErrorUsesSnapshotWithoutLeakingChannelMetadata(t *testing.T) {
	database := setupRelayErrorLogDatabase(t)

	require.NoError(t, database.Create(&model.User{Id: 7, Username: "log-owner", Group: "default"}).Error)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Set("id", 7)
	ctx.Set("username", "log-owner")
	ctx.Set("token_name", "test-token")
	ctx.Set("token_id", 11)
	ctx.Set("original_model", "gpt-test")
	ctx.Set("group", "default")
	ctx.Set("channel_id", 202)
	ctx.Set("channel_name", "mutable-context-channel")
	ctx.Set("channel_type", 9)
	ctx.Set("use_channel", []string{"101"})
	common.SetContextKey(ctx, constant.ContextKeyRequestStartTime, time.Now().Add(-time.Second))

	channelSnapshot := types.ChannelError{
		ChannelId:   101,
		ChannelType: 1,
		ChannelName: "snapshot-channel",
		AutoBan:     false,
	}
	apiErr := types.NewOpenAIError(errors.New("upstream failed"), types.ErrorCodeBadResponseStatusCode, http.StatusBadGateway)

	processChannelError(ctx, channelSnapshot, apiErr, nil)

	var stored model.Log
	require.NoError(t, database.First(&stored).Error)
	assert.Equal(t, channelSnapshot.ChannelId, stored.ChannelId)
	storedOther, err := common.StrToMap(stored.Other)
	require.NoError(t, err)
	assert.Equal(t, float64(http.StatusBadGateway), storedOther["status_code"])
	for _, key := range []string{"channel_id", "channel_name", "channel_type"} {
		assert.NotContains(t, storedOther, key)
	}
	adminInfo, ok := storedOther["admin_info"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"101"}, adminInfo["use_channel"])

	logs, total, err := model.GetUserLogs(7, model.LogTypeError, 0, 0, "", "", 0, 10, "", "", "")
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, logs, 1)
	assert.Equal(t, channelSnapshot.ChannelId, logs[0].ChannelId)
	assert.Empty(t, logs[0].ChannelName)
	userOther, err := common.StrToMap(logs[0].Other)
	require.NoError(t, err)
	assert.NotContains(t, userOther, "admin_info")
	for _, key := range []string{"channel_id", "channel_name", "channel_type"} {
		assert.NotContains(t, userOther, key)
	}
}

func billingRelayTestError(cause error) *types.NewAPIError {
	apiErr := types.WithOpenAIError(types.OpenAIError{
		Message: "计费服务暂时不可用，请稍后重试",
		Type:    "server_error",
		Code:    string(service.BillingTemporarilyUnavailable),
	}, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	apiErr.Err = cause
	return apiErr
}

func TestRespondRelayErrorBillingUnavailable(t *testing.T) {
	for _, test := range []struct {
		name           string
		format         types.RelayFormat
		streamWritten  bool
		streamPrepared bool
		claude         bool
		responses      bool
	}{
		{name: "openai http", format: types.RelayFormatOpenAI},
		{name: "claude http", format: types.RelayFormatClaude, claude: true},
		{name: "openai uncommitted sse", format: types.RelayFormatOpenAI, streamPrepared: true},
		{name: "claude uncommitted sse", format: types.RelayFormatClaude, streamPrepared: true, claude: true},
		{name: "openai committed sse", format: types.RelayFormatOpenAI, streamWritten: true},
		{name: "responses committed sse", format: types.RelayFormatOpenAIResponses, streamWritten: true},
		{name: "codex responses committed sse", format: types.RelayFormatOpenAIResponses, streamWritten: true, responses: true},
		{name: "claude committed sse", format: types.RelayFormatClaude, streamWritten: true, claude: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			path := "/v1/chat/completions"
			if test.format == types.RelayFormatOpenAIResponses {
				path = "/v1/responses"
			}
			ctx.Request = httptest.NewRequest(http.MethodPost, path, nil)
			if test.responses {
				ctx.Request.Header.Set("User-Agent", "Codex Desktop/test")
			}
			ctx.Set(common.RequestIdKey, "billing-response-id")
			cause := fmt.Errorf("SELECT * FROM subscriptions WHERE password='secret-credential': %w", context.DeadlineExceeded)
			apiErr := billingRelayTestError(cause)
			const initialEvent = "event: ping\ndata: {}\n\n"
			if test.streamWritten || test.streamPrepared {
				ctx.Header("Content-Type", "text/event-stream; charset=utf-8")
			}
			if test.streamWritten {
				ctx.Status(http.StatusOK)
				_, err := ctx.Writer.WriteString(initialEvent)
				require.NoError(t, err)
				ctx.Writer.Flush()
			}

			respondRelayError(ctx, test.format, nil, apiErr)

			message := common.MessageWithRequestId("计费服务暂时不可用，请稍后重试", "billing-response-id")
			var expected string
			if test.claude {
				expected = fmt.Sprintf(`{"type":"error","error":{"type":"api_error","message":%q}}`, message)
			} else if test.responses {
				expected = fmt.Sprintf(`{"type":"response.failed","response":{"status":"failed","error":{"message":%q,"type":"server_error","param":"","code":"billing_temporarily_unavailable"}}}`, message)
			} else if test.format == types.RelayFormatOpenAIResponses && test.streamWritten {
				expected = fmt.Sprintf(`{"type":"error","code":"billing_temporarily_unavailable","message":%q,"param":"","error":{"message":%q,"type":"server_error","param":"","code":"billing_temporarily_unavailable"}}`, message, message)
			} else {
				expected = fmt.Sprintf(`{"error":{"message":%q,"type":"server_error","param":"","code":"billing_temporarily_unavailable"}}`, message)
			}
			body := recorder.Body.String()
			if test.streamWritten {
				assert.Equal(t, http.StatusOK, recorder.Code)
				assert.Empty(t, recorder.Result().Header.Get("Retry-After"))
				assert.Empty(t, ctx.Writer.Header().Get("Retry-After"), "committed headers must remain unchanged")
				assert.Equal(t, "text/event-stream; charset=utf-8", recorder.Header().Get("Content-Type"))
				event := "error"
				if test.responses {
					event = "response.failed"
				}
				eventPrefix := "event: " + event + "\ndata: "
				require.True(t, strings.HasPrefix(body, initialEvent+eventPrefix))
				assert.Equal(t, 1, strings.Count(body, initialEvent), "must not replay prior output")
				assert.Equal(t, 1, strings.Count(body, "event: "+event+"\n"))
				body = strings.TrimSuffix(strings.TrimPrefix(body, initialEvent+eventPrefix), "\n\n")
			} else {
				assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
				assert.Equal(t, "2", recorder.Header().Get("Retry-After"))
				assert.Contains(t, recorder.Header().Get("Content-Type"), "application/json")
			}
			assert.JSONEq(t, expected, body)
			assert.NotContains(t, recorder.Body.String(), "SELECT")
			assert.NotContains(t, recorder.Body.String(), "secret-credential")
			assert.ErrorIs(t, apiErr, context.DeadlineExceeded, "response decoration must preserve the underlying cause")
			assert.Equal(t, "计费服务暂时不可用，请稍后重试", apiErr.ToOpenAIError().Message)
		})
	}
}

func TestRespondRelayErrorAfterPartialStreamKeepsHTTPStatusAndEndsWithError(t *testing.T) {
	for _, test := range []struct {
		name    string
		format  types.RelayFormat
		partial string
	}{
		{name: "openai", format: types.RelayFormatOpenAI, partial: `data: {"choices":[{"delta":{"content":"partial"}}]}` + "\n\n"},
		{name: "claude", format: types.RelayFormatClaude, partial: "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"partial\"}}\n\n"},
		{name: "responses", format: types.RelayFormatOpenAIResponses, partial: "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			ctx.Header("Content-Type", "text/event-stream; charset=utf-8")
			ctx.Status(http.StatusOK)
			_, err := ctx.Writer.WriteString(test.partial)
			require.NoError(t, err)
			ctx.Writer.Flush()

			apiErr := types.NewOpenAIError(errors.New("upstream stream interrupted"), service.ErrorCodeStreamIncomplete, http.StatusBadGateway)
			respondRelayError(ctx, test.format, nil, apiErr)

			body := recorder.Body.String()
			assert.Equal(t, http.StatusOK, recorder.Code)
			assert.Contains(t, body, "partial")
			assert.Contains(t, body, "event: error\n")
			assert.NotContains(t, body, "[DONE]")
			assert.NotContains(t, body, "message_stop")
			assert.NotContains(t, body, "response.completed")
		})
	}
}

func TestRespondRelayErrorAddsRequestIDToProtocolMessage(t *testing.T) {
	for _, test := range []struct {
		name   string
		format types.RelayFormat
		apiErr *types.NewAPIError
	}{
		{name: "openai", format: types.RelayFormatOpenAI, apiErr: types.WithOpenAIError(types.OpenAIError{Message: "upstream unavailable", Type: "server_error", Code: "upstream_unavailable"}, http.StatusBadGateway)},
		{name: "claude", format: types.RelayFormatClaude, apiErr: types.WithClaudeError(types.ClaudeError{Message: "upstream unavailable", Type: "api_error"}, http.StatusBadGateway)},
		{name: "openai error on claude", format: types.RelayFormatClaude, apiErr: types.WithOpenAIError(types.OpenAIError{Message: "upstream unavailable", Type: "server_error", Code: "upstream_unavailable"}, http.StatusBadGateway)},
		{name: "claude error on openai", format: types.RelayFormatOpenAI, apiErr: types.WithClaudeError(types.ClaudeError{Message: "upstream unavailable", Type: "api_error"}, http.StatusBadGateway)},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Set(common.RequestIdKey, "protocol-error-id")
			test.apiErr.Err = fmt.Errorf("private storage diagnostic: %w", context.DeadlineExceeded)
			respondRelayError(ctx, test.format, nil, test.apiErr)
			var payload map[string]any
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
			protocolError, ok := payload["error"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "upstream unavailable (request id: protocol-error-id)", protocolError["message"])
			assert.Empty(t, recorder.Header().Get("Retry-After"))
			assert.Equal(t, http.StatusBadGateway, recorder.Code)
			assert.ErrorIs(t, test.apiErr, context.DeadlineExceeded)
			assert.NotContains(t, recorder.Body.String(), "private storage diagnostic")
		})
	}
}

func TestRespondRelayErrorExplainsOversizedRequestBody(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Set(common.RequestIdKey, "body-too-large-id")

	apiErr := types.NewErrorWithStatusCode(
		fmt.Errorf("request body exceeds 32 MiB: %w", common.ErrRequestBodyTooLarge),
		types.ErrorCodeReadRequestBodyFailed,
		http.StatusRequestEntityTooLarge,
		types.ErrOptionWithSkipRetry(),
	)
	respondRelayError(ctx, types.RelayFormatOpenAI, nil, apiErr)

	var payload struct {
		Error types.OpenAIError `json:"error"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	assert.Equal(t, http.StatusRequestEntityTooLarge, recorder.Code)
	assert.Equal(t, string(types.ErrorCodeReadRequestBodyFailed), payload.Error.Code)
	assert.Contains(t, payload.Error.Message, "request body exceeds 32 MiB")
	assert.Contains(t, payload.Error.Message, "reduce its size and retry")
	assert.Contains(t, payload.Error.Message, "request id: body-too-large-id")
}

func TestChannelSelectionFailureReturnsClientErrorWithoutRelayRetry(t *testing.T) {
	database := setupRelayErrorLogDatabase(t)
	require.NoError(t, database.AutoMigrate(&model.Ability{}))
	previousMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = previousMemoryCacheEnabled })

	selectionErr := errors.New("injected channel selection database failure")
	callbackName := "test:channel_selection_database_error"
	require.NoError(t, database.Callback().Query().Before("gorm:query").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement.Table == "abilities" {
			tx.AddError(selectionErr)
		}
	}))
	t.Cleanup(func() { require.NoError(t, database.Callback().Query().Remove(callbackName)) })

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{
		TokenGroup:      "default",
		OriginModelName: "selection-error-model",
		ChannelMeta:     &relaycommon.ChannelMeta{},
	}
	channel, apiErr := getChannel(ctx, info, &service.RetryParam{
		Ctx:        ctx,
		TokenGroup: "default",
		ModelName:  info.OriginModelName,
		Retry:      common.GetPointer(0),
	})
	assert.Nil(t, channel)
	require.NotNil(t, apiErr)
	assert.Contains(t, apiErr.Error(), selectionErr.Error())
	assert.Equal(t, types.ErrorCodeGetChannelFailed, apiErr.GetErrorCode())
	assert.True(t, types.IsSkipRetryError(apiErr), "local selection failures must not trigger upstream channel retries")
	assert.Equal(t, "stop", service.DecideRelayRetry(ctx, apiErr, 3).Action)

	respondRelayError(ctx, types.RelayFormatOpenAI, nil, apiErr)
	assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	var payload map[string]map[string]any
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	assert.Equal(t, "get_channel_failed", payload["error"]["code"])
	assert.Equal(t, "new_api_error", payload["error"]["type"])
}

func billingFailureLogContext(requestID string) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Set(common.RequestIdKey, requestID)
	ctx.Set("id", 7)
	ctx.Set("username", "log-owner")
	ctx.Set("token_name", "test-token")
	ctx.Set("token_id", 11)
	ctx.Set("original_model", "gpt-test")
	ctx.Set("group", "default")
	ctx.Set("channel_id", 202)
	ctx.Set("auto_ban", true)
	common.SetContextKey(ctx, constant.ContextKeyRequestStartTime, time.Now().Add(-4*time.Second))
	ctx.Set("billing_failure", map[string]any{
		"stage": "token_preconsume", "attempts": 2, "error_kind": "temporary", "compensation": "pending",
		"cause": "SELECT password FROM secrets", "credentials": "secret-credential",
	})
	return ctx, recorder
}

func TestRecordBillingFailureWritesOneLocalLogWithoutChannelHealth(t *testing.T) {
	database := setupRelayErrorLogDatabase(t)
	require.NoError(t, database.Create(&model.Channel{Id: 202, Name: "healthy", Status: common.ChannelStatusEnabled}).Error)
	channelUpdates := 0
	require.NoError(t, database.Callback().Update().Before("gorm:update").Register("test:billing-channel-health", func(tx *gorm.DB) {
		if tx.Statement.Table == "channels" {
			channelUpdates++
		}
	}))
	ctx, _ := billingFailureLogContext("billing-log-id")
	common.SetContextKey(ctx, constant.ContextKeyIsStream, true)
	info := &relaycommon.RelayInfo{RequestId: "billing-log-id", StartTime: time.Now(), UserId: 7}
	apiErr := billingRelayTestError(context.DeadlineExceeded)
	model.BeginRelayErrorLogs(ctx)

	service.RecordBillingFailure(ctx, info, apiErr)
	service.RecordBillingFailure(ctx, info, apiErr)
	service.RecordRequestPolicyTermination(ctx, apiErr)
	model.FlushRelayErrorLogs(ctx, false)

	var stored []model.Log
	require.NoError(t, database.Find(&stored).Error)
	require.Len(t, stored, 1)
	row := stored[0]
	assert.Equal(t, 0, row.ChannelId)
	assert.Equal(t, model.LogTypeError, row.Type)
	assert.Equal(t, "billing-log-id", row.RequestId)
	assert.Equal(t, "gpt-test", row.ModelName)
	assert.Equal(t, 7, row.UserId)
	assert.Equal(t, 11, row.TokenId)
	assert.True(t, row.IsStream)
	assert.False(t, row.HiddenForUser)
	assert.GreaterOrEqual(t, row.UseTime, 4, "latency starts at RequestStartTime, before RelayInfo.StartTime")
	other, err := common.StrToMap(row.Other)
	require.NoError(t, err)
	assert.Equal(t, "local", other["error_source"])
	assert.Equal(t, "billing_temporarily_unavailable", other["error_code"])
	assert.Equal(t, float64(http.StatusServiceUnavailable), other["status_code"])
	admin, ok := other["admin_info"].(map[string]any)
	require.True(t, ok)
	failure, ok := admin["billing_failure"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "token_preconsume", failure["stage"])
	assert.Equal(t, float64(2), failure["attempts"])
	assert.Equal(t, "temporary", failure["error_kind"])
	assert.Equal(t, "pending", failure["compensation"])
	assert.GreaterOrEqual(t, failure["elapsed_ms"].(float64), float64(4000))
	assert.NotContains(t, row.Other+row.Content, "SELECT")
	assert.NotContains(t, row.Other+row.Content, "secret-credential")
	policy := service.RequestPolicy(ctx)
	assert.Zero(t, policy.Attempts)
	events := policy.Events()
	require.Len(t, events, 1)
	assert.Zero(t, events[0].ChannelID)
	assert.Equal(t, "local", events[0].ErrorSource)
	assert.Equal(t, "billing_failure", events[0].Decision.Reason)
	assert.Equal(t, "unchanged", events[0].Health)
	assert.Zero(t, channelUpdates)
	var channel model.Channel
	require.NoError(t, database.First(&channel, 202).Error)
	assert.Equal(t, common.ChannelStatusEnabled, channel.Status)
}

func TestRecordBillingFailureSkipsQuotaCancellationAndRecoveredRetry(t *testing.T) {
	database := setupRelayErrorLogDatabase(t)
	for _, test := range []struct {
		name          string
		apiErr        *types.NewAPIError
		cancelRequest bool
	}{
		{name: "insufficient wallet quota", apiErr: types.NewErrorWithStatusCode(errors.New("quota exhausted"), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden)},
		{name: "insufficient token quota", apiErr: types.NewErrorWithStatusCode(errors.New("quota exhausted"), types.ErrorCodePreConsumeTokenQuotaFailed, http.StatusForbidden)},
		{name: "canceled cause", apiErr: types.NewErrorWithStatusCode(fmt.Errorf("billing: %w", context.Canceled), types.ErrorCodeQueryDataError, 499)},
		{name: "client canceled request", apiErr: billingRelayTestError(context.DeadlineExceeded), cancelRequest: true},
		{name: "successful internal retry leaves metadata", apiErr: nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, _ := billingFailureLogContext("skipped-billing-log")
			if test.cancelRequest {
				requestCtx, cancel := context.WithCancel(ctx.Request.Context())
				cancel()
				ctx.Request = ctx.Request.WithContext(requestCtx)
			}
			service.RecordBillingFailure(ctx, nil, test.apiErr)
			var count int64
			require.NoError(t, database.Model(&model.Log{}).Count(&count).Error)
			assert.Zero(t, count)
			assert.Empty(t, service.RequestPolicy(ctx).Events())
		})
	}
}

func TestRecordBillingFailureKeepsContainerDiagnosticsOnPersistenceFailure(t *testing.T) {
	database := setupRelayErrorLogDatabase(t)
	common.LogWriterMu.Lock()
	previousWriter, previousErrorWriter := gin.DefaultWriter, gin.DefaultErrorWriter
	var output bytes.Buffer
	gin.DefaultWriter, gin.DefaultErrorWriter = &output, &output
	common.LogWriterMu.Unlock()
	t.Cleanup(func() {
		common.LogWriterMu.Lock()
		gin.DefaultWriter, gin.DefaultErrorWriter = previousWriter, previousErrorWriter
		common.LogWriterMu.Unlock()
	})
	require.NoError(t, database.Callback().Create().Before("gorm:create").Register("test:log-sink-unavailable", func(tx *gorm.DB) {
		if tx.Statement.Table == "logs" {
			tx.AddError(errors.New("log sink unavailable"))
		}
	}))
	ctx, _ := billingFailureLogContext("billing-container-id")
	apiErr := billingRelayTestError(errors.New("SELECT password='secret-credential'"))
	service.RecordBillingFailure(ctx, nil, apiErr)
	service.RecordBillingFailure(ctx, nil, apiErr)
	assert.Equal(t, 1, strings.Count(output.String(), "billing failure (channel #0"))
	assert.Contains(t, output.String(), "billing-container-id")
	assert.Contains(t, output.String(), `"stage":"token_preconsume"`)
	assert.Contains(t, output.String(), `"attempts":2`)
	assert.Contains(t, output.String(), `"compensation":"pending"`)
	assert.Contains(t, output.String(), "failed to record log")
	assert.NotContains(t, output.String(), "SELECT")
	assert.NotContains(t, output.String(), "secret-credential")
	var count int64
	require.NoError(t, database.Model(&model.Log{}).Count(&count).Error)
	assert.Zero(t, count)
}

func TestRelayBillingInitializationFailureIsLocal(t *testing.T) {
	database := setupRelayErrorLogDatabase(t)
	oldPrices := ratio_setting.ModelPrice2JSONString()
	oldCountTokens, oldSensitive := constant.CountToken, setting.CheckSensitiveEnabled
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(oldPrices))
		constant.CountToken, setting.CheckSensitiveEnabled = oldCountTokens, oldSensitive
	})
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"billing-controller-regression":0.001}`))
	constant.CountToken, setting.CheckSensitiveEnabled = false, false
	channelOperations := 0
	require.NoError(t, database.Callback().Query().Before("gorm:query").Register("test:billing-init-failure", func(tx *gorm.DB) {
		switch tx.Statement.Table {
		case "users":
			tx.AddError(context.DeadlineExceeded)
		case "channels":
			channelOperations++
		}
	}))
	require.NoError(t, database.Callback().Update().Before("gorm:update").Register("test:billing-init-health", func(tx *gorm.DB) {
		if tx.Statement.Table == "channels" {
			channelOperations++
		}
	}))
	ctx, recorder := billingFailureLogContext("billing-init-id")
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"billing-controller-regression","messages":[{"role":"user","content":"hello"}]}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set("original_model", "billing-controller-regression")
	common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
	common.SetContextKey(ctx, constant.ContextKeyUserSetting, kitdto.UserSetting{BillingPreference: "wallet_only"})
	ctx.Set("billing_failure", nil)
	t.Cleanup(func() { common.CleanupBodyStorage(ctx) })

	Relay(ctx, types.RelayFormatOpenAI)

	assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	assert.Equal(t, "2", recorder.Header().Get("Retry-After"))
	assert.Contains(t, recorder.Body.String(), "server_error")
	assert.Contains(t, recorder.Body.String(), "billing-init-id")
	assert.NotContains(t, recorder.Body.String(), "context deadline exceeded")
	var stored []model.Log
	require.NoError(t, database.Find(&stored).Error)
	require.Len(t, stored, 1)
	assert.Zero(t, stored[0].ChannelId)
	assert.Equal(t, "billing-init-id", stored[0].RequestId)
	assert.GreaterOrEqual(t, stored[0].UseTime, 4)
	other, err := common.StrToMap(stored[0].Other)
	require.NoError(t, err)
	assert.Equal(t, "local", other["error_source"])
	admin, ok := other["admin_info"].(map[string]any)
	require.True(t, ok)
	failure, ok := admin["billing_failure"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "wallet_prepare", failure["stage"])
	assert.NotContains(t, failure, "attempts", "an absent attempt count must stay absent")
	assert.Zero(t, service.RequestPolicy(ctx).Attempts)
	assert.Zero(t, channelOperations, "billing initialization must finish before channel selection")
}
