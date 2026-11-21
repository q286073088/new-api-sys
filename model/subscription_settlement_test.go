package model

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestSubscriptionSettlementSingleStatement(t *testing.T) {
	truncateTables(t)
	sub := UserSubscription{UserId: 9201, AmountTotal: 1000, AmountUsed: 100, Status: "active", Source: "admin", UpgradeGroup: "preserve-me"}
	require.NoError(t, DB.Create(&sub).Error)
	var queries, updates atomic.Int32
	const callback = "test:subscription-settlement-statements"
	require.NoError(t, DB.Callback().Query().Before("gorm:query").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "user_subscriptions" {
			queries.Add(1)
		}
	}))
	require.NoError(t, DB.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "user_subscriptions" {
			updates.Add(1)
		}
	}))
	t.Cleanup(func() {
		_ = DB.Callback().Query().Remove(callback)
		_ = DB.Callback().Update().Remove(callback)
	})
	require.NoError(t, PostConsumeUserSubscriptionDelta(sub.Id, 7))
	require.EqualValues(t, 0, queries.Load(), "successful settlement must not fetch the subscription before updating it")
	require.EqualValues(t, 1, updates.Load(), "successful settlement needs only one atomic UPDATE")
	var stored UserSubscription
	require.NoError(t, DB.First(&stored, sub.Id).Error)
	require.EqualValues(t, 107, stored.AmountUsed)
	require.Equal(t, sub.UpgradeGroup, stored.UpgradeGroup)
}

func TestSubscriptionSettlementDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			for _, tc := range []struct {
				name                     string
				total, used, delta, want int64
				wantError                bool
			}{
				{name: "charge", total: 100, used: 10, delta: 7, want: 17},
				{name: "exact_limit", total: 100, used: 90, delta: 10, want: 100},
				{name: "exhausted", total: 100, used: 90, delta: 11, want: 90, wantError: true},
				{name: "refund", total: 100, used: 90, delta: -11, want: 79},
				{name: "refund_floor", total: 100, used: 2, delta: -10, want: 0},
				{name: "refund_noop", total: 100, delta: -10},
				{name: "unlimited", used: 90, delta: 11, want: 101},
				{name: "zero_delta", total: 100, used: 90, want: 90},
				{name: "overflow_rejected", used: math.MaxInt64 - 2, delta: 10, want: math.MaxInt64 - 2, wantError: true},
				{name: "int64_boundary", used: math.MaxInt64 - 2, delta: 2, want: math.MaxInt64},
				{name: "min_refund", total: 100, used: 90, delta: math.MinInt64},
				{name: "reduced_plan_still_over", total: 50, used: 100, delta: -10, want: 100, wantError: true},
				{name: "reduced_plan_refund", total: 50, used: 100, delta: -60, want: 40},
			} {
				t.Run(tc.name, func(t *testing.T) {
					sub := UserSubscription{UserId: 9201, AmountTotal: tc.total, AmountUsed: tc.used, Status: "active", Source: "admin", UpgradeGroup: "preserve", EndTime: 9999999999}
					require.NoError(t, DB.Create(&sub).Error)
					err := PostConsumeUserSubscriptionDelta(sub.Id, tc.delta)
					if tc.wantError {
						require.Error(t, err)
					} else {
						require.NoError(t, err)
					}
					var stored UserSubscription
					require.NoError(t, DB.First(&stored, sub.Id).Error)
					require.Equal(t, tc.want, stored.AmountUsed)
					require.Equal(t, sub.UpgradeGroup, stored.UpgradeGroup)
					require.Equal(t, sub.EndTime, stored.EndTime)
				})
			}
			require.ErrorIs(t, PostConsumeUserSubscriptionDelta(9876543, 1), gorm.ErrRecordNotFound)
			require.ErrorIs(t, PostConsumeUserSubscriptionDelta(9876543, -1), gorm.ErrRecordNotFound)
			require.Error(t, PostConsumeUserSubscriptionDelta(0, 1))
			// The single-statement helper must remain inside a refund's caller-owned
			// transaction; skipping GORM's default wrapper must not commit it early.
			sub := UserSubscription{UserId: 9201, AmountTotal: 1000, AmountUsed: 100}
			require.NoError(t, DB.Create(&sub).Error)
			rollback := errors.New("rollback settlement")
			require.ErrorIs(t, DB.Transaction(func(tx *gorm.DB) error {
				if err := postConsumeUserSubscriptionDeltaTx(tx, sub.Id, -25); err != nil {
					return err
				}
				return rollback
			}), rollback)
			var stored UserSubscription
			require.NoError(t, DB.First(&stored, sub.Id).Error)
			require.EqualValues(t, 100, stored.AmountUsed)
			// The subscription ledger commits without any consumption-log row.
			// Losing a queued log cannot reverse this separately stored amount.
			plan := SubscriptionPlan{Title: "Log-independent billing", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
			require.NoError(t, DB.Create(&plan).Error)
			sub = UserSubscription{UserId: 9301, PlanId: plan.Id, AmountTotal: 100, Status: "active", EndTime: GetDBTimestamp() + 3600}
			require.NoError(t, DB.Create(&sub).Error)
			reservation, err := PreConsumeUserSubscription("ledger-without-log", sub.UserId, "vip", 10)
			require.NoError(t, err)
			require.NoError(t, PostConsumeUserSubscriptionDelta(reservation.UserSubscriptionId, -3))
			stored = UserSubscription{}
			require.NoError(t, DB.First(&stored, sub.Id).Error)
			require.EqualValues(t, 7, stored.AmountUsed)
			var logs int64
			require.NoError(t, LOG_DB.Model(&Log{}).Count(&logs).Error)
			require.Zero(t, logs, "ledger updates do not depend on consumption log inserts")
		})
	}
}

func TestSubscriptionSettlementConcurrentDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			pool, err := DB.DB()
			require.NoError(t, err)
			if dialect != "sqlite" {
				pool.SetMaxOpenConns(16)
				pool.SetMaxIdleConns(16)
			}
			// Use independent connection pools for the two server-like callers.
			nodes := []*gorm.DB{DB, DB}
			if dialect != "sqlite" {
				second, _, err := chooseDB("TEST_"+strings.ToUpper(dialect)+"_DSN", false)
				require.NoError(t, err)
				secondPool, err := second.DB()
				require.NoError(t, err)
				secondPool.SetMaxOpenConns(16)
				secondPool.SetMaxIdleConns(16)
				t.Cleanup(func() { require.NoError(t, secondPool.Close()) })
				nodes[1] = second
			}
			sub := UserSubscription{UserId: 9201, AmountTotal: 25, Status: "active"}
			require.NoError(t, DB.Create(&sub).Error)
			const workers = 64
			var wg sync.WaitGroup
			var accepted atomic.Int32
			errs := make(chan error, workers)
			start := make(chan struct{})
			began := time.Now()
			for i := range workers {
				wg.Go(func() {
					<-start
					if err := postConsumeUserSubscriptionDeltaTx(nodes[i%len(nodes)], sub.Id, 1); err == nil {
						accepted.Add(1)
					} else {
						errs <- err
					}
				})
			}
			close(start)
			wg.Wait()
			close(errs)
			for err := range errs {
				require.Contains(t, err.Error(), "subscription used exceeds total", "no deadlocks or database failures may be hidden among quota rejections")
			}
			errs = make(chan error, workers)
			t.Logf("%s: %d concurrent charges finished in %s", dialect, workers, time.Since(began))
			require.EqualValues(t, 25, accepted.Load(), "atomic limit must reject concurrent overdrafts")
			var stored UserSubscription
			require.NoError(t, DB.First(&stored, sub.Id).Error)
			require.EqualValues(t, 25, stored.AmountUsed)
			for i := range workers {
				wg.Go(func() { errs <- postConsumeUserSubscriptionDeltaTx(nodes[i%len(nodes)], sub.Id, -1) })
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				require.NoError(t, err)
			}
			require.NoError(t, DB.First(&stored, sub.Id).Error)
			require.Zero(t, stored.AmountUsed, "concurrent refunds must clamp at zero")

			// Reserve, settle and refund distinct requests for one hot subscriber.
			// This covers contention with the unchanged synchronous pre-consume path.
			plan := SubscriptionPlan{Title: "Hot subscriber", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
			require.NoError(t, DB.Create(&plan).Error)
			sub = UserSubscription{UserId: 9202, PlanId: plan.Id, AmountTotal: 10000, Status: "active", EndTime: GetDBTimestamp() + 3600}
			require.NoError(t, DB.Create(&sub).Error)
			errs = make(chan error, 24)
			for i := range 24 {
				wg.Go(func() {
					requestID := fmt.Sprintf("hot-subscriber-%d", i)
					reservation, err := PreConsumeUserSubscription(requestID, sub.UserId, "vip", 10)
					if err != nil {
						errs <- err
						return
					}
					if i%2 == 0 {
						errs <- RefundSubscriptionPreConsume(requestID)
					} else {
						errs <- PostConsumeUserSubscriptionDelta(reservation.UserSubscriptionId, -3)
					}
				})
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				require.NoError(t, err)
			}
			stored = UserSubscription{}
			require.NoError(t, DB.First(&stored, sub.Id).Error)
			require.EqualValues(t, 12*7, stored.AmountUsed, "successful requests bill 7; failed requests refund all 10")
			var records int64
			require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("user_id = ?", sub.UserId).Count(&records).Error)
			require.EqualValues(t, 24, records)
		})
	}
}

// Exact UserSubscription schema from HEAD before quota cycle tracking.
type subscriptionBeforeResetVersion struct {
	Id     int `json:"id"`
	UserId int `json:"user_id" gorm:"index;index:idx_user_sub_active,priority:1"`
	PlanId int `json:"plan_id" gorm:"index"`

	AmountTotal int64 `json:"amount_total" gorm:"type:bigint;not null;default:0"`
	AmountUsed  int64 `json:"amount_used" gorm:"type:bigint;not null;default:0"`

	StartTime int64  `json:"start_time" gorm:"bigint"`
	EndTime   int64  `json:"end_time" gorm:"bigint;index;index:idx_user_sub_active,priority:3"`
	Status    string `json:"status" gorm:"type:varchar(32);index;index:idx_user_sub_active,priority:2"` // active/expired/cancelled

	Source string `json:"source" gorm:"type:varchar(32);default:'order'"` // order/admin

	LastResetTime int64 `json:"last_reset_time" gorm:"type:bigint;default:0"`
	NextResetTime int64 `json:"next_reset_time" gorm:"type:bigint;default:0;index"`

	UpgradeGroup  string `json:"upgrade_group" gorm:"type:varchar(64);default:''"`
	PrevUserGroup string `json:"prev_user_group" gorm:"type:varchar(64);default:''"`

	// Downgrade target group on expiry (snapshot from plan; empty = revert to PrevUserGroup)
	DowngradeGroup string `json:"downgrade_group" gorm:"type:varchar(64);default:''"`

	// Whether wallet fallback is allowed after this subscription's quota is exhausted (snapshot from plan)
	AllowWalletOverflow bool `json:"allow_wallet_overflow"`

	CreatedAt int64 `json:"created_at" gorm:"bigint"`
	UpdatedAt int64 `json:"updated_at" gorm:"bigint"`
}

func (subscriptionBeforeResetVersion) TableName() string { return "user_subscriptions" }

// HEAD already includes allowed_groups, unlike the earlier release fixture.
type subscriptionRecordBeforeLifecycle struct {
	Legacy        subscriptionRecordBeforeGroups `gorm:"embedded"`
	AllowedGroups SubscriptionAllowedGroups      `json:"allowed_groups" gorm:"type:text"`
}

func (subscriptionRecordBeforeLifecycle) TableName() string {
	return "subscription_pre_consume_records"
}

func TestSubscriptionRequestLifecycleDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			plan := SubscriptionPlan{Title: "Lifecycle", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
			require.NoError(t, DB.Create(&plan).Error)
			sub := UserSubscription{UserId: 9501, PlanId: plan.Id, AmountTotal: 100, Status: "active", EndTime: GetDBTimestamp() + 86400}
			require.NoError(t, DB.Create(&sub).Error)
			_, err := PreConsumeUserSubscription("lifecycle", sub.UserId, "vip", 10)
			require.NoError(t, err)
			require.NoError(t, ReserveSubscriptionPreConsume("lifecycle", 20))
			require.Error(t, ReserveSubscriptionPreConsume("lifecycle", 71))
			require.Error(t, ReserveSubscriptionPreConsume("lifecycle", -31))
			require.Error(t, ReserveSubscriptionPreConsume("lifecycle", math.MinInt64))
			require.NoError(t, ReserveSubscriptionPreConsume("lifecycle", -5))
			require.NoError(t, SettleSubscriptionPreConsume("lifecycle", 125))
			require.NoError(t, SettleSubscriptionPreConsume("lifecycle", 125))
			require.Error(t, SettleSubscriptionPreConsume("lifecycle", 126))
			require.Error(t, ReserveSubscriptionPreConsume("lifecycle", 0))
			require.NoError(t, RefundSubscriptionPreConsume("lifecycle"))
			_, err = PreConsumeUserSubscription("over-limit", sub.UserId, "vip", 1)
			require.Error(t, err)
			require.NoError(t, AdjustTaskSubscriptionPreConsume("lifecycle", 125, 115))
			require.NoError(t, AdjustTaskSubscriptionPreConsume("lifecycle", 125, 115))
			var stored UserSubscription
			require.NoError(t, DB.First(&stored, sub.Id).Error)
			assert.EqualValues(t, 115, stored.AmountUsed)
			var record SubscriptionPreConsumeRecord
			require.NoError(t, DB.Where("request_id = ?", "lifecycle").First(&record).Error)
			assert.EqualValues(t, 25, record.PreConsumed)
			assert.EqualValues(t, 115, record.SettledAmount)
			assert.Zero(t, record.QuotaResetVersion)
			assert.EqualValues(t, 1, record.LifecycleVersion)
			require.Error(t, SettleSubscriptionPreConsume("lifecycle", -1))
			require.ErrorIs(t, SettleSubscriptionPreConsume("missing", 1), gorm.ErrRecordNotFound)
			require.NoError(t, AdjustTaskSubscriptionPreConsume("lifecycle", 115, 0))
			_, err = PreConsumeUserSubscription("zero-delta", sub.UserId, "vip", 10)
			require.NoError(t, err)
			require.NoError(t, SettleSubscriptionPreConsume("zero-delta", 10))
			require.NoError(t, RefundSubscriptionPreConsume("zero-delta"))
			_, err = PreConsumeUserSubscription("rollback", sub.UserId, "vip", 10)
			require.NoError(t, err)
			require.NoError(t, ReserveSubscriptionPreConsume("rollback", -10))
			require.NoError(t, RefundSubscriptionPreConsume("rollback"))
			require.NoError(t, RefundSubscriptionPreConsume("rollback"))
			require.Error(t, SettleSubscriptionPreConsume("rollback", 0))
		})
	}
}

func TestSubscriptionUsageCountersContinueAcrossCyclesDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			plan := SubscriptionPlan{Title: "Usage collection", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
			require.NoError(t, DB.Create(&plan).Error)
			sub := UserSubscription{
				UserId: 9503, PlanId: plan.Id, AmountTotal: 100, Status: "active", EndTime: GetDBTimestamp() + 86400,
			}
			require.NoError(t, DB.Create(&sub).Error)

			_, err := PreConsumeUserSubscription("usage-old-cycle", sub.UserId, "vip", 30)
			require.NoError(t, err)
			require.NoError(t, DB.First(&sub, sub.Id).Error)
			resetTime := GetDBTimestamp()
			require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
				return resetUserSubscriptionTx(tx, &sub, &plan, resetTime, false)
			}))
			_, err = PreConsumeUserSubscription("usage-new-cycle", sub.UserId, "vip", 20)
			require.NoError(t, err)

			// Settling the previous cycle corrects lifetime usage without touching
			// the current cycle. The new cycle then updates both counters normally.
			require.NoError(t, SettleSubscriptionPreConsume("usage-old-cycle", 25))
			require.NoError(t, SettleSubscriptionPreConsume("usage-new-cycle", 15))
			require.NoError(t, SettleSubscriptionPreConsume("usage-old-cycle", 25))
			require.NoError(t, SettleSubscriptionPreConsume("usage-new-cycle", 15))

			var stored UserSubscription
			require.NoError(t, DB.First(&stored, sub.Id).Error)
			assert.EqualValues(t, 15, stored.AmountUsed)
			assert.EqualValues(t, 40, stored.AmountUsedTotal)

			var records []SubscriptionPreConsumeRecord
			require.NoError(t, DB.Where("request_id IN ?", []string{"usage-old-cycle", "usage-new-cycle"}).Order("request_id asc").Find(&records).Error)
			require.Len(t, records, 2)
			for _, record := range records {
				assert.EqualValues(t, 1, record.AmountUsedTotalApplied)
				assert.Equal(t, "settled", record.Status)
			}
		})
	}
}

func TestSubscriptionCycleIsolationDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			plan := SubscriptionPlan{Title: "Cycles", AllowedGroups: SubscriptionAllowedGroups{"vip"}, QuotaResetPeriod: SubscriptionResetDaily}
			require.NoError(t, DB.Create(&plan).Error)
			now := GetDBTimestamp()
			sub := UserSubscription{UserId: 9502, PlanId: plan.Id, AmountTotal: 100, Status: "active", StartTime: now - 100, LastResetTime: now - 100, NextResetTime: now + 86400, EndTime: now + 86400*10}
			require.NoError(t, DB.Create(&sub).Error)
			for _, id := range []string{"old-refund", "old-settle", "old-task"} {
				_, err := PreConsumeUserSubscription(id, sub.UserId, "vip", 10)
				require.NoError(t, err)
			}
			require.NoError(t, SettleSubscriptionPreConsume("old-task", 10))
			require.NoError(t, DB.First(&sub, sub.Id).Error)
			before := sub
			for range 2 {
				require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return resetUserSubscriptionTx(tx, &sub, &plan, now, false) }))
			}
			assert.Equal(t, before.QuotaResetVersion+2, sub.QuotaResetVersion)
			assert.Equal(t, before.LastResetTime, sub.LastResetTime)
			_, err := PreConsumeUserSubscription("new-cycle", sub.UserId, "vip", 40)
			require.NoError(t, err)
			require.Error(t, ReserveSubscriptionPreConsume("old-settle", 1))
			require.Error(t, ReserveSubscriptionPreConsume("old-settle", -1))
			require.NoError(t, RefundSubscriptionPreConsume("old-refund"))
			require.NoError(t, SettleSubscriptionPreConsume("old-settle", 90))
			require.NoError(t, AdjustTaskSubscriptionPreConsume("old-task", 10, 0))
			require.NoError(t, DB.First(&sub, sub.Id).Error)
			assert.EqualValues(t, 40, sub.AmountUsed)
			assert.EqualValues(t, 130, sub.AmountUsedTotal)
			require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return maybeResetUserSubscriptionWithPlanTx(tx, &sub, &plan, now+86400) }))
			assert.Equal(t, before.QuotaResetVersion+3, sub.QuotaResetVersion)
			require.NoError(t, DB.First(&sub, sub.Id).Error)
			assert.Zero(t, sub.AmountUsed)
			assert.EqualValues(t, 130, sub.AmountUsedTotal)
			require.NoError(t, PostConsumeUserSubscriptionDeltaForCycle(sub.Id, -10, before.QuotaResetVersion))
			require.NoError(t, DB.First(&sub, sub.Id).Error)
			assert.Zero(t, sub.AmountUsed, "late task correction must not change the new cycle")
			assert.EqualValues(t, 120, sub.AmountUsedTotal, "late task correction must update lifetime usage")
			require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return maybeResetUserSubscriptionWithPlanTx(tx, &sub, &plan, now+86400) }))
			assert.Equal(t, before.QuotaResetVersion+3, sub.QuotaResetVersion)
		})
	}
}

func TestSubscriptionLifecycleRollbackAndOverflow(t *testing.T) {
	setupReferralDatabase(t, "sqlite", false)
	plan := SubscriptionPlan{Title: "Overflow", AllowedGroups: SubscriptionAllowedGroups{"vip"}, QuotaResetPeriod: SubscriptionResetDaily}
	require.NoError(t, DB.Create(&plan).Error)
	sub := UserSubscription{UserId: 9503, PlanId: plan.Id, Status: "active", EndTime: GetDBTimestamp() + 86400}
	require.NoError(t, DB.Create(&sub).Error)
	_, err := PreConsumeUserSubscription("overflow", sub.UserId, "vip", 10)
	require.NoError(t, err)
	require.NoError(t, DB.Model(&sub).Update("amount_used", int64(math.MaxInt64)).Error)
	require.Error(t, ReserveSubscriptionPreConsume("overflow", 1))
	require.Error(t, SettleSubscriptionPreConsume("overflow", 11))
	require.Error(t, AdjustTaskSubscriptionPreConsume("overflow", 10, 11))
	require.Error(t, AdjustTaskSubscriptionPreConsume("overflow", -1, 0))
	require.Error(t, AdjustTaskSubscriptionPreConsume("overflow", 10, -1))
	_, err = PreConsumeUserSubscription("pre-overflow", sub.UserId, "vip", 1)
	require.Error(t, err)
	var record SubscriptionPreConsumeRecord
	require.NoError(t, DB.Where("request_id = ?", "overflow").First(&record).Error)
	assert.Equal(t, "consumed", record.Status)
	assert.EqualValues(t, 10, record.PreConsumed)
	require.NoError(t, DB.Model(&sub).Updates(map[string]any{"amount_used": 10, "quota_reset_version": int64(math.MaxInt64)}).Error)
	require.NoError(t, DB.First(&sub, sub.Id).Error)
	resetAt := GetDBTimestamp()
	require.Error(t, DB.Transaction(func(tx *gorm.DB) error { return resetUserSubscriptionTx(tx, &sub, &plan, resetAt, false) }))
	require.NoError(t, DB.First(&sub, sub.Id).Error)
	assert.EqualValues(t, 10, sub.AmountUsed)
	assert.EqualValues(t, math.MaxInt64, sub.QuotaResetVersion)
	sub.StartTime = GetDBTimestamp() - 86400*2
	sub.LastResetTime = sub.StartTime
	sub.NextResetTime = sub.StartTime + 86400
	require.Error(t, DB.Transaction(func(tx *gorm.DB) error {
		return maybeResetUserSubscriptionWithPlanTx(tx, &sub, &plan, resetAt)
	}))
	require.NoError(t, DB.First(&sub, sub.Id).Error)
	assert.EqualValues(t, 10, sub.AmountUsed)
	require.NoError(t, DB.Model(&sub).Update("quota_reset_version", record.QuotaResetVersion).Error)
	failure := errors.New("injected ledger failure")
	const callback = "test:subscription-ledger-failure"
	require.NoError(t, DB.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "subscription_pre_consume_records" {
			tx.AddError(failure)
		}
	}))
	t.Cleanup(func() { _ = DB.Callback().Update().Remove(callback) })
	for _, op := range []func() error{
		func() error { return ReserveSubscriptionPreConsume("overflow", 5) },
		func() error { return SettleSubscriptionPreConsume("overflow", 20) },
		func() error { return AdjustTaskSubscriptionPreConsume("overflow", 10, 20) },
		func() error { return RefundSubscriptionPreConsume("overflow") },
	} {
		require.ErrorIs(t, op(), failure)
		require.NoError(t, DB.First(&sub, sub.Id).Error)
		assert.EqualValues(t, 10, sub.AmountUsed)
		require.NoError(t, DB.First(&record, record.Id).Error)
		assert.Equal(t, "consumed", record.Status)
		assert.EqualValues(t, 10, record.PreConsumed)
	}
}

func TestSubscriptionLedgerUpgradeDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, true)
			require.NoError(t, DB.AutoMigrate(&subscriptionBeforeResetVersion{}, &subscriptionRecordBeforeLifecycle{}))
			require.NoError(t, DB.Create(&subscriptionBeforeResetVersion{Id: 1, UserId: 1, AmountUsed: 40, AmountTotal: 100, UpgradeGroup: "vip", AllowWalletOverflow: true}).Error)
			for _, id := range []string{"legacy-refund", "legacy-settle", "legacy-task"} {
				require.NoError(t, DB.Create(&subscriptionRecordBeforeLifecycle{Legacy: subscriptionRecordBeforeGroups{RequestId: id, UserId: 1, UserSubscriptionId: 1, PreConsumed: 10, Status: "consumed"}, AllowedGroups: SubscriptionAllowedGroups{"vip"}}).Error)
			}
			for range 2 {
				require.NoError(t, migrateDB())
				require.True(t, DB.Migrator().HasIndex(&UserSubscription{}, "idx_user_sub_active"))
				require.True(t, DB.Migrator().HasIndex(&SubscriptionPreConsumeRecord{}, "idx_subscription_pre_consume_records_request_id"))
				var migrated UserSubscription
				require.NoError(t, DB.First(&migrated, 1).Error)
				assert.Equal(t, "vip", migrated.UpgradeGroup)
				assert.True(t, migrated.AllowWalletOverflow)
				// Historical lifetime usage is intentionally not reconstructed on upgrade.
				assert.Zero(t, migrated.AmountUsedTotal)
				var migratedRecord SubscriptionPreConsumeRecord
				require.NoError(t, DB.Where("request_id = ?", "legacy-refund").First(&migratedRecord).Error)
				assert.Equal(t, SubscriptionAllowedGroups{"vip"}, migratedRecord.AllowedGroups)
			}
			var sub UserSubscription
			require.NoError(t, DB.First(&sub, 1).Error)
			assert.Zero(t, sub.QuotaResetVersion)
			assert.EqualValues(t, 40, sub.AmountUsed)
			var record SubscriptionPreConsumeRecord
			require.NoError(t, DB.Where("request_id = ?", "legacy-refund").First(&record).Error)
			assert.Zero(t, record.QuotaResetVersion)
			assert.Zero(t, record.SettledAmount)
			assert.Zero(t, record.LifecycleVersion)
			require.NoError(t, RefundSubscriptionPreConsume("legacy-refund"))
			require.NoError(t, SettleSubscriptionPreConsume("legacy-settle", 20))
			require.NoError(t, DB.First(&sub, 1).Error)
			assert.EqualValues(t, 40, sub.AmountUsed)
			// The legacy task already charged 20 despite its ledger retaining 10.
			require.NoError(t, AdjustTaskSubscriptionPreConsume("legacy-task", 20, 30))
			require.NoError(t, AdjustTaskSubscriptionPreConsume("legacy-task", 20, 30))
			require.NoError(t, DB.First(&sub, 1).Error)
			assert.EqualValues(t, 50, sub.AmountUsed)
			require.Error(t, DB.Create(&SubscriptionPreConsumeRecord{RequestId: "legacy-settle"}).Error)
			for _, status := range []string{"consumed", "settled", "task_settled", "refunded"} {
				r := SubscriptionPreConsumeRecord{RequestId: "cleanup-" + status, Status: status}
				require.NoError(t, DB.Create(&r).Error)
				require.NoError(t, DB.Model(&r).UpdateColumn("updated_at", GetDBTimestamp()-8*86400).Error)
			}
			removed, err := CleanupSubscriptionPreConsumeRecords(7 * 86400)
			require.NoError(t, err)
			assert.EqualValues(t, 4, removed)
		})
	}
}

func TestSubscriptionTaskCorrectionDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			for _, tc := range []struct {
				name      string
				status    string
				lifecycle int64
				used      int64
				actual    int64
				oldCycle  bool
			}{
				{"modern-poll-first", "consumed", 1, 10, 120, false},
				{"modern-refund-first", "consumed", 1, 10, 0, false},
				{"session-first", "settled", 1, 25, 120, false},
				{"legacy-consumed", "consumed", 0, 25, 120, false},
				{"legacy-refund", "consumed", 0, 25, 0, false},
				{"modern-old-cycle", "consumed", 1, 50, 0, true},
				{"legacy-old-cycle", "consumed", 0, 50, 120, true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					sub := UserSubscription{UserId: 9506, AmountTotal: 100, AmountUsed: tc.used}
					if tc.oldCycle {
						sub.QuotaResetVersion = 1
					}
					require.NoError(t, DB.Create(&sub).Error)
					record := SubscriptionPreConsumeRecord{RequestId: tc.name, UserSubscriptionId: sub.Id, PreConsumed: 10, Status: tc.status, LifecycleVersion: tc.lifecycle}
					if tc.status == "settled" {
						record.SettledAmount = 25
					}
					require.NoError(t, DB.Create(&record).Error)
					require.NoError(t, AdjustTaskSubscriptionPreConsume(tc.name, 25, tc.actual))
					require.NoError(t, AdjustTaskSubscriptionPreConsume(tc.name, 25, tc.actual))
					// Late submission settlement and cancellation cannot override polling.
					require.NoError(t, SettleSubscriptionPreConsume(tc.name, 25))
					require.NoError(t, RefundSubscriptionPreConsume(tc.name))
					require.Error(t, ReserveSubscriptionPreConsume(tc.name, 1))
					require.NoError(t, DB.First(&sub, sub.Id).Error)
					if tc.oldCycle {
						assert.EqualValues(t, 50, sub.AmountUsed)
					} else {
						assert.Equal(t, tc.actual, sub.AmountUsed)
					}
					require.NoError(t, DB.First(&record, record.Id).Error)
					assert.Equal(t, "task_settled", record.Status)
					assert.Equal(t, tc.actual, record.SettledAmount)
					if tc.actual != 0 {
						require.NoError(t, AdjustTaskSubscriptionPreConsume(tc.name, tc.actual, 0))
					}
					// The stale 25 -> 120 operation must not charge after a final refund.
					require.Error(t, AdjustTaskSubscriptionPreConsume(tc.name, 25, 120))
					require.NoError(t, DB.First(&sub, sub.Id).Error)
					if tc.oldCycle {
						assert.EqualValues(t, 50, sub.AmountUsed)
					} else {
						assert.Zero(t, sub.AmountUsed)
					}
				})
			}
			require.ErrorIs(t, AdjustTaskSubscriptionPreConsume("missing", 1, 0), gorm.ErrRecordNotFound)
		})
	}
}

func TestSubscriptionRequestConcurrentDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			nodes := []*gorm.DB{DB, DB}
			if dialect != "sqlite" {
				pool, err := DB.DB()
				require.NoError(t, err)
				pool.SetMaxOpenConns(8)
				second, _, err := chooseDB("TEST_"+strings.ToUpper(dialect)+"_DSN", false)
				require.NoError(t, err)
				secondPool, err := second.DB()
				require.NoError(t, err)
				secondPool.SetMaxOpenConns(8)
				t.Cleanup(func() { require.NoError(t, secondPool.Close()) })
				nodes[1] = second
			}
			plan := SubscriptionPlan{Title: "Concurrent lifecycle", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
			require.NoError(t, DB.Create(&plan).Error)
			sub := UserSubscription{UserId: 9504, PlanId: plan.Id, AmountTotal: 20, Status: "active", EndTime: GetDBTimestamp() + 86400}
			require.NoError(t, DB.Create(&sub).Error)
			for _, id := range []string{"charge", "refund"} {
				_, err := PreConsumeUserSubscription(id, sub.UserId, "vip", 10)
				require.NoError(t, err)
			}
			var wg sync.WaitGroup
			start := make(chan struct{})
			errs := make(chan error, 4)
			for i := range 4 {
				wg.Go(func() {
					<-start
					if i%2 == 0 {
						errs <- settleSubscriptionPreConsume(nodes[i/2], "charge", 30)
					} else {
						errs <- RefundSubscriptionPreConsume("refund")
					}
				})
			}
			close(start)
			wg.Wait()
			close(errs)
			for err := range errs {
				require.NoError(t, err)
			}
			var stored UserSubscription
			require.NoError(t, DB.First(&stored, sub.Id).Error)
			assert.EqualValues(t, 30, stored.AmountUsed)
			errs = make(chan error, 2)
			for i := range 2 {
				wg.Go(func() { errs <- adjustTaskSubscriptionPreConsume(nodes[i], "charge", 30, 0) })
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				require.NoError(t, err)
			}
			require.NoError(t, DB.First(&stored, sub.Id).Error)
			assert.Zero(t, stored.AmountUsed)
			// A refund/settle race must have exactly one financial outcome.
			_, err := PreConsumeUserSubscription("race", sub.UserId, "vip", 10)
			require.NoError(t, err)
			start = make(chan struct{})
			errs = make(chan error, 2)
			wg.Go(func() { <-start; errs <- RefundSubscriptionPreConsume("race") })
			wg.Go(func() { <-start; errs <- settleSubscriptionPreConsume(nodes[1], "race", 15) })
			close(start)
			wg.Wait()
			close(errs)
			for err := range errs {
				if err != nil {
					require.Contains(t, err.Error(), "cannot be settled")
				}
			}
			var record SubscriptionPreConsumeRecord
			require.NoError(t, DB.Where("request_id = ?", "race").First(&record).Error)
			require.NoError(t, DB.First(&stored, sub.Id).Error)
			if record.Status == "refunded" {
				assert.Zero(t, stored.AmountUsed)
			} else {
				assert.Equal(t, "settled", record.Status)
				assert.EqualValues(t, 15, stored.AmountUsed)
			}
			// Independent pools race polling against submission settlement.
			for _, actual := range []int64{0, 120} {
				taskSub := UserSubscription{UserId: 9505, PlanId: plan.Id, AmountTotal: 20, Status: "active", EndTime: GetDBTimestamp() + 86400}
				require.NoError(t, DB.Create(&taskSub).Error)
				id := fmt.Sprintf("task-race-%d", actual)
				require.NoError(t, DB.Create(&SubscriptionPreConsumeRecord{RequestId: id, UserSubscriptionId: taskSub.Id, PreConsumed: 10, LifecycleVersion: 1, Status: "consumed"}).Error)
				require.NoError(t, DB.Model(&taskSub).Update("amount_used", 10).Error)
				start = make(chan struct{})
				errs = make(chan error, 3)
				wg.Go(func() { <-start; errs <- settleSubscriptionPreConsume(nodes[0], id, 25) })
				for range 2 {
					wg.Go(func() { <-start; errs <- adjustTaskSubscriptionPreConsume(nodes[1], id, 25, actual) })
				}
				close(start)
				wg.Wait()
				close(errs)
				for err := range errs {
					require.NoError(t, err)
				}
				require.NoError(t, DB.First(&taskSub, taskSub.Id).Error)
				assert.Equal(t, actual, taskSub.AmountUsed)
			}
		})
	}
}
