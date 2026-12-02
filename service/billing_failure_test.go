package service

import (
	"context"
	"database/sql/driver"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type unavailableBillingFunding struct {
	source  string
	err     error
	refunds int
}

func (f *unavailableBillingFunding) Source() string       { return f.source }
func (f *unavailableBillingFunding) PreConsume(int) error { return f.err }
func (f *unavailableBillingFunding) Settle(int) error     { return nil }
func (f *unavailableBillingFunding) Refund() error        { f.refunds++; return nil }

func billingFailureFixture(t *testing.T) (*gin.Context, *relaycommon.RelayInfo) {
	t.Helper()
	setupBillingDatabase(t, "sqlite")
	seedUser(t, 9123, 1000)
	seedToken(t, 9123, 9123, "failure-test-token", 1000)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Set(common.RequestIdKey, "billing-failure-test")
	info := &relaycommon.RelayInfo{UserId: 9123, TokenId: 9123, TokenKey: "failure-test-token", RequestId: "billing-failure-test", UsingGroup: "default", ForcePreConsume: true}
	return c, info
}

func TestBillingFailureSubscriptionDoesNotDebitToken(t *testing.T) {
	c, info := billingFailureFixture(t)
	writes := 0
	require.NoError(t, model.DB.Callback().Update().Before("gorm:update").Register("test:token-writes", func(tx *gorm.DB) {
		if tx.Statement.Table == "tokens" {
			writes++
		}
	}))
	t.Cleanup(func() { model.DB.Callback().Update().Remove("test:token-writes") })
	session := &BillingSession{relayInfo: info, funding: &unavailableBillingFunding{source: BillingSourceSubscription, err: context.DeadlineExceeded}}
	apiErr := session.preConsume(c, 10)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusServiceUnavailable, apiErr.StatusCode)
	assert.Equal(t, "billing_temporarily_unavailable", string(apiErr.GetErrorCode()))
	assert.Equal(t, 0, writes, "subscription failure must not debit and then refund the token")
	assert.Equal(t, 1000, getTokenRemainQuota(t, info.TokenId))
}

func TestBillingFailureTokenStorageErrorIsNotForbidden(t *testing.T) {
	c, info := billingFailureFixture(t)
	require.NoError(t, model.DB.Callback().Update().Before("gorm:update").Register("test:token-storage", func(tx *gorm.DB) {
		if tx.Statement.Table == "tokens" {
			tx.AddError(driver.ErrBadConn)
		}
	}))
	t.Cleanup(func() { model.DB.Callback().Update().Remove("test:token-storage") })
	session := &BillingSession{relayInfo: info, funding: &unavailableBillingFunding{source: BillingSourceWallet}}
	apiErr := session.preConsume(c, 10)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusServiceUnavailable, apiErr.StatusCode)
	assert.Equal(t, "server_error", apiErr.ToOpenAIError().Type)
	assert.ErrorIs(t, apiErr, driver.ErrBadConn)
}

func TestBillingFailureRollbackKeepsOutstandingToken(t *testing.T) {
	c, info := billingFailureFixture(t)
	require.NoError(t, model.DB.Callback().Update().Before("gorm:update").Register("test:refund-storage", func(tx *gorm.DB) {
		if values, ok := tx.Statement.Dest.(map[string]any); ok && tx.Statement.Table == "tokens" {
			if value, ok := values["remain_quota"].(clause.Expr); ok && strings.Contains(value.SQL, "+") {
				tx.AddError(driver.ErrBadConn)
			}
		}
	}))
	t.Cleanup(func() { model.DB.Callback().Update().Remove("test:refund-storage") })
	session := &BillingSession{relayInfo: info, funding: &unavailableBillingFunding{source: BillingSourceWallet, err: context.DeadlineExceeded}}
	apiErr := session.preConsume(c, 10)
	require.NotNil(t, apiErr)
	assert.Equal(t, 10, session.tokenConsumed, "failed compensation must not clear the outstanding amount")
	assert.Equal(t, 990, getTokenRemainQuota(t, info.TokenId))
}

func TestBillingFailureSnapshotRetriesOnlyReads(t *testing.T) {
	c, info := billingFailureFixture(t)
	info.UserSetting.BillingPreference = "subscription_only"
	plan := model.SubscriptionPlan{Title: "retry", AllowedGroups: model.SubscriptionAllowedGroups{"default"}}
	require.NoError(t, model.DB.Create(&plan).Error)
	sub := model.UserSubscription{UserId: info.UserId, PlanId: plan.Id, AmountTotal: 100, Status: "active", EndTime: time.Now().Add(time.Hour).Unix()}
	require.NoError(t, model.DB.Create(&sub).Error)
	attempts := 0
	var deadlines []time.Time
	require.NoError(t, model.DB.Callback().Row().Before("gorm:row").Register("test:snapshot-failure", func(tx *gorm.DB) {
		if tx.Statement.TableExpr == nil || !strings.Contains(tx.Statement.TableExpr.SQL, "AS clock") {
			return
		}
		attempts++
		deadline, ok := tx.Statement.Context.Deadline()
		require.True(t, ok)
		deadlines = append(deadlines, deadline)
		if attempts == 1 {
			tx.AddError(driver.ErrBadConn)
		}
	}))
	t.Cleanup(func() { model.DB.Callback().Row().Remove("test:snapshot-failure") })
	apiErr := PreConsumeBilling(c, 10, info)
	require.Nil(t, apiErr)
	require.Equal(t, 2, attempts)
	assert.Equal(t, deadlines[0], deadlines[1], "retry must reuse the original billing deadline")
	assert.Equal(t, 990, getTokenRemainQuota(t, info.TokenId))
	var recordCount int64
	require.NoError(t, model.DB.Model(&model.SubscriptionPreConsumeRecord{}).Where("request_id = ?", info.RequestId).Count(&recordCount).Error)
	assert.EqualValues(t, 1, recordCount)
	require.NoError(t, info.Billing.Settle(10))
}

func TestBillingFailureDoesNotRetryPermanentStorageErrors(t *testing.T) {
	c, info := billingFailureFixture(t)
	info.UserSetting.BillingPreference = "subscription_first"
	attempts := 0
	require.NoError(t, model.DB.Callback().Row().Before("gorm:row").Register("test:broken-schema", func(tx *gorm.DB) {
		if tx.Statement.TableExpr != nil && strings.Contains(tx.Statement.TableExpr.SQL, "AS clock") {
			attempts++
			tx.AddError(errors.New("no such table: subscription_plans"))
		}
	}))
	t.Cleanup(func() { model.DB.Callback().Row().Remove("test:broken-schema") })
	apiErr := PreConsumeBilling(c, 10, info)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.StatusCode)
	assert.Equal(t, 1, attempts)
	assert.Equal(t, 1000, getTokenRemainQuota(t, info.TokenId))
	wallet, err := model.GetUserQuota(info.UserId, false)
	require.NoError(t, err)
	assert.Equal(t, 1000, wallet)
}

func TestBillingFailureSnapshotExhaustionAndCancellation(t *testing.T) {
	for _, scenario := range []string{"temporary exhausted", "parent canceled"} {
		t.Run(scenario, func(t *testing.T) {
			c, info := billingFailureFixture(t)
			info.UserSetting.BillingPreference = "subscription_only"
			plan := model.SubscriptionPlan{Title: "failure limit", AllowedGroups: model.SubscriptionAllowedGroups{"default"}}
			require.NoError(t, model.DB.Create(&plan).Error)
			sub := model.UserSubscription{UserId: info.UserId, PlanId: plan.Id, AmountTotal: 100, Status: "active", EndTime: time.Now().Add(time.Hour).Unix()}
			require.NoError(t, model.DB.Create(&sub).Error)
			attempts := 0
			require.NoError(t, model.DB.Callback().Row().Before("gorm:row").Register("test:read-exhaustion", func(tx *gorm.DB) {
				if tx.Statement.TableExpr != nil && strings.Contains(tx.Statement.TableExpr.SQL, "AS clock") {
					attempts++
					tx.AddError(driver.ErrBadConn)
				}
			}))
			t.Cleanup(func() { model.DB.Callback().Row().Remove("test:read-exhaustion") })
			if scenario == "parent canceled" {
				ctx, cancel := context.WithCancel(c.Request.Context())
				cancel()
				c.Request = c.Request.WithContext(ctx)
			}
			apiErr := PreConsumeBilling(c, 10, info)
			require.NotNil(t, apiErr)
			if scenario == "temporary exhausted" {
				assert.Equal(t, http.StatusServiceUnavailable, apiErr.StatusCode)
				assert.Equal(t, 2, attempts)
			} else {
				assert.Equal(t, http.StatusServiceUnavailable, apiErr.StatusCode)
				assert.LessOrEqual(t, attempts, 1)
			}
			assert.Equal(t, 1000, getTokenRemainQuota(t, info.TokenId))
			require.NoError(t, model.DB.First(&sub, sub.Id).Error)
			assert.Zero(t, sub.AmountUsed)
		})
	}
}

func TestBillingFailureTokenInsufficientRefundsSubscription(t *testing.T) {
	c, info := billingFailureFixture(t)
	info.UserSetting.BillingPreference = "subscription_first"
	require.NoError(t, model.DB.Model(&model.Token{}).Where("id = ?", info.TokenId).Update("remain_quota", 0).Error)
	plan := model.SubscriptionPlan{Title: "insufficient token", AllowedGroups: model.SubscriptionAllowedGroups{"default"}}
	require.NoError(t, model.DB.Create(&plan).Error)
	sub := model.UserSubscription{UserId: info.UserId, PlanId: plan.Id, AmountTotal: 100, Status: "active", EndTime: time.Now().Add(time.Hour).Unix()}
	require.NoError(t, model.DB.Create(&sub).Error)
	apiErr := PreConsumeBilling(c, 10, info)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
	require.NoError(t, model.DB.First(&sub, sub.Id).Error)
	assert.Zero(t, sub.AmountUsed)
	var record model.SubscriptionPreConsumeRecord
	require.NoError(t, model.DB.Where("request_id = ?", info.RequestId).First(&record).Error)
	assert.Equal(t, "refunded", record.Status)
	wallet, err := model.GetUserQuota(info.UserId, false)
	require.NoError(t, err)
	assert.Equal(t, 1000, wallet)
}

func TestBillingFailureCompensationIsDurableAndDoesNotBlindlyRefundToken(t *testing.T) {
	c, info := billingFailureFixture(t)
	session := &BillingSession{relayInfo: info, funding: &SubscriptionFunding{requestId: info.RequestId, userId: info.UserId}}
	require.NoError(t, model.DB.Callback().Create().Before("gorm:create").Register("test:cancel-down", func(tx *gorm.DB) {
		if tx.Statement.Table == "subscription_pre_consume_records" {
			tx.AddError(driver.ErrBadConn)
		}
	}))
	assert.Equal(t, "pending", session.compensateSubscription(c))
	require.NoError(t, model.DB.Callback().Create().Remove("test:cancel-down"))
	var tasks []model.SystemTask
	require.NoError(t, model.DB.Find(&tasks).Error)
	require.Len(t, tasks, 1)
	assert.Equal(t, "billing_compensation", tasks[0].Type)
	assert.Equal(t, model.SystemTaskStatusPending, tasks[0].Status)
	assert.NotContains(t, tasks[0].Payload, info.TokenKey)
	session.queueCompensation(false, 10)
	session.queueCompensation(false, 10)
	tasks = nil
	require.NoError(t, model.DB.Find(&tasks).Error)
	require.Len(t, tasks, 2)
	for _, task := range tasks {
		if strings.Contains(task.Payload, "token_quota") {
			assert.Equal(t, model.SystemTaskStatusFailed, task.Status)
			assert.Contains(t, task.Error, "reconciliation")
		}
	}
	assert.Equal(t, 1000, getTokenRemainQuota(t, info.TokenId), "unknown additive write results must never trigger automatic credits")
}

func TestPreConsumeBillingRetryReserveBeforeSubmitAndFullRefund(t *testing.T) {
	t.Run("insufficient wallet quota on retry rejects without overdraft", func(t *testing.T) {
		c, info := billingFailureFixture(t)
		info.ForcePreConsume = true

		require.Nil(t, PreConsumeBilling(c, 400, info))
		wallet, err := model.GetUserQuota(info.UserId, false)
		require.NoError(t, err)
		assert.Equal(t, 600, wallet)
		assert.Equal(t, 600, getTokenRemainQuota(t, info.TokenId))

		// Retry switches to a more expensive channel (1200 > 1000 initial wallet).
		apiErr := PreConsumeBilling(c, 1200, info)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
		assert.Equal(t, types.ErrorCodeInsufficientUserQuota, apiErr.GetErrorCode())
		assert.True(t, types.IsSkipRetryError(apiErr))

		// Wallet and token balances must remain untouched by the rejected delta.
		wallet, err = model.GetUserQuota(info.UserId, false)
		require.NoError(t, err)
		assert.Equal(t, 600, wallet)
		assert.Equal(t, 600, getTokenRemainQuota(t, info.TokenId))
		assert.Equal(t, 400, info.Billing.GetPreConsumedQuota())
	})

	t.Run("multiple wallet reserves accumulate and refund full amount", func(t *testing.T) {
		c, info := billingFailureFixture(t)
		info.ForcePreConsume = true

		require.Nil(t, PreConsumeBilling(c, 300, info))
		require.Nil(t, PreConsumeBilling(c, 750, info))

		wallet, err := model.GetUserQuota(info.UserId, false)
		require.NoError(t, err)
		assert.Equal(t, 250, wallet)
		assert.Equal(t, 250, getTokenRemainQuota(t, info.TokenId))
		assert.Equal(t, 750, info.Billing.GetPreConsumedQuota())

		info.Billing.Refund(c)
		require.Eventually(t, func() bool {
			w, wErr := model.GetUserQuota(info.UserId, false)
			return wErr == nil && w == 1000 && getTokenRemainQuota(t, info.TokenId) == 1000
		}, 2*time.Second, 10*time.Millisecond, "refund must restore the full accumulated wallet and token reservation")
	})

	t.Run("playground wallet pre-consume refunds properly", func(t *testing.T) {
		c, info := billingFailureFixture(t)
		info.IsPlayground = true
		info.ForcePreConsume = true

		require.Nil(t, PreConsumeBilling(c, 300, info))
		require.Nil(t, PreConsumeBilling(c, 500, info))
		assert.True(t, info.Billing.NeedsRefund())

		wallet, err := model.GetUserQuota(info.UserId, false)
		require.NoError(t, err)
		assert.Equal(t, 500, wallet)
		assert.Equal(t, 1000, getTokenRemainQuota(t, info.TokenId), "playground must not deduct token quota")

		info.Billing.Refund(c)
		require.Eventually(t, func() bool {
			w, wErr := model.GetUserQuota(info.UserId, false)
			return wErr == nil && w == 1000
		}, 2*time.Second, 10*time.Millisecond, "playground wallet reservation must be refunded on failure")
		assert.Equal(t, 1000, getTokenRemainQuota(t, info.TokenId))
	})
}
