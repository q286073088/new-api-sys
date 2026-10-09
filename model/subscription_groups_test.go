package model

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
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
