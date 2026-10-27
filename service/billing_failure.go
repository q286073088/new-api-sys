package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"
)

const BillingTemporarilyUnavailable types.ErrorCode = "billing_temporarily_unavailable"

var errInsufficientTokenQuota = errors.New("token quota is not enough")

func billingStorageError(cause error, code types.ErrorCode) *types.NewAPIError {
	if errors.Is(cause, context.Canceled) {
		return types.NewErrorWithStatusCode(cause, code, 499, types.ErrOptionWithSkipRetry())
	}
	if !model.IsTemporaryBillingError(cause) {
		return types.NewError(cause, code, types.ErrOptionWithSkipRetry())
	}
	apiErr := types.WithOpenAIError(types.OpenAIError{
		Message: "计费服务暂时不可用，请稍后重试", Type: "server_error", Code: string(BillingTemporarilyUnavailable),
	}, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	apiErr.Err = cause
	return apiErr
}

func tokenPreConsumeError(cause error) *types.NewAPIError {
	if errors.Is(cause, errInsufficientTokenQuota) {
		return types.NewErrorWithStatusCode(cause, types.ErrorCodePreConsumeTokenQuotaFailed, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
	}
	return billingStorageError(cause, types.ErrorCodePreConsumeTokenQuotaFailed)
}

type billingCompensation struct {
	RequestID    string `json:"request_id"`
	UserID       int    `json:"user_id"`
	TokenID      int    `json:"token_id,omitempty"`
	TokenQuota   int    `json:"token_quota,omitempty"`
	Subscription bool   `json:"subscription"`
}

func (s *BillingSession) recordFailure(c *gin.Context, stage string, cause error, compensation string) {
	kind := "permanent"
	if model.IsTemporaryBillingError(cause) {
		kind = "temporary"
	}
	if errors.Is(cause, context.Canceled) {
		kind = "canceled"
	}
	if errors.Is(cause, context.DeadlineExceeded) {
		kind = "deadline_exceeded"
	}
	if c != nil {
		c.Set("billing_failure", map[string]any{"stage": stage, "error_kind": kind, "compensation": compensation})
	}
}

// queueCompensation persists unresolved work in the existing system-task store.
// Token increments are deliberately marked for review: a lost database response
// does not prove the original increment rolled back, so repeating it is unsafe.
func (s *BillingSession) queueCompensation(subscription bool, tokenQuota int) bool {
	payload := billingCompensation{RequestID: s.relayInfo.RequestId, UserID: s.relayInfo.UserId, TokenID: s.relayInfo.TokenId, TokenQuota: tokenQuota, Subscription: subscription}
	data, err := common.Marshal(payload)
	if err != nil {
		common.SysError(fmt.Sprintf("billing_compensation_encode_failed request_id=%s", s.relayInfo.RequestId))
		return false
	}
	taskID := fmt.Sprintf("billing_refund_%x", sha256.Sum256(fmt.Appendf(nil, "%s:%t:%d", payload.RequestID, subscription, tokenQuota)))[:61]
	status := model.SystemTaskStatusPending
	if tokenQuota > 0 {
		status = model.SystemTaskStatusFailed
	}
	task := model.SystemTask{TaskID: taskID, Type: "billing_compensation", Status: status, Payload: string(data), State: string(data)}
	if tokenQuota > 0 {
		task.Error = "token compensation needs reconciliation before any additive refund"
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := model.DB.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "task_id"}}, DoNothing: true}).Create(&task).Error; err != nil {
		common.SysError(fmt.Sprintf("billing_compensation_persist_failed request_id=%s user_id=%d token_id=%d token_quota=%d subscription=%t", payload.RequestID, payload.UserID, payload.TokenID, payload.TokenQuota, payload.Subscription))
		return false
	}
	return true
}

// A terminal tombstone also prevents a late reservation from being admitted.
func (s *BillingSession) compensateSubscription(c *gin.Context) string {
	parent := context.Background()
	if c != nil && c.Request != nil {
		parent = c.Request.Context()
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	if err := model.CancelSubscriptionPreConsumeContext(ctx, s.relayInfo.RequestId, s.relayInfo.UserId); err != nil {
		if !s.queueCompensation(true, 0) {
			s.recordFailure(c, "subscription_compensation", err, "compensation_persist_failed")
			return "compensation_persist_failed"
		}
		s.recordFailure(c, "subscription_compensation", err, "pending")
		return "pending"
	}
	if sub, ok := s.funding.(*SubscriptionFunding); ok {
		sub.preConsumed = 0
	}
	return "completed"
}

type billingCompensationHandler struct{}

func (billingCompensationHandler) Type() string { return "billing_compensation" }
func (billingCompensationHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	payload := billingCompensation{}
	err := common.Unmarshal([]byte(task.Payload), &payload)
	if err == nil && payload.TokenQuota > 0 {
		err = errors.New("token refund requires reconciliation; automatic additive retry is disabled")
	}
	if err == nil && payload.Subscription {
		refundCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		err = model.CancelSubscriptionPreConsumeContext(refundCtx, payload.RequestID, payload.UserID)
	}
	status := model.SystemTaskStatusSucceeded
	message := ""
	if err != nil {
		status = model.SystemTaskStatusFailed
		message = "billing compensation failed; reconciliation required"
	}
	if finishErr := model.FinishSystemTask(task.TaskID, runnerID, status, payload, message); finishErr != nil {
		common.SysError("billing compensation task could not be finalized")
	}
}
func init() { RegisterSystemTaskHandler(billingCompensationHandler{}) }
