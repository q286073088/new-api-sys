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
