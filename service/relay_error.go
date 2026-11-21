package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
)

// DecideRelayRetry is the single retry decision for relay attempts. The reason
// is recorded in the request policy decision events of the log details.
func DecideRelayRetry(c *gin.Context, err *types.NewAPIError, retryTimes int) PolicyDecision {
	if err == nil {
		return PolicyDecision{Action: "stop", Reason: "request_completed", Source: "system"}
	}
	if c != nil && c.Request != nil && c.Request.Context().Err() != nil {
		return PolicyDecision{Action: "stop", Reason: "client_disconnected", Source: "system"}
	}
	if ShouldSkipRetryAfterChannelAffinityFailure(c) {
		source := RequestPolicy(c).SessionModeSource
		if source == "" {
			source = "session_rule"
		}
		return PolicyDecision{Action: "stop", Reason: "strict_session", Source: source}
	}
	if GetChannelConstraints(c).SuppressesRetry() {
		return PolicyDecision{Action: "stop", Reason: "pinned_channel", Source: "channel_constraint"}
	}
	if common.GetContextKeyBool(c, constant.ContextKeyRelayPayloadWritten) {
		return PolicyDecision{Action: "stop", Reason: "response_already_started", Source: "system"}
	}
	if types.IsChannelError(err) {
		return PolicyDecision{Action: "retry", Reason: "channel_error", Source: "system"}
	}
	if types.IsSkipRetryError(err) {
		return PolicyDecision{Action: "stop", Reason: "non_retryable_error", Source: "system"}
	}
	if retryTimes <= 0 {
		return PolicyDecision{Action: "stop", Reason: "attempt_budget_exhausted", Source: "global"}
	}
	code := err.StatusCode
	if code >= 200 && code < 300 {
		return PolicyDecision{Action: "stop", Reason: "system_retry_exclusion", Source: "system"}
	}
	if code < 100 || code > 599 {
		return PolicyDecision{Action: "retry", Reason: "unrecognized_status", Source: "system"}
	}
	if operation_setting.IsAlwaysSkipRetryCode(err.GetErrorCode()) || operation_setting.IsAlwaysSkipRetryStatusCode(code) {
		return PolicyDecision{Action: "stop", Reason: "system_retry_exclusion", Source: "system"}
	}
	if operation_setting.ShouldRetryByStatusCode(code) {
		return PolicyDecision{Action: "retry", Reason: "retry_status_matched", Source: "global"}
	}
	return PolicyDecision{Action: "stop", Reason: "status_not_retryable", Source: "global"}
}

func ShouldRetryRelayError(c *gin.Context, openaiErr *types.NewAPIError, retryTimes int) bool {
	return DecideRelayRetry(c, openaiErr, retryTimes).Action == "retry"
}

func ProcessChannelError(c *gin.Context, channelError types.ChannelError, err *types.NewAPIError, relayInfo *relaycommon.RelayInfo) {
	if err == nil {
		return
	}
	RecordChannelAlertError(c, channelError, err, relayInfo)
	logger.LogError(c, fmt.Sprintf("channel error (channel #%d, status code: %d): %s", channelError.ChannelId, err.StatusCode, common.LocalLogPreview(err.MaskSensitiveErrorWithStatusCode())))
	if ShouldDisableChannel(err) && channelError.AutoBan {
		reason := err.MaskSensitiveErrorWithStatusCode()
		gopool.Go(func() {
			DisableChannel(channelError, reason)
		})
	}

	if constant.ErrorLogEnabled && types.IsRecordErrorLog(err) {
		userId := c.GetInt("id")
		tokenName := c.GetString("token_name")
		modelName := c.GetString("original_model")
		tokenId := c.GetInt("token_id")
		userGroup := c.GetString("group")
		other := model.NewLogOther()
		if c.Request != nil && c.Request.URL != nil {
			other.SetPublic("request_path", c.Request.URL.Path)
		}
		other.SetPublic("error_type", err.GetErrorType())
		other.SetPublic("error_code", err.GetErrorCode())
		other.SetPublic("status_code", err.StatusCode)
		AppendRelayLogAdminInfo(c, relayInfo, other)
		AppendResponseModelLogInfo(relayInfo, other)
		AppendTaskPluginContextAuditInfo(c, other)
		startTime := common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime)
		if startTime.IsZero() {
			startTime = time.Now()
		}
		useTimeSeconds := int(time.Since(startTime).Seconds())
		model.RecordErrorLog(c, userId, channelError.ChannelId, modelName, tokenName, err.MaskSensitiveErrorWithStatusCode(), tokenId, useTimeSeconds, common.GetContextKeyBool(c, constant.ContextKeyIsStream), userGroup, other)
	}
}

// RecordBillingFailure records a final local failure before any channel attempt.
// Billing retries call this only after exhaustion; a recovered retry writes no row.
func RecordBillingFailure(c *gin.Context, info *relaycommon.RelayInfo, apiErr *types.NewAPIError) {
	if c == nil || apiErr == nil || !types.IsRecordErrorLog(apiErr) || apiErr.GetErrorCode() == types.ErrorCodeInsufficientUserQuota || errors.Is(apiErr, context.Canceled) {
		return
	}
	if c.Request != nil && errors.Is(c.Request.Context().Err(), context.Canceled) {
		return
	}
	if apiErr.GetErrorCode() == types.ErrorCodePreConsumeTokenQuotaFailed && apiErr.StatusCode == http.StatusForbidden {
		return
	}
	if c.GetBool("billing_failure_recorded") {
		return
	}
	c.Set("billing_failure_recorded", true)

	start := common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime)
	if start.IsZero() && info != nil {
		start = info.StartTime
	}
	if start.IsZero() {
		start = time.Now()
	}
	elapsed := max(time.Duration(0), time.Since(start))
	failure := map[string]any{"stage": "prepare_request_billing", "elapsed_ms": elapsed.Milliseconds()}
	if value, ok := c.Get("billing_failure"); ok {
		if metadata, ok := value.(map[string]any); ok {
			// Never copy causes, SQL, credentials or arbitrary diagnostic fields.
			for _, key := range []string{"stage", "attempts", "error_kind", "compensation"} {
				if value, ok := metadata[key]; ok {
					failure[key] = value
				}
			}
		}
	}
	state := RequestPolicy(c)
	state.AddEvent(PolicyEvent{Status: apiErr.StatusCode, ErrorCode: string(apiErr.GetErrorCode()), ErrorSource: "local", Decision: PolicyDecision{Action: "stop", Reason: "billing_failure", Source: "local"}, Health: "unchanged"})
	state.FinalLogged = true
	// Emit safe request-correlated diagnostics before attempting persistence.
	if detail, err := common.Marshal(failure); err == nil {
		logger.LogError(c, fmt.Sprintf("billing failure (channel #0, status code: %d, error code: %s): %s", apiErr.StatusCode, apiErr.GetErrorCode(), detail))
	}
	if !constant.ErrorLogEnabled {
		return
	}

	other := model.NewLogOther()
	if c.Request != nil && c.Request.URL != nil {
		other.SetPublic("request_path", c.Request.URL.Path)
	}
	other.SetPublic("error_source", "local")
	other.SetPublic("error_type", apiErr.GetErrorType())
	other.SetPublic("error_code", apiErr.GetErrorCode())
	other.SetPublic("status_code", apiErr.StatusCode)
	other.SetAdmin("billing_failure", failure)
	AppendRelayLogAdminInfo(c, info, other)
	AppendTaskPluginContextAuditInfo(c, other)
	model.RecordErrorLog(c, c.GetInt("id"), 0, c.GetString("original_model"), c.GetString("token_name"), "Request billing preparation failed", c.GetInt("token_id"), int(elapsed/time.Second), common.GetContextKeyBool(c, constant.ContextKeyIsStream), c.GetString("group"), other)
}
