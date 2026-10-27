package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Subscription schema from the latest release v1.0.0-rc.42 (verified 2026-10-09).
// https://github.com/QuantumNous/new-api/blob/v1.0.0-rc.42/model/subscription.go
type subscriptionPlanBeforeGroups struct {
	Id int `json:"id"`

	Title    string `json:"title" gorm:"type:varchar(128);not null"`
	Subtitle string `json:"subtitle" gorm:"type:varchar(255);default:''"`

	// Display money amount (follow existing code style: float64 for money)
	PriceAmount float64 `json:"price_amount" gorm:"type:decimal(10,6);not null;default:0"`
	Currency    string  `json:"currency" gorm:"type:varchar(8);not null;default:'USD'"`

	DurationUnit  string `json:"duration_unit" gorm:"type:varchar(16);not null;default:'month'"`
	DurationValue int    `json:"duration_value" gorm:"type:int;not null;default:1"`
	CustomSeconds int64  `json:"custom_seconds" gorm:"type:bigint;not null;default:0"`

	Enabled   bool `json:"enabled" gorm:"default:true"`
	SortOrder int  `json:"sort_order" gorm:"type:int;default:0"`

	AllowBalancePay *bool `json:"allow_balance_pay"`

	// Allow falling back to wallet balance after subscription quota is exhausted (empty = true)
	AllowWalletOverflow *bool `json:"allow_wallet_overflow"`

	StripePriceId         string `json:"stripe_price_id" gorm:"type:varchar(128);default:''"`
	CreemProductId        string `json:"creem_product_id" gorm:"type:varchar(128);default:''"`
	WaffoPancakeProductId string `json:"waffo_pancake_product_id" gorm:"type:varchar(128);default:''"`

	// Max purchases per user (0 = unlimited)
	MaxPurchasePerUser int `json:"max_purchase_per_user" gorm:"type:int;default:0"`

	// Upgrade user group after purchase (empty = no change)
	UpgradeGroup string `json:"upgrade_group" gorm:"type:varchar(64);default:''"`

	// Downgrade user group on expiry (empty = revert to the group held before purchase)
	DowngradeGroup string `json:"downgrade_group" gorm:"type:varchar(64);default:''"`

	// Total quota (amount in quota units, 0 = unlimited)
	TotalAmount int64 `json:"total_amount" gorm:"type:bigint;not null;default:0"`

	// Quota reset period for plan
	QuotaResetPeriod        string `json:"quota_reset_period" gorm:"type:varchar(16);default:'never'"`
	QuotaResetCustomSeconds int64  `json:"quota_reset_custom_seconds" gorm:"type:bigint;default:0"`

	CreatedAt int64 `json:"created_at" gorm:"bigint"`
	UpdatedAt int64 `json:"updated_at" gorm:"bigint"`
}

type subscriptionRecordBeforeGroups struct {
	Id                 int    `json:"id"`
	RequestId          string `json:"request_id" gorm:"type:varchar(64);uniqueIndex"`
	UserId             int    `json:"user_id" gorm:"index"`
	UserSubscriptionId int    `json:"user_subscription_id" gorm:"index"`
	PreConsumed        int64  `json:"pre_consumed" gorm:"type:bigint;not null;default:0"`
	Status             string `json:"status" gorm:"type:varchar(32);index"` // consumed/refunded
	CreatedAt          int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt          int64  `json:"updated_at" gorm:"bigint;index"`
}

func (subscriptionPlanBeforeGroups) TableName() string   { return "subscription_plans" }
func (subscriptionRecordBeforeGroups) TableName() string { return "subscription_pre_consume_records" }

func TestSubscriptionGroupsDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		for _, upgrade := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/upgrade_%t", dialect, upgrade), func(t *testing.T) {
				setupReferralDatabase(t, dialect, upgrade)
				if upgrade {
					require.NoError(t, DB.AutoMigrate(&subscriptionPlanBeforeGroups{}, &subscriptionRecordBeforeGroups{}, &UserSubscription{}))
					require.NoError(t, DB.Create(&subscriptionPlanBeforeGroups{Id: 10, Title: "Legacy", PriceAmount: 138, DurationUnit: "day", DurationValue: 28, TotalAmount: 92000, QuotaResetPeriod: "custom", QuotaResetCustomSeconds: 604800}).Error)
					require.NoError(t, DB.Create(&subscriptionRecordBeforeGroups{RequestId: "old-record", UserId: 1, UserSubscriptionId: 99, PreConsumed: 12, Status: "refunded"}).Error)
				}
				require.NoError(t, migrateDB())
				require.NoError(t, migrateDB())
				if upgrade {
					var legacy SubscriptionPlan
					require.NoError(t, DB.First(&legacy, 10).Error)
					assert.Empty(t, legacy.AllowedGroups)
					assert.EqualValues(t, 138, legacy.PriceAmount)
					assert.EqualValues(t, 604800, legacy.QuotaResetCustomSeconds)
					var historical SubscriptionPreConsumeRecord
					require.NoError(t, DB.Where("request_id = ?", "old-record").First(&historical).Error)
					assert.EqualValues(t, 12, historical.PreConsumed)
					assert.Empty(t, historical.AllowedGroups)
					assert.Error(t, DB.Create(&SubscriptionPreConsumeRecord{RequestId: "old-record"}).Error, "request IDs remain unique")
				}
				now := GetDBTimestamp()
				plans := []SubscriptionPlan{
					{Id: 101, Title: "Other", AllowedGroups: SubscriptionAllowedGroups{"other"}},
					{Id: 102, Title: "Small", AllowedGroups: SubscriptionAllowedGroups{"vip"}},
					{Id: 103, Title: "Main", AllowedGroups: SubscriptionAllowedGroups{"vip", "backup"}},
					{Id: 104, Title: "Legacy unrestricted"},
				}
				for i := range plans {
					require.NoError(t, DB.Create(&plans[i]).Error)
					t.Cleanup(func() { InvalidateSubscriptionPlanCache(plans[i].Id) })
				}
				subs := []UserSubscription{
					{Id: 1, UserId: 1, PlanId: 101, AmountTotal: 1000, EndTime: now + 1000, Status: "active", AllowWalletOverflow: false},
					{Id: 2, UserId: 1, PlanId: 102, AmountTotal: 5, EndTime: now + 2000, Status: "active", AllowWalletOverflow: true},
					{Id: 3, UserId: 1, PlanId: 103, AmountTotal: 100, EndTime: now + 3000, Status: "active", AllowWalletOverflow: true},
					{Id: 4, UserId: 2, PlanId: 104, AmountTotal: 100, EndTime: now + 3000, Status: "active", AllowWalletOverflow: true},
				}
				require.NoError(t, DB.Create(&subs).Error)
				selected, err := PreConsumeUserSubscription("selected", 1, "vip", 10)
				require.NoError(t, err)
				assert.Equal(t, 3, selected.UserSubscriptionId)
				assert.Equal(t, SubscriptionAllowedGroups{"vip", "backup"}, selected.AllowedGroups)
				first, err := PreConsumeUserSubscription("earliest", 1, "vip", 1)
				require.NoError(t, err)
				assert.Equal(t, 2, first.UserSubscriptionId)
				_, err = PreConsumeUserSubscription("outside", 1, "outside", 1)
				var unavailable *SubscriptionQuotaError
				require.ErrorAs(t, err, &unavailable)
				assert.True(t, unavailable.NoMatchingGroup)
				assert.True(t, unavailable.AllowWallet)
				_, err = PreConsumeUserSubscription("exhausted", 1, "vip", 1000)
				require.ErrorAs(t, err, &unavailable)
				assert.False(t, unavailable.NoMatchingGroup)
				assert.True(t, unavailable.AllowWallet)
				require.NoError(t, DB.Model(&UserSubscription{}).Where("id = ?", 2).Update("allow_wallet_overflow", false).Error)
				_, err = PreConsumeUserSubscription("strict", 1, "vip", 1000)
				require.ErrorAs(t, err, &unavailable)
				assert.False(t, unavailable.AllowWallet)
				_, err = PreConsumeUserSubscription("legacy", 2, "any-concrete-group", 7)
				require.NoError(t, err)
				_, err = PreConsumeUserSubscription("unresolved", 2, "auto", 7)
				require.Error(t, err)
				// Populate the cache, then imitate an edit made on another instance.
				cached, err := GetSubscriptionPlanById(103)
				require.NoError(t, err)
				require.NoError(t, DB.Model(&SubscriptionPlan{}).Where("id = ?", 103).Update("allowed_groups", SubscriptionAllowedGroups{"new"}).Error)
				stale, err := GetSubscriptionPlanById(103)
				require.NoError(t, err)
				assert.Equal(t, cached.AllowedGroups, stale.AllowedGroups)
				_, err = PreConsumeUserSubscription("old-group", 1, "backup", 10)
				require.ErrorAs(t, err, &unavailable)
				assert.True(t, unavailable.NoMatchingGroup)
				changed, err := PreConsumeUserSubscription("new-group", 1, "new", 10)
				require.NoError(t, err)
				assert.Equal(t, 3, changed.UserSubscriptionId)
				replay, err := PreConsumeUserSubscription("selected", 1, "vip", 10)
				require.NoError(t, err)
				assert.Equal(t, selected.AllowedGroups, replay.AllowedGroups)
				require.NoError(t, PostConsumeUserSubscriptionDelta(selected.UserSubscriptionId, 2))
				// Two callers refunding the same failed reservation must return it once.
				var wg sync.WaitGroup
				results := make(chan error, 2)
				for range 2 {
					wg.Go(func() { results <- RefundSubscriptionPreConsume("selected") })
				}
				wg.Wait()
				close(results)
				for err := range results {
					require.NoError(t, err)
				}
				var remaining UserSubscription
				require.NoError(t, DB.First(&remaining, 3).Error)
				assert.EqualValues(t, 12, remaining.AmountUsed)
				_, err = PreConsumeUserSubscription("selected", 1, "vip", 10)
				require.Error(t, err)
				require.NoError(t, DB.Model(&SubscriptionPlan{}).Where("id = ?", 103).Update("allowed_groups", `{"invalid":true}`).Error)
				_, err = PreConsumeUserSubscription("corrupt", 1, "new", 1)
				require.Error(t, err)
				assert.NotErrorAs(t, err, &unavailable)
			})
		}
	}
}

func TestSubscriptionPreConsumeConcurrentMySQL(t *testing.T) {
	setupReferralDatabase(t, "mysql", false)
	sqlDB, err := DB.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(24)
	sqlDB.SetMaxIdleConns(24)
	var isolationBefore string
	require.NoError(t, DB.Raw("SELECT @@SESSION.transaction_isolation").Scan(&isolationBefore).Error)

	const workers = 12
	const requestPrefix = "parallel-different-request-"
	now := GetDBTimestamp()
	plan := SubscriptionPlan{Title: "Concurrent pre-consume", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
	require.NoError(t, DB.Create(&plan).Error)
	subs := make([]UserSubscription, workers)
	for i := range subs {
		subs[i] = UserSubscription{Id: 8000 + i, UserId: 9000 + i, PlanId: plan.Id, AmountTotal: 1000, EndTime: now + 3600, Status: "active"}
	}
	require.NoError(t, DB.Create(&subs).Error)

	// Hold every distinct request at the INSERT boundary. Under MySQL's default
	// REPEATABLE READ this reproduces the missing-key gap-lock race; the
	// pre-consume transaction must not deadlock when requests arrive at once.
	ready := make(chan struct{}, workers)
	start := make(chan struct{})
	const callbackName = "test:subscription-preconsume-concurrent-insert"
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register(callbackName, func(tx *gorm.DB) {
		record, ok := tx.Statement.Dest.(*SubscriptionPreConsumeRecord)
		if !ok || !strings.HasPrefix(record.RequestId, requestPrefix) {
			return
		}
		select {
		case <-start:
			return // A retried transaction must not join the barrier again.
		default:
		}
		ready <- struct{}{}
		<-start
	}))
	t.Cleanup(func() { _ = DB.Callback().Create().Remove(callbackName) })

	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			_, err := PreConsumeUserSubscription(fmt.Sprintf("%s%d", requestPrefix, i), 9000+i, "vip", 10)
			errs <- err
		})
	}
	for range workers {
		select {
		case <-ready:
		case <-time.After(15 * time.Second):
			close(start)
			wg.Wait()
			t.Fatal("concurrent requests did not all reach the insert boundary")
		}
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	var recordCount int64
	require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("request_id LIKE ?", requestPrefix+"%").Count(&recordCount).Error)
	assert.EqualValues(t, workers, recordCount)
	for i := range subs {
		var sub UserSubscription
		require.NoError(t, DB.First(&sub, subs[i].Id).Error)
		assert.EqualValues(t, 10, sub.AmountUsed)
	}

	// Same request ID concurrently submitted by its owner remains idempotent.
	const replayWorkers = 8
	replayResults := make(chan *SubscriptionPreConsumeResult, replayWorkers)
	replayErrors := make(chan error, replayWorkers)
	for range replayWorkers {
		wg.Go(func() {
			result, err := PreConsumeUserSubscription("parallel-same-request", 9000, "vip", 10)
			replayResults <- result
			replayErrors <- err
		})
	}
	wg.Wait()
	close(replayErrors)
	for err := range replayErrors {
		require.NoError(t, err)
	}
	close(replayResults)
	for result := range replayResults {
		require.NotNil(t, result)
		assert.EqualValues(t, 10, result.PreConsumed)
	}
	var ownerSubscription UserSubscription
	require.NoError(t, DB.First(&ownerSubscription, subs[0].Id).Error)
	assert.EqualValues(t, 20, ownerSubscription.AmountUsed, "same request ID must reserve quota only once")
	require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("request_id = ?", "parallel-same-request").Count(&recordCount).Error)
	assert.EqualValues(t, 1, recordCount)

	// Exhaust the subscription exactly once: waiters must see the winner's
	// request record even when there is no remaining quota for another debit.
	require.NoError(t, DB.Model(&UserSubscription{}).Where("id = ?", subs[0].Id).Update("amount_total", 30).Error)
	exactErrors := make(chan error, replayWorkers)
	for range replayWorkers {
		wg.Go(func() {
			_, err := PreConsumeUserSubscription("parallel-exact-quota", 9000, "vip", 10)
			exactErrors <- err
		})
	}
	wg.Wait()
	close(exactErrors)
	for err := range exactErrors {
		require.NoError(t, err)
	}
	require.NoError(t, DB.First(&ownerSubscription, subs[0].Id).Error)
	assert.EqualValues(t, 30, ownerSubscription.AmountUsed)

	// Independent IDs for the same subscriber still serialize on its quota row.
	require.NoError(t, DB.Model(&UserSubscription{}).Where("id = ?", subs[1].Id).Update("amount_total", 50).Error)
	var successful atomic.Int32
	var exhausted atomic.Int32
	quotaErrors := make(chan error, replayWorkers)
	for i := range replayWorkers {
		wg.Go(func() {
			_, err := PreConsumeUserSubscription(fmt.Sprintf("same-subscriber-%d", i), 9001, "vip", 10)
			var quotaErr *SubscriptionQuotaError
			switch {
			case err == nil:
				successful.Add(1)
			case errors.As(err, &quotaErr):
				exhausted.Add(1)
			default:
				quotaErrors <- err
			}
		})
	}
	wg.Wait()
	close(quotaErrors)
	for err := range quotaErrors {
		require.NoError(t, err)
	}
	assert.EqualValues(t, 4, successful.Load())
	assert.EqualValues(t, 4, exhausted.Load())
	var limited UserSubscription
	require.NoError(t, DB.First(&limited, subs[1].Id).Error)
	assert.EqualValues(t, 50, limited.AmountUsed, "quota must never be overspent")

	var isolationAfter string
	require.NoError(t, DB.Raw("SELECT @@SESSION.transaction_isolation").Scan(&isolationAfter).Error)
	assert.Equal(t, isolationBefore, isolationAfter, "transaction isolation must not change the session default")
}

func TestSubscriptionPreConsumeSkipsLockedNonMatchingGroupSubscriptions(t *testing.T) {
	for _, dialect := range []string{"mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			sqlDB, err := DB.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(4)

			now := GetDBTimestamp()
			plans := []SubscriptionPlan{
				{Title: "Earlier non-matching plan", AllowedGroups: SubscriptionAllowedGroups{"other"}},
				{Title: "Matching plan", AllowedGroups: SubscriptionAllowedGroups{"vip"}},
			}
			require.NoError(t, DB.Create(&plans).Error)
			subs := []UserSubscription{
				{Id: 8101, UserId: 9101, PlanId: plans[0].Id, AmountTotal: 100, EndTime: now + 1800, Status: "active"},
				{Id: 8102, UserId: 9101, PlanId: plans[1].Id, AmountTotal: 100, EndTime: now + 3600, Status: "active"},
			}
			require.NoError(t, DB.Create(&subs).Error)

			locked := make(chan error, 1)
			release := make(chan struct{})
			var releaseOnce sync.Once
			releaseLock := func() { releaseOnce.Do(func() { close(release) }) }
			t.Cleanup(releaseLock)
			lockDone := make(chan error, 1)
			go func() {
				lockDone <- DB.Transaction(func(tx *gorm.DB) error {
					var sub UserSubscription
					if err := lockForUpdate(tx).First(&sub, subs[0].Id).Error; err != nil {
						return err
					}
					locked <- nil
					<-release
					return nil
				})
			}()
			select {
			case err := <-locked:
				require.NoError(t, err)
			case <-time.After(5 * time.Second):
				releaseLock()
				require.NoError(t, <-lockDone)
				t.Fatal("could not acquire the unrelated subscription lock")
			}

			type preConsumeOutcome struct {
				result *SubscriptionPreConsumeResult
				err    error
			}
			outcome := make(chan preConsumeOutcome, 1)
			go func() {
				result, err := PreConsumeUserSubscription("skip-nonmatching-locked-subscription", 9101, "vip", 10)
				outcome <- preConsumeOutcome{result: result, err: err}
			}()

			completedWhileLocked := false
			var preConsume preConsumeOutcome
			select {
			case preConsume = <-outcome:
				completedWhileLocked = true
			case <-time.After(2 * time.Second):
			}
			releaseLock()
			require.NoError(t, <-lockDone)
			if !completedWhileLocked {
				select {
				case preConsume = <-outcome:
				case <-time.After(5 * time.Second):
					t.Fatal("pre-consume did not finish after the unrelated lock was released")
				}
			}
			require.NoError(t, preConsume.err)
			require.NotNil(t, preConsume.result)
			assert.Equal(t, subs[1].Id, preConsume.result.UserSubscriptionId)
			assert.True(t, completedWhileLocked, "pre-consume must not wait for a subscription whose plan excludes the requested group")
		})
	}
}

func TestSubscriptionPreConsumeSkipsLockedExhaustedSubscription(t *testing.T) {
	for _, dialect := range []string{"mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			sqlDB, err := DB.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(4)

			now := GetDBTimestamp()
			plan := SubscriptionPlan{Title: "Exhausted subscription", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
			require.NoError(t, DB.Create(&plan).Error)
			subs := []UserSubscription{
				{Id: 8151, UserId: 9151, PlanId: plan.Id, AmountTotal: 10, AmountUsed: 10, NextResetTime: now + 3600, EndTime: now + 7200, Status: "active"},
				{Id: 8152, UserId: 9151, PlanId: plan.Id, AmountTotal: 100, EndTime: now + 10800, Status: "active"},
			}
			require.NoError(t, DB.Create(&subs).Error)

			locked := make(chan error, 1)
			release := make(chan struct{})
			var releaseOnce sync.Once
			releaseLock := func() { releaseOnce.Do(func() { close(release) }) }
			t.Cleanup(releaseLock)
			lockDone := make(chan error, 1)
			go func() {
				lockDone <- DB.Transaction(func(tx *gorm.DB) error {
					var current UserSubscription
					if err := lockForUpdate(tx).First(&current, subs[0].Id).Error; err != nil {
						return err
					}
					locked <- nil
					<-release
					return nil
				})
			}()
			select {
			case err := <-locked:
				require.NoError(t, err)
			case <-time.After(5 * time.Second):
				releaseLock()
				require.NoError(t, <-lockDone)
				t.Fatal("could not acquire the exhausted subscription lock")
			}

			type preConsumeOutcome struct {
				result *SubscriptionPreConsumeResult
				err    error
			}
			outcome := make(chan preConsumeOutcome, 1)
			go func() {
				result, err := PreConsumeUserSubscription("skip-locked-exhausted-subscription", 9151, "vip", 10)
				outcome <- preConsumeOutcome{result: result, err: err}
			}()

			completedWhileLocked := false
			var preConsume preConsumeOutcome
			select {
			case preConsume = <-outcome:
				completedWhileLocked = true
			case <-time.After(2 * time.Second):
			}
			releaseLock()
			require.NoError(t, <-lockDone)
			if !completedWhileLocked {
				select {
				case preConsume = <-outcome:
				case <-time.After(5 * time.Second):
					t.Fatal("pre-consume did not finish after the exhausted row lock was released")
				}
			}
			require.NoError(t, preConsume.err)
			require.NotNil(t, preConsume.result)
			assert.True(t, completedWhileLocked, "an exhausted subscription must be filtered before it can block on its row lock")
			assert.Equal(t, subs[1].Id, preConsume.result.UserSubscriptionId)
		})
	}
}

func TestSubscriptionPreConsumeDoesNotScanUnusedMalformedPlanGroups(t *testing.T) {
	setupReferralDatabase(t, "sqlite", false)
	now := GetDBTimestamp()
	plans := []SubscriptionPlan{
		{Title: "Usable plan", AllowedGroups: SubscriptionAllowedGroups{"vip"}},
		{Title: "Unused malformed plan", AllowedGroups: SubscriptionAllowedGroups{"other"}},
	}
	require.NoError(t, DB.Create(&plans).Error)
	subs := []UserSubscription{
		{Id: 8161, UserId: 9161, PlanId: plans[0].Id, AmountTotal: 100, EndTime: now + 1800, Status: "active"},
		{Id: 8162, UserId: 9161, PlanId: plans[1].Id, AmountTotal: 100, EndTime: now + 3600, Status: "active"},
	}
	require.NoError(t, DB.Create(&subs).Error)
	require.NoError(t, DB.Model(&SubscriptionPlan{}).Where("id = ?", plans[1].Id).Update("allowed_groups", `{"invalid":true}`).Error)

	result, err := PreConsumeUserSubscription("unused-malformed-plan-groups", 9161, "vip", 10)
	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, subs[0].Id, result.UserSubscriptionId)
}

func TestSubscriptionPreConsumeRetriesMySQLLockTimeout(t *testing.T) {
	setupReferralDatabase(t, "mysql", false)
	sqlDB, err := DB.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(4)

	var lockWaitBefore int
	require.NoError(t, DB.Raw("SELECT @@SESSION.innodb_lock_wait_timeout").Scan(&lockWaitBefore).Error)
	timedOut := make(chan struct{}, 1)
	// Pre-consume takes the quota row lock with a conditional UPDATE, so the
	// 1205 surfaces on the update callbacks rather than on a locking read.
	const queryCallbackName = "test:subscription-lock-timeout-query"
	require.NoError(t, DB.Callback().Query().After("gorm:query").Register(queryCallbackName, func(tx *gorm.DB) {
		var mysqlErr *mysql.MySQLError
		if errors.As(tx.Error, &mysqlErr) && mysqlErr.Number == 1205 {
			select {
			case timedOut <- struct{}{}:
			default:
			}
		}
	}))
	t.Cleanup(func() { require.NoError(t, DB.Callback().Query().Remove(queryCallbackName)) })
	const updateCallbackName = "test:subscription-lock-timeout-update"
	require.NoError(t, DB.Callback().Update().After("gorm:update").Register(updateCallbackName, func(tx *gorm.DB) {
		var mysqlErr *mysql.MySQLError
		if errors.As(tx.Error, &mysqlErr) && mysqlErr.Number == 1205 {
			select {
			case timedOut <- struct{}{}:
			default:
			}
		}
	}))
	t.Cleanup(func() { require.NoError(t, DB.Callback().Update().Remove(updateCallbackName)) })
	now := GetDBTimestamp()
	plan := SubscriptionPlan{Title: "Lock timeout retry", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
	require.NoError(t, DB.Create(&plan).Error)
	sub := UserSubscription{Id: 8201, UserId: 9201, PlanId: plan.Id, AmountTotal: 100, EndTime: now + 3600, Status: "active"}
	require.NoError(t, DB.Create(&sub).Error)

	locked := make(chan error, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseLock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseLock)
	lockDone := make(chan error, 1)
	go func() {
		lockDone <- DB.Transaction(func(tx *gorm.DB) error {
			var current UserSubscription
			if err := lockForUpdate(tx).First(&current, sub.Id).Error; err != nil {
				return err
			}
			locked <- nil
			<-release
			return nil
		})
	}()
	select {
	case err := <-locked:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		releaseLock()
		require.NoError(t, <-lockDone)
		t.Fatal("could not acquire the subscription lock")
	}

	type preConsumeOutcome struct {
		result *SubscriptionPreConsumeResult
		err    error
	}
	outcome := make(chan preConsumeOutcome, 1)
	started := time.Now()
	go func() {
		result, err := PreConsumeUserSubscription("retry-after-lock-timeout", sub.UserId, "vip", 10)
		outcome <- preConsumeOutcome{result: result, err: err}
	}()
	observedTimeout := false
	select {
	case <-timedOut:
		observedTimeout = true
	case <-time.After(6 * time.Second):
	}
	releaseLock()
	require.NoError(t, <-lockDone)
	select {
	case result := <-outcome:
		assert.Less(t, time.Since(started), 8*time.Second, "MySQL lock timeout must be bounded and the rolled-back reservation retried")
		require.NoError(t, result.err)
		require.NotNil(t, result.result)
		assert.EqualValues(t, 10, result.result.PreConsumed)
	case <-time.After(8 * time.Second):
		t.Fatal("pre-consume did not retry after the lock was released")
	}
	assert.True(t, observedTimeout, "a real MySQL 1205 must trigger before releasing the blocking transaction")

	var lockWaitAfter int
	require.NoError(t, DB.Raw("SELECT @@SESSION.innodb_lock_wait_timeout").Scan(&lockWaitAfter).Error)
	assert.Equal(t, lockWaitBefore, lockWaitAfter, "pre-consume must restore the pooled MySQL session setting")
	var recordCount int64
	require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("request_id = ?", "retry-after-lock-timeout").Count(&recordCount).Error)
	assert.EqualValues(t, 1, recordCount, "only the successful retry may persist a reservation")
	var current UserSubscription
	require.NoError(t, DB.First(&current, sub.Id).Error)
	assert.EqualValues(t, 10, current.AmountUsed)
}

func TestSubscriptionPreConsumeRequestOwnership(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			now := GetDBTimestamp()
			plan := SubscriptionPlan{Title: "Request ownership", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
			require.NoError(t, DB.Create(&plan).Error)
			subs := []UserSubscription{
				{UserId: 9500, PlanId: plan.Id, AmountTotal: 100, EndTime: now + 3600, Status: "active"},
				{UserId: 9501, PlanId: plan.Id, AmountTotal: 100, EndTime: now + 3600, Status: "active"},
			}
			require.NoError(t, DB.Create(&subs).Error)
			const requestID = "request-owner-collision"
			results := make(chan error, len(subs))
			if dialect == "sqlite" {
				for _, sub := range subs {
					_, err := PreConsumeUserSubscription(requestID, sub.UserId, "vip", 10)
					results <- err
				}
			} else {
				// Force different users to race on the same unique ID. The losing
				// INSERT must roll back and must not reuse another user's charge.
				ready := make(chan struct{}, len(subs))
				start := make(chan struct{})
				const callbackName = "test:subscription-request-owner-insert"
				require.NoError(t, DB.Callback().Create().Before("gorm:create").Register(callbackName, func(tx *gorm.DB) {
					record, ok := tx.Statement.Dest.(*SubscriptionPreConsumeRecord)
					if !ok || record.RequestId != requestID {
						return
					}
					select {
					case <-start:
						return
					default:
					}
					ready <- struct{}{}
					<-start
				}))
				t.Cleanup(func() { _ = DB.Callback().Create().Remove(callbackName) })
				var wg sync.WaitGroup
				for _, sub := range subs {
					wg.Go(func() {
						_, err := PreConsumeUserSubscription(requestID, sub.UserId, "vip", 10)
						results <- err
					})
				}
				for range subs {
					select {
					case <-ready:
					case <-time.After(15 * time.Second):
						close(start)
						wg.Wait()
						t.Fatal("request collision did not reach the insert boundary")
					}
				}
				close(start)
				wg.Wait()
			}
			close(results)
			successes := 0
			for err := range results {
				if err == nil {
					successes++
				} else {
					assert.ErrorContains(t, err, "subscription pre-consume unavailable or already refunded")
				}
			}
			assert.Equal(t, 1, successes)
			var record SubscriptionPreConsumeRecord
			require.NoError(t, DB.Where("request_id = ?", requestID).First(&record).Error)
			for _, sub := range subs {
				var current UserSubscription
				require.NoError(t, DB.First(&current, sub.Id).Error)
				if sub.UserId == record.UserId {
					assert.EqualValues(t, 10, current.AmountUsed)
				} else {
					assert.Zero(t, current.AmountUsed, "another user's duplicate ID must not debit quota")
				}
			}
			require.NoError(t, RefundSubscriptionPreConsume(requestID))
			result, err := PreConsumeUserSubscription(requestID, record.UserId, "vip", 10)
			require.ErrorContains(t, err, "subscription pre-consume unavailable or already refunded")
			assert.Nil(t, result, "a refunded reservation must not be revived")
			var owner UserSubscription
			require.NoError(t, DB.First(&owner, record.UserSubscriptionId).Error)
			assert.Zero(t, owner.AmountUsed)
		})
	}
}

func TestSubscriptionPreConsumeTransactionRollback(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			now := GetDBTimestamp()
			plan := SubscriptionPlan{Title: "Reservation rollback", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
			require.NoError(t, DB.Create(&plan).Error)
			sub := UserSubscription{UserId: 9400, PlanId: plan.Id, AmountTotal: 1000, EndTime: now + 3600, Status: "active"}
			require.NoError(t, DB.Create(&sub).Error)

			var deadlockErr error = &mysql.MySQLError{Number: 1213}
			var lockTimeoutErr error = &mysql.MySQLError{Number: 1205}
			if dialect == "postgres" {
				deadlockErr = &pgconn.PgError{Code: "40P01"}
				lockTimeoutErr = errors.New("non-retryable PostgreSQL statement timeout")
			}

			// Fail after both the request record and quota update have executed.
			// Every retry must start a fresh transaction; no failed attempt can
			// leave either half of a reservation behind.
			var expectedUsed int64
			for _, tc := range []struct {
				name         string
				failures     int32
				err          error
				wantAttempts int32
				wantSuccess  bool
			}{
				{name: "deadlock_then_success", failures: 2, err: fmt.Errorf("wrapped: %w", deadlockErr), wantAttempts: 3, wantSuccess: true},
				{name: "deadlock_limit", failures: 5, err: deadlockErr, wantAttempts: 3},
				{name: "non_retryable_error", failures: 5, err: errors.New("database unavailable"), wantAttempts: 1},
				{name: "lock_timeout_then_success", failures: 2, err: lockTimeoutErr, wantAttempts: 3, wantSuccess: true},
				{name: "lock_timeout_limit", failures: 5, err: lockTimeoutErr, wantAttempts: 3},
			} {
				t.Run(tc.name, func(t *testing.T) {
					if strings.HasPrefix(tc.name, "lock_timeout") && dialect != "mysql" {
						t.Skip("MySQL lock-wait timeout recovery")
					}
					var attempts atomic.Int32
					callbackName := "test:subscription-reservation-rollback"
					require.NoError(t, DB.Callback().Update().After("gorm:update").Register(callbackName, func(tx *gorm.DB) {
						if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "user_subscriptions" && attempts.Add(1) <= tc.failures {
							_ = tx.AddError(tc.err)
						}
					}))
					t.Cleanup(func() { require.NoError(t, DB.Callback().Update().Remove(callbackName)) })
					requestID := "rollback-" + tc.name
					result, err := PreConsumeUserSubscription(requestID, sub.UserId, "vip", 10)
					if tc.wantSuccess {
						require.NoError(t, err)
						require.NotNil(t, result)
						assert.EqualValues(t, 10, result.PreConsumed)
					} else {
						require.ErrorIs(t, err, tc.err)
						assert.Nil(t, result)
					}
					assert.Equal(t, tc.wantAttempts, attempts.Load())
					var records int64
					require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("request_id = ?", requestID).Count(&records).Error)
					if tc.wantSuccess {
						assert.EqualValues(t, 1, records)
						expectedUsed += 10
					} else {
						assert.Zero(t, records)
					}
					var current UserSubscription
					require.NoError(t, DB.First(&current, sub.Id).Error)
					assert.Equal(t, expectedUsed, current.AmountUsed, "only the successful reservation may debit quota")
				})
			}
		})
	}
}

func TestSubscriptionGroupsValidationAndCustomReset(t *testing.T) {
	original := ratio_setting.GroupRatio2JSONString()
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"vip":2}`))
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(original)) })
	var groups SubscriptionAllowedGroups
	require.Error(t, groups.Scan(""))
	require.NoError(t, groups.Scan(nil))
	assert.Empty(t, groups)
	require.NoError(t, common.Unmarshal([]byte(`["vip","vip","default"]`), &groups))
	assert.Equal(t, SubscriptionAllowedGroups{"vip", "default"}, groups)
	require.NoError(t, groups.Validate())
	assert.Equal(t, 2.0, ratio_setting.GetGroupRatio("vip"))
	for _, raw := range []string{`null`, `["auto"]`, `[""]`, `[null]`, `{}`, `[1]`, `[" vip"]`} {
		assert.Error(t, common.Unmarshal([]byte(raw), &groups), raw)
	}
	assert.Error(t, SubscriptionAllowedGroups{"missing"}.Validate())
	plan := &SubscriptionPlan{DurationUnit: "day", DurationValue: 28, QuotaResetPeriod: "custom", QuotaResetCustomSeconds: 604800, TotalAmount: 92000}
	start := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	end, err := calcPlanEndTime(start, plan)
	require.NoError(t, err)
	assert.Equal(t, start.Add(28*24*time.Hour).Unix(), end)
	truncateTables(t)
	require.NoError(t, DB.Create(plan).Error)
	sub := &UserSubscription{UserId: 991, PlanId: plan.Id, AmountTotal: 92000, StartTime: start.Unix(), EndTime: end, LastResetTime: start.Unix(), Status: "active"}
	sub.NextResetTime = calcNextResetTime(start, plan, end)
	require.NoError(t, DB.Create(sub).Error)
	for week := 1; week <= 3; week++ {
		sub.AmountUsed = 12000
		resetAt := start.Add(time.Duration(week) * 7 * 24 * time.Hour).Unix()
		require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return maybeResetUserSubscriptionWithPlanTx(tx, sub, plan, resetAt) }))
		assert.Zero(t, sub.AmountUsed)
		assert.EqualValues(t, 92000, sub.AmountTotal, "unused quota does not accumulate")
	}
	assert.Equal(t, end, calcNextResetTime(time.Unix(sub.LastResetTime, 0), plan, end))
	assert.Zero(t, calcNextResetTime(time.Unix(end, 0), plan, end), "no period beyond expiry")
}

// A retry waiting for another transaction's request id must not already hold
// the shared quota row. Otherwise request-level idempotency blocks unrelated
// requests from the same user's subscription.
func TestSubscriptionPreConsumeClaimsRequestBeforeQuotaLock(t *testing.T) {
	setupReferralDatabase(t, "mysql", false)
	pool, err := DB.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(4)
	now := GetDBTimestamp()
	plan := SubscriptionPlan{Title: "Request-first lock order", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
	require.NoError(t, DB.Create(&plan).Error)
	sub := UserSubscription{UserId: 9701, PlanId: plan.Id, AmountTotal: 100, EndTime: now + 3600, Status: "active"}
	require.NoError(t, DB.Create(&sub).Error)
	prepared, err := PrepareUserSubscriptionPreConsume("request-first-lock", sub.UserId, "vip", 10)
	require.NoError(t, err)

	blocker := DB.Begin()
	require.NoError(t, blocker.Error)
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { assert.NoError(t, blocker.Rollback().Error) }) }
	t.Cleanup(release)
	require.NoError(t, blocker.Create(&SubscriptionPreConsumeRecord{RequestId: prepared.requestId, UserId: sub.UserId,
		UserSubscriptionId: sub.Id, PreConsumed: 10, Status: "consumed"}).Error)

	claiming := make(chan struct{}, 1)
	const callback = "test:request-before-quota-lock"
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "subscription_pre_consume_records" {
			select {
			case claiming <- struct{}{}:
			default:
			}
		}
	}))
	t.Cleanup(func() { assert.NoError(t, DB.Callback().Create().Remove(callback)) })
	finished := make(chan error, 1)
	go func() { _, err := prepared.PreConsume(); finished <- err }()
	select {
	case <-claiming:
	case <-time.After(5 * time.Second):
		release()
		t.Fatal("reservation did not reach request-id claim")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	err = DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current UserSubscription
		return lockForUpdate(tx).First(&current, sub.Id).Error
	})
	assert.NoError(t, err, "waiting for a request id must not hold the shared subscription row")
	release()
	select {
	case err := <-finished:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("reservation did not finish after its request id was released")
	}
	var current UserSubscription
	require.NoError(t, DB.First(&current, sub.Id).Error)
	assert.EqualValues(t, 10, current.AmountUsed)
	var records int64
	require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("request_id = ?", prepared.requestId).Count(&records).Error)
	assert.EqualValues(t, 1, records)
}

func TestSubscriptionPreConsumeSharedDeadlineAndCancellation(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			now := GetDBTimestamp()
			plan := SubscriptionPlan{Title: "Shared budget", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
			require.NoError(t, DB.Create(&plan).Error)
			sub := UserSubscription{UserId: 9702, PlanId: plan.Id, AmountTotal: 100, EndTime: now + 3600, Status: "active"}
			require.NoError(t, DB.Create(&sub).Error)
			var deadlines []time.Time
			const callback = "test:subscription-shared-budget"
			recordDeadline := func(tx *gorm.DB) {
				if d, ok := tx.Statement.Context.Deadline(); ok {
					deadlines = append(deadlines, d)
				}
			}
			require.NoError(t, DB.Callback().Row().Before("gorm:row").Register(callback, recordDeadline))
			require.NoError(t, DB.Callback().Raw().Before("gorm:raw").Register(callback, recordDeadline))
			t.Cleanup(func() {
				assert.NoError(t, DB.Callback().Row().Remove(callback))
				assert.NoError(t, DB.Callback().Raw().Remove(callback))
			})
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			prepared, err := PrepareUserSubscriptionPreConsumeContext(ctx, "shared-deadline", sub.UserId, "vip", 10)
			require.NoError(t, err)
			_, err = prepared.PreConsume()
			require.NoError(t, err)
			require.GreaterOrEqual(t, len(deadlines), 1)
			for _, deadline := range deadlines {
				assert.Equal(t, deadlines[0], deadline, "preparation and debit must not reset the budget")
			}

			canceled, cancelRequest := context.WithCancel(context.Background())
			prepared, err = PrepareUserSubscriptionPreConsumeContext(canceled, "cancel-before-debit", sub.UserId, "vip", 10)
			require.NoError(t, err)
			cancelRequest()
			_, err = prepared.PreConsume()
			require.ErrorIs(t, err, context.Canceled)
			var current UserSubscription
			require.NoError(t, DB.First(&current, sub.Id).Error)
			assert.EqualValues(t, 10, current.AmountUsed, "canceled preparation must not debit quota")
			var count int64
			require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("request_id = ?", "cancel-before-debit").Count(&count).Error)
			assert.Zero(t, count)
		})
	}
}

func TestSubscriptionClaimRollsBackAfterQuotaUpdate(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			now := GetDBTimestamp()
			plan := SubscriptionPlan{Title: "Claim rollback", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
			require.NoError(t, DB.Create(&plan).Error)
			sub := UserSubscription{UserId: 9703, PlanId: plan.Id, AmountTotal: 100, EndTime: now + 3600, Status: "active"}
			require.NoError(t, DB.Create(&sub).Error)
			injected := errors.New("failure after quota update")
			const callback = "test:claim-rollback-after-debit"
			require.NoError(t, DB.Callback().Update().After("gorm:update").Register(callback, func(tx *gorm.DB) {
				if tx.Statement.Table == "user_subscriptions" && tx.RowsAffected == 1 {
					tx.AddError(injected)
				}
			}))
			t.Cleanup(func() { assert.NoError(t, DB.Callback().Update().Remove(callback)) })
			_, err := PreConsumeUserSubscription("rollback-claimed-request", sub.UserId, "vip", 10)
			require.ErrorIs(t, err, injected)
			var current UserSubscription
			require.NoError(t, DB.First(&current, sub.Id).Error)
			assert.Zero(t, current.AmountUsed)
			var count int64
			require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("request_id = ?", "rollback-claimed-request").Count(&count).Error)
			assert.Zero(t, count, "failed quota update must roll back its earlier request-id claim")
		})
	}
}

// A failed request must fence both a committed reservation whose reply was
// lost and a reservation that has not reached the unique request-id insert.
func TestSubscriptionCancellationFencesUnknownCommit(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			now := GetDBTimestamp()
			plan := SubscriptionPlan{Title: "cancellation", AllowedGroups: SubscriptionAllowedGroups{"vip"}}
			require.NoError(t, DB.Create(&plan).Error)
			sub := UserSubscription{UserId: 9731, PlanId: plan.Id, AmountTotal: 100, EndTime: now + 3600, Status: "active"}
			require.NoError(t, DB.Create(&sub).Error)
			for _, committed := range []bool{false, true} {
				requestID := fmt.Sprintf("cancel-unknown-%t", committed)
				prepared, err := PrepareUserSubscriptionPreConsume(requestID, sub.UserId, "vip", 10)
				require.NoError(t, err)
				if committed {
					_, err = prepared.PreConsume()
					require.NoError(t, err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				require.NoError(t, CancelSubscriptionPreConsumeContext(ctx, requestID, sub.UserId))
				require.NoError(t, CancelSubscriptionPreConsumeContext(ctx, requestID, sub.UserId))
				cancel()
				_, err = prepared.PreConsume()
				require.Error(t, err, "a failed request id must never debit after cancellation")
				require.NoError(t, DB.First(&sub, sub.Id).Error)
				assert.Zero(t, sub.AmountUsed, "cancellation must refund a committed reservation exactly once")
				var record SubscriptionPreConsumeRecord
				require.NoError(t, DB.Where("request_id = ?", requestID).First(&record).Error)
				assert.Equal(t, "refunded", record.Status)
				require.Error(t, CancelSubscriptionPreConsumeContext(context.Background(), requestID, sub.UserId+1), "another user must not cancel this reservation")
			}
		})
	}
}
