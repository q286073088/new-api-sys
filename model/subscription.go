package model

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/cachex"
	sqlitedriver "github.com/glebarez/go-sqlite"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/samber/hot"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Subscription duration units
const (
	SubscriptionDurationYear   = "year"
	SubscriptionDurationMonth  = "month"
	SubscriptionDurationDay    = "day"
	SubscriptionDurationHour   = "hour"
	SubscriptionDurationCustom = "custom"
)

// Subscription quota reset period
const (
	SubscriptionResetNever   = "never"
	SubscriptionResetDaily   = "daily"
	SubscriptionResetWeekly  = "weekly"
	SubscriptionResetMonthly = "monthly"
	SubscriptionResetCustom  = "custom"
)

var (
	ErrSubscriptionOrderNotFound      = errors.New("subscription order not found")
	ErrSubscriptionOrderStatusInvalid = errors.New("subscription order status invalid")
)

const (
	subscriptionPlanCacheNamespace     = "new-api:subscription_plan:v1"
	subscriptionPlanInfoCacheNamespace = "new-api:subscription_plan_info:v1"
)

var (
	subscriptionPlanCacheOnce     sync.Once
	subscriptionPlanInfoCacheOnce sync.Once

	subscriptionPlanCache     *cachex.HybridCache[SubscriptionPlan]
	subscriptionPlanInfoCache *cachex.HybridCache[SubscriptionPlanInfo]
)

func subscriptionPlanCacheTTL() time.Duration {
	ttlSeconds := common.GetEnvOrDefault("SUBSCRIPTION_PLAN_CACHE_TTL", 300)
	if ttlSeconds <= 0 {
		ttlSeconds = 300
	}
	return time.Duration(ttlSeconds) * time.Second
}

func subscriptionPlanInfoCacheTTL() time.Duration {
	ttlSeconds := common.GetEnvOrDefault("SUBSCRIPTION_PLAN_INFO_CACHE_TTL", 120)
	if ttlSeconds <= 0 {
		ttlSeconds = 120
	}
	return time.Duration(ttlSeconds) * time.Second
}

func subscriptionPlanCacheCapacity() int {
	capacity := common.GetEnvOrDefault("SUBSCRIPTION_PLAN_CACHE_CAP", 5000)
	if capacity <= 0 {
		capacity = 5000
	}
	return capacity
}

func subscriptionPlanInfoCacheCapacity() int {
	capacity := common.GetEnvOrDefault("SUBSCRIPTION_PLAN_INFO_CACHE_CAP", 10000)
	if capacity <= 0 {
		capacity = 10000
	}
	return capacity
}

func getSubscriptionPlanCache() *cachex.HybridCache[SubscriptionPlan] {
	subscriptionPlanCacheOnce.Do(func() {
		ttl := subscriptionPlanCacheTTL()
		subscriptionPlanCache = cachex.NewHybridCache[SubscriptionPlan](cachex.HybridCacheConfig[SubscriptionPlan]{
			Namespace: cachex.Namespace(subscriptionPlanCacheNamespace),
			Redis:     common.RDB,
			RedisEnabled: func() bool {
				return common.RedisEnabled && common.RDB != nil
			},
			RedisCodec: cachex.JSONCodec[SubscriptionPlan]{},
			Memory: func() *hot.HotCache[string, SubscriptionPlan] {
				return hot.NewHotCache[string, SubscriptionPlan](hot.LRU, subscriptionPlanCacheCapacity()).
					WithTTL(ttl).
					WithJanitor().
					Build()
			},
		})
	})
	return subscriptionPlanCache
}

func getSubscriptionPlanInfoCache() *cachex.HybridCache[SubscriptionPlanInfo] {
	subscriptionPlanInfoCacheOnce.Do(func() {
		ttl := subscriptionPlanInfoCacheTTL()
		subscriptionPlanInfoCache = cachex.NewHybridCache[SubscriptionPlanInfo](cachex.HybridCacheConfig[SubscriptionPlanInfo]{
			Namespace: cachex.Namespace(subscriptionPlanInfoCacheNamespace),
			Redis:     common.RDB,
			RedisEnabled: func() bool {
				return common.RedisEnabled && common.RDB != nil
			},
			RedisCodec: cachex.JSONCodec[SubscriptionPlanInfo]{},
			Memory: func() *hot.HotCache[string, SubscriptionPlanInfo] {
				return hot.NewHotCache[string, SubscriptionPlanInfo](hot.LRU, subscriptionPlanInfoCacheCapacity()).
					WithTTL(ttl).
					WithJanitor().
					Build()
			},
		})
	})
	return subscriptionPlanInfoCache
}

func subscriptionPlanCacheKey(id int) string {
	if id <= 0 {
		return ""
	}
	return strconv.Itoa(id)
}

func InvalidateSubscriptionPlanCache(planId int) {
	if planId <= 0 {
		return
	}
	cache := getSubscriptionPlanCache()
	_, _ = cache.DeleteMany([]string{subscriptionPlanCacheKey(planId)})
	infoCache := getSubscriptionPlanInfoCache()
	_ = infoCache.Purge()
}

// Subscription plan
type SubscriptionPlan struct {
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

	// Current scope, read from the database for each new request.
	AllowedGroups SubscriptionAllowedGroups `json:"allowed_groups" gorm:"type:text"`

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

func (p *SubscriptionPlan) BeforeCreate(tx *gorm.DB) error {
	now := common.GetTimestamp()
	p.CreatedAt = now
	p.UpdatedAt = now
	return nil
}

func (p *SubscriptionPlan) BeforeUpdate(tx *gorm.DB) error {
	p.UpdatedAt = common.GetTimestamp()
	return nil
}

func (p *SubscriptionPlan) NormalizeDefaults() {
	if p.AllowedGroups == nil {
		p.AllowedGroups = SubscriptionAllowedGroups{}
	}
	if p.AllowBalancePay == nil {
		p.AllowBalancePay = common.GetPointer(true)
	}
	if p.AllowWalletOverflow == nil {
		p.AllowWalletOverflow = common.GetPointer(true)
	}
}

// Subscription order (payment -> webhook -> create UserSubscription)
type SubscriptionOrder struct {
	Id     int     `json:"id"`
	UserId int     `json:"user_id" gorm:"index"`
	PlanId int     `json:"plan_id" gorm:"index"`
	Money  float64 `json:"money"`

	TradeNo         string `json:"trade_no" gorm:"unique;type:varchar(255);index"`
	PaymentMethod   string `json:"payment_method" gorm:"type:varchar(50)"`
	PaymentProvider string `json:"payment_provider" gorm:"type:varchar(50);default:''"`
	Status          string `json:"status"`
	CreateTime      int64  `json:"create_time"`
	CompleteTime    int64  `json:"complete_time"`

	ProviderPayload string `json:"provider_payload" gorm:"type:text"`
}

func (o *SubscriptionOrder) Insert() error {
	if o.CreateTime == 0 {
		o.CreateTime = common.GetTimestamp()
	}
	return DB.Create(o).Error
}

func (o *SubscriptionOrder) Update() error {
	return DB.Save(o).Error
}

func GetSubscriptionOrderByTradeNo(tradeNo string) *SubscriptionOrder {
	if tradeNo == "" {
		return nil
	}
	var order SubscriptionOrder
	if err := DB.Where("trade_no = ?", tradeNo).First(&order).Error; err != nil {
		return nil
	}
	return &order
}

// User subscription instance
type UserSubscription struct {
	Id     int `json:"id"`
	UserId int `json:"user_id" gorm:"index;index:idx_user_sub_active,priority:1"`
	PlanId int `json:"plan_id" gorm:"index"`

	AmountTotal       int64 `json:"amount_total" gorm:"type:bigint;not null;default:0"`
	AmountUsed        int64 `json:"amount_used" gorm:"type:bigint;not null;default:0"`
	AmountUsedTotal   int64 `json:"amount_used_total" gorm:"type:bigint;not null;default:0"`
	QuotaResetVersion int64 `json:"quota_reset_version" gorm:"type:bigint;not null;default:0"`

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

func (s *UserSubscription) BeforeCreate(tx *gorm.DB) error {
	now := common.GetTimestamp()
	s.CreatedAt = now
	s.UpdatedAt = now
	return nil
}

func (s *UserSubscription) BeforeUpdate(tx *gorm.DB) error {
	s.UpdatedAt = common.GetTimestamp()
	return nil
}

type SubscriptionSummary struct {
	AllowedGroups SubscriptionAllowedGroups `json:"allowed_groups"`
	Subscription  *UserSubscription         `json:"subscription"`
}

type SubscriptionUsageTotals struct {
	SubscriptionCount          int64 `json:"subscription_count"`
	UserCount                  int64 `json:"user_count"`
	AmountUsed                 int64 `json:"amount_used"`
	TotalAmountUsed            int64 `json:"total_amount_used"`
	LimitedAmountTotal         int64 `json:"limited_amount_total"`
	LimitedAmountUsed          int64 `json:"limited_amount_used"`
	LimitedAmountRemaining     int64 `json:"limited_amount_remaining"`
	UnlimitedSubscriptionCount int64 `json:"unlimited_subscription_count"`
}

type SubscriptionPlanUsage struct {
	PlanId int    `json:"plan_id"`
	Title  string `json:"title"`
	SubscriptionUsageTotals
}

type SubscriptionUserUsage struct {
	UserId   int    `json:"user_id"`
	Username string `json:"username"`
	SubscriptionUsageTotals
}

type AdminSubscriptionUsageFilter struct {
	Search   string
	PlanId   int
	Page     int
	PageSize int
}

type AdminSubscriptionUsage struct {
	Summary    SubscriptionUsageTotals `json:"summary"`
	Plans      []SubscriptionPlanUsage `json:"plans"`
	Users      []SubscriptionUserUsage `json:"users"`
	TotalUsers int64                   `json:"total_users"`
	Page       int                     `json:"page"`
	PageSize   int                     `json:"page_size"`
}

type subscriptionUsageAggregateRow struct {
	SubscriptionCount          int64 `gorm:"column:subscription_count"`
	UserCount                  int64 `gorm:"column:user_count"`
	AmountUsed                 int64 `gorm:"column:amount_used"`
	TotalAmountUsed            int64 `gorm:"column:total_amount_used"`
	LimitedAmountTotal         int64 `gorm:"column:limited_amount_total"`
	LimitedAmountUsed          int64 `gorm:"column:limited_amount_used"`
	LimitedAmountRemaining     int64 `gorm:"column:limited_amount_remaining"`
	UnlimitedSubscriptionCount int64 `gorm:"column:unlimited_subscription_count"`
}

type subscriptionPlanUsageRow struct {
	PlanId                     int    `gorm:"column:plan_id"`
	Title                      string `gorm:"column:title"`
	SubscriptionCount          int64  `gorm:"column:subscription_count"`
	UserCount                  int64  `gorm:"column:user_count"`
	AmountUsed                 int64  `gorm:"column:amount_used"`
	TotalAmountUsed            int64  `gorm:"column:total_amount_used"`
	LimitedAmountTotal         int64  `gorm:"column:limited_amount_total"`
	LimitedAmountUsed          int64  `gorm:"column:limited_amount_used"`
	LimitedAmountRemaining     int64  `gorm:"column:limited_amount_remaining"`
	UnlimitedSubscriptionCount int64  `gorm:"column:unlimited_subscription_count"`
}

type subscriptionUserUsageRow struct {
	UserId                     int    `gorm:"column:user_id"`
	Username                   string `gorm:"column:username"`
	SubscriptionCount          int64  `gorm:"column:subscription_count"`
	UserCount                  int64  `gorm:"column:user_count"`
	AmountUsed                 int64  `gorm:"column:amount_used"`
	TotalAmountUsed            int64  `gorm:"column:total_amount_used"`
	LimitedAmountTotal         int64  `gorm:"column:limited_amount_total"`
	LimitedAmountUsed          int64  `gorm:"column:limited_amount_used"`
	LimitedAmountRemaining     int64  `gorm:"column:limited_amount_remaining"`
	UnlimitedSubscriptionCount int64  `gorm:"column:unlimited_subscription_count"`
}

func (row subscriptionPlanUsageRow) totals() SubscriptionUsageTotals {
	return SubscriptionUsageTotals{
		SubscriptionCount:          row.SubscriptionCount,
		UserCount:                  row.UserCount,
		AmountUsed:                 row.AmountUsed,
		TotalAmountUsed:            row.TotalAmountUsed,
		LimitedAmountTotal:         row.LimitedAmountTotal,
		LimitedAmountUsed:          row.LimitedAmountUsed,
		LimitedAmountRemaining:     row.LimitedAmountRemaining,
		UnlimitedSubscriptionCount: row.UnlimitedSubscriptionCount,
	}
}

func (row subscriptionUserUsageRow) totals() SubscriptionUsageTotals {
	return SubscriptionUsageTotals{
		SubscriptionCount:          row.SubscriptionCount,
		UserCount:                  row.UserCount,
		AmountUsed:                 row.AmountUsed,
		TotalAmountUsed:            row.TotalAmountUsed,
		LimitedAmountTotal:         row.LimitedAmountTotal,
		LimitedAmountUsed:          row.LimitedAmountUsed,
		LimitedAmountRemaining:     row.LimitedAmountRemaining,
		UnlimitedSubscriptionCount: row.UnlimitedSubscriptionCount,
	}
}

func (row subscriptionUsageAggregateRow) totals() SubscriptionUsageTotals {
	return SubscriptionUsageTotals{
		SubscriptionCount:          row.SubscriptionCount,
		UserCount:                  row.UserCount,
		AmountUsed:                 row.AmountUsed,
		TotalAmountUsed:            row.TotalAmountUsed,
		LimitedAmountTotal:         row.LimitedAmountTotal,
		LimitedAmountUsed:          row.LimitedAmountUsed,
		LimitedAmountRemaining:     row.LimitedAmountRemaining,
		UnlimitedSubscriptionCount: row.UnlimitedSubscriptionCount,
	}
}

func adminSubscriptionUsageUserQuery(filter AdminSubscriptionUsageFilter) *gorm.DB {
	query := DB.Model(&UserSubscription{}).
		Joins("LEFT JOIN users ON users.id = user_subscriptions.user_id")
	if filter.PlanId > 0 {
		query = query.Where("user_subscriptions.plan_id = ?", filter.PlanId)
	}
	search := strings.TrimSpace(filter.Search)
	if search == "" {
		return query
	}

	pattern := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(search)
	pattern = "%" + strings.ToLower(pattern) + "%"
	if userId, err := strconv.Atoi(search); err == nil && userId > 0 {
		return query.Where("(LOWER(users.username) LIKE ? ESCAPE '!' OR users.id = ?)", pattern, userId)
	}
	return query.Where("LOWER(users.username) LIKE ? ESCAPE '!'", pattern)
}

type SubscriptionResetResult struct {
	PlanId           int    `json:"plan_id"`
	MatchedCount     int    `json:"matched_count"`
	ResetCount       int    `json:"reset_count"`
	UserCount        int    `json:"user_count"`
	AdvanceResetTime bool   `json:"advance_reset_time"`
	PlanTitle        string `json:"-"`
	AffectedUserIds  []int  `json:"-"`
}

func calcPlanEndTime(start time.Time, plan *SubscriptionPlan) (int64, error) {
	if plan == nil {
		return 0, errors.New("plan is nil")
	}
	if plan.DurationValue <= 0 && plan.DurationUnit != SubscriptionDurationCustom {
		return 0, errors.New("duration_value must be > 0")
	}
	switch plan.DurationUnit {
	case SubscriptionDurationYear:
		return start.AddDate(plan.DurationValue, 0, 0).Unix(), nil
	case SubscriptionDurationMonth:
		return start.AddDate(0, plan.DurationValue, 0).Unix(), nil
	case SubscriptionDurationDay:
		return start.Add(time.Duration(plan.DurationValue) * 24 * time.Hour).Unix(), nil
	case SubscriptionDurationHour:
		return start.Add(time.Duration(plan.DurationValue) * time.Hour).Unix(), nil
	case SubscriptionDurationCustom:
		if plan.CustomSeconds <= 0 {
			return 0, errors.New("custom_seconds must be > 0")
		}
		return start.Add(time.Duration(plan.CustomSeconds) * time.Second).Unix(), nil
	default:
		return 0, fmt.Errorf("invalid duration_unit: %s", plan.DurationUnit)
	}
}

func NormalizeResetPeriod(period string) string {
	switch strings.TrimSpace(period) {
	case SubscriptionResetDaily, SubscriptionResetWeekly, SubscriptionResetMonthly, SubscriptionResetCustom:
		return strings.TrimSpace(period)
	default:
		return SubscriptionResetNever
	}
}

func calcNextResetTime(base time.Time, plan *SubscriptionPlan, endUnix int64) int64 {
	if plan == nil {
		return 0
	}
	period := NormalizeResetPeriod(plan.QuotaResetPeriod)
	if period == SubscriptionResetNever {
		return 0
	}
	var next time.Time
	switch period {
	case SubscriptionResetDaily:
		next = time.Date(base.Year(), base.Month(), base.Day(), 0, 0, 0, 0, base.Location()).
			AddDate(0, 0, 1)
	case SubscriptionResetWeekly:
		// Align to next Monday 00:00
		weekday := int(base.Weekday()) // Sunday=0
		// Convert to Monday=1..Sunday=7
		if weekday == 0 {
			weekday = 7
		}
		daysUntil := 8 - weekday
		next = time.Date(base.Year(), base.Month(), base.Day(), 0, 0, 0, 0, base.Location()).
			AddDate(0, 0, daysUntil)
	case SubscriptionResetMonthly:
		// Align to first day of next month 00:00
		next = time.Date(base.Year(), base.Month(), 1, 0, 0, 0, 0, base.Location()).
			AddDate(0, 1, 0)
	case SubscriptionResetCustom:
		if plan.QuotaResetCustomSeconds <= 0 {
			return 0
		}
		next = base.Add(time.Duration(plan.QuotaResetCustomSeconds) * time.Second)
	default:
		return 0
	}
	if endUnix > 0 && next.Unix() > endUnix {
		return 0
	}
	return next.Unix()
}

func GetSubscriptionPlanById(id int) (*SubscriptionPlan, error) {
	return getSubscriptionPlanByIdTx(nil, id)
}

func getSubscriptionPlanByIdTx(tx *gorm.DB, id int) (*SubscriptionPlan, error) {
	if id <= 0 {
		return nil, errors.New("invalid plan id")
	}
	key := subscriptionPlanCacheKey(id)
	if key != "" {
		if cached, found, err := getSubscriptionPlanCache().Get(key); err == nil && found {
			cached.NormalizeDefaults()
			return &cached, nil
		}
	}
	var plan SubscriptionPlan
	query := DB
	if tx != nil {
		query = tx
	}
	if err := query.Where("id = ?", id).First(&plan).Error; err != nil {
		return nil, err
	}
	plan.NormalizeDefaults()
	_ = getSubscriptionPlanCache().SetWithTTL(key, plan, subscriptionPlanCacheTTL())
	return &plan, nil
}

func CountUserSubscriptionsByPlan(userId int, planId int) (int64, error) {
	if userId <= 0 || planId <= 0 {
		return 0, errors.New("invalid userId or planId")
	}
	var count int64
	if err := DB.Model(&UserSubscription{}).
		Where("user_id = ? AND plan_id = ?", userId, planId).
		Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func getUserGroupByIdTx(tx *gorm.DB, userId int) (string, error) {
	if userId <= 0 {
		return "", errors.New("invalid userId")
	}
	if tx == nil {
		tx = DB
	}
	var group string
	if err := lockForUpdate(tx).Model(&User{}).Where("id = ?", userId).Select(commonGroupCol).Find(&group).Error; err != nil {
		return "", err
	}
	return group, nil
}

func downgradeUserGroupForSubscriptionTx(tx *gorm.DB, sub *UserSubscription, now int64) (string, error) {
	if tx == nil || sub == nil {
		return "", errors.New("invalid downgrade args")
	}
	downgradeGroup := strings.TrimSpace(sub.DowngradeGroup)
	upgradeGroup := strings.TrimSpace(sub.UpgradeGroup)
	// Nothing to do if neither an explicit downgrade target nor an upgrade snapshot exists.
	if downgradeGroup == "" && upgradeGroup == "" {
		return "", nil
	}
	currentGroup, err := getUserGroupByIdTx(tx, sub.UserId)
	if err != nil {
		return "", err
	}
	// If another active upgraded subscription exists, keep the current group.
	var activeSub UserSubscription
	activeQuery := tx.Where("user_id = ? AND status = ? AND end_time > ? AND id <> ? AND upgrade_group <> ''",
		sub.UserId, "active", now, sub.Id).
		Order("end_time desc, id desc").
		Limit(1).
		Find(&activeSub)
	if activeQuery.Error == nil && activeQuery.RowsAffected > 0 {
		return "", nil
	}
	// Determine the downgrade target: an explicit downgrade group takes precedence,
	// otherwise revert to the group held before purchase (legacy behavior).
	target := downgradeGroup
	if target == "" {
		// Legacy behavior: only revert when the subscription actually elevated the user.
		if currentGroup != upgradeGroup {
			return "", nil
		}
		target = strings.TrimSpace(sub.PrevUserGroup)
	}
	if target == "" || target == currentGroup {
		return "", nil
	}
	if err := tx.Model(&User{}).Where("id = ?", sub.UserId).
		Update("group", target).Error; err != nil {
		return "", err
	}
	return target, nil
}

func CreateUserSubscriptionFromPlanTx(tx *gorm.DB, userId int, plan *SubscriptionPlan, source string) (*UserSubscription, error) {
	if tx == nil {
		return nil, errors.New("tx is nil")
	}
	if plan == nil || plan.Id == 0 {
		return nil, errors.New("invalid plan")
	}
	if userId <= 0 {
		return nil, errors.New("invalid user id")
	}
	if plan.MaxPurchasePerUser > 0 {
		var count int64
		if err := tx.Model(&UserSubscription{}).
			Where("user_id = ? AND plan_id = ?", userId, plan.Id).
			Count(&count).Error; err != nil {
			return nil, err
		}
		if count >= int64(plan.MaxPurchasePerUser) {
			return nil, errors.New("已达到该套餐购买上限")
		}
	}
	nowUnix := getDBTimestampTx(tx)
	now := time.Unix(nowUnix, 0)
	endUnix, err := calcPlanEndTime(now, plan)
	if err != nil {
		return nil, err
	}
	resetBase := now
	nextReset := calcNextResetTime(resetBase, plan, endUnix)
	lastReset := int64(0)
	if nextReset > 0 {
		lastReset = now.Unix()
	}
	upgradeGroup := strings.TrimSpace(plan.UpgradeGroup)
	prevGroup := ""
	if upgradeGroup != "" {
		currentGroup, err := getUserGroupByIdTx(tx, userId)
		if err != nil {
			return nil, err
		}
		if currentGroup != upgradeGroup {
			prevGroup = currentGroup
			if err := tx.Model(&User{}).Where("id = ?", userId).
				Update("group", upgradeGroup).Error; err != nil {
				return nil, err
			}
		}
	}
	allowWalletOverflow := true
	if plan.AllowWalletOverflow != nil {
		allowWalletOverflow = *plan.AllowWalletOverflow
	}
	sub := &UserSubscription{
		UserId:              userId,
		PlanId:              plan.Id,
		AmountTotal:         plan.TotalAmount,
		AmountUsed:          0,
		AmountUsedTotal:     0,
		StartTime:           now.Unix(),
		EndTime:             endUnix,
		Status:              "active",
		Source:              source,
		LastResetTime:       lastReset,
		NextResetTime:       nextReset,
		UpgradeGroup:        upgradeGroup,
		PrevUserGroup:       prevGroup,
		DowngradeGroup:      strings.TrimSpace(plan.DowngradeGroup),
		AllowWalletOverflow: allowWalletOverflow,
		CreatedAt:           common.GetTimestamp(),
		UpdatedAt:           common.GetTimestamp(),
	}
	if err := tx.Create(sub).Error; err != nil {
		return nil, err
	}
	return sub, nil
}

func refreshSubscriptionUserGroupCache(userId int, operation string) {
	if err := RefreshUserGroupCache(userId); err != nil {
		common.SysError(fmt.Sprintf("failed to refresh user group cache after %s for user %d: %v", operation, userId, err))
	}
}

// Complete a subscription order (idempotent). Creates a UserSubscription snapshot from the plan.
// expectedPaymentProvider guards against cross-gateway callback attacks (empty skips the check).
// actualPaymentMethod updates the order's PaymentMethod to reflect the real payment type used (empty skips update).
func CompleteSubscriptionOrder(tradeNo string, providerPayload string, expectedPaymentProvider string, actualPaymentMethod string, payment *TopUpPayment) error {
	if tradeNo == "" {
		return errors.New("tradeNo is empty")
	}
	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}
	var logUserId int
	var logPlanTitle string
	var logMoney float64
	var logPaymentMethod string
	var upgradeGroup string
	err := DB.Transaction(func(tx *gorm.DB) error {
		var order SubscriptionOrder
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(&order).Error; err != nil {
			return ErrSubscriptionOrderNotFound
		}
		if expectedPaymentProvider != "" && order.PaymentProvider != expectedPaymentProvider {
			return ErrPaymentMethodMismatch
		}
		if order.Status == common.TopUpStatusSuccess {
			return nil
		}
		if order.Status != common.TopUpStatusPending {
			return ErrSubscriptionOrderStatusInvalid
		}
		plan, err := getSubscriptionPlanByIdTx(tx, order.PlanId)
		if err != nil {
			return err
		}
		if !plan.Enabled {
			// still allow completion for already purchased orders
		}
		order.Status = common.TopUpStatusSuccess
		order.CompleteTime = common.GetTimestamp()
		if providerPayload != "" {
			order.ProviderPayload = providerPayload
		}
		if actualPaymentMethod != "" && order.PaymentMethod != actualPaymentMethod {
			order.PaymentMethod = actualPaymentMethod
		}
		topUp, err := upsertSubscriptionTopUpTx(tx, &order, payment)
		if err != nil {
			return err
		}
		// Match the agent-finance -> user lock order used by inviter updates.
		if err := lockAgentFinance(tx); err != nil {
			return err
		}
		// 锁定用户行：并发完成同一用户的不同订单（包括多实例部署下）时，
		// 使 CreateUserSubscriptionFromPlanTx 的 MaxPurchasePerUser 检查按用户串行。
		var userRow User
		if err := lockForUpdate(tx).Select("id").Where("id = ?", order.UserId).First(&userRow).Error; err != nil {
			return err
		}
		subscription, err := CreateUserSubscriptionFromPlanTx(tx, order.UserId, plan, "order")
		if err != nil {
			return err
		}
		if subscription.PrevUserGroup != "" {
			upgradeGroup = strings.TrimSpace(subscription.UpgradeGroup)
		}
		if err := tx.Save(&order).Error; err != nil {
			return err
		}
		if err := snapshotAgentCommissions(tx, topUp); err != nil {
			return err
		}
		logUserId = order.UserId
		logPlanTitle = plan.Title
		logMoney = order.Money
		logPaymentMethod = order.PaymentMethod
		return nil
	})
	if err != nil {
		return err
	}
	if upgradeGroup != "" && logUserId > 0 {
		refreshSubscriptionUserGroupCache(logUserId, "subscription payment completion")
	}
	if logUserId > 0 {
		msg := fmt.Sprintf("订阅购买成功，套餐: %s，支付金额: %.2f，支付方式: %s", logPlanTitle, logMoney, logPaymentMethod)
		RecordLog(logUserId, LogTypeTopup, msg)
	}
	return nil
}

func upsertSubscriptionTopUpTx(tx *gorm.DB, order *SubscriptionOrder, payment *TopUpPayment) (*TopUp, error) {
	if tx == nil || order == nil {
		return nil, errors.New("invalid subscription order")
	}
	now := order.CompleteTime
	if now == 0 {
		now = common.GetTimestamp()
	}
	var topup TopUp
	if err := lockForUpdate(tx).Where("trade_no = ?", order.TradeNo).First(&topup).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			topup = TopUp{
				UserId:          order.UserId,
				Amount:          0,
				Money:           order.Money,
				TradeNo:         order.TradeNo,
				PaymentMethod:   order.PaymentMethod,
				PaymentProvider: order.PaymentProvider,
				CreateTime:      order.CreateTime,
				CompleteTime:    now,
				Status:          common.TopUpStatusSuccess,
			}
			topup.snapshotAgentPayment(payment)
			if err := tx.Create(&topup).Error; err != nil {
				return nil, err
			}
			return &topup, nil
		}
		return nil, err
	}
	if topup.UserId != order.UserId {
		return nil, ErrPaymentMethodMismatch
	}
	topup.Money = order.Money
	if topup.PaymentMethod == "" {
		topup.PaymentMethod = order.PaymentMethod
	} else if topup.PaymentMethod != order.PaymentMethod {
		return nil, ErrPaymentMethodMismatch
	}
	if topup.PaymentProvider != "" && order.PaymentProvider != "" && topup.PaymentProvider != order.PaymentProvider {
		return nil, ErrPaymentMethodMismatch
	}
	if order.PaymentProvider != "" {
		topup.PaymentProvider = order.PaymentProvider
	}
	if topup.CreateTime == 0 {
		topup.CreateTime = order.CreateTime
	}
	topup.CompleteTime = now
	topup.Status = common.TopUpStatusSuccess
	topup.snapshotAgentPayment(payment)
	if err := tx.Save(&topup).Error; err != nil {
		return nil, err
	}
	return &topup, nil
}

func ExpireSubscriptionOrder(tradeNo string, expectedPaymentProvider string) error {
	if tradeNo == "" {
		return errors.New("tradeNo is empty")
	}
	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var order SubscriptionOrder
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(&order).Error; err != nil {
			return ErrSubscriptionOrderNotFound
		}
		if expectedPaymentProvider != "" && order.PaymentProvider != expectedPaymentProvider {
			return ErrPaymentMethodMismatch
		}
		if order.Status != common.TopUpStatusPending {
			return nil
		}
		order.Status = common.TopUpStatusExpired
		order.CompleteTime = common.GetTimestamp()
		return tx.Save(&order).Error
	})
}

// Admin bind (no payment). Creates a UserSubscription from a plan.
func AdminBindSubscription(userId int, planId int, sourceNote string, operatorRole int) (string, error) {
	if userId <= 0 || planId <= 0 {
		return "", errors.New("invalid userId or planId")
	}
	plan, err := GetSubscriptionPlanById(planId)
	if err != nil {
		return "", err
	}
	groupChanged := false
	err = DB.Transaction(func(tx *gorm.DB) error {
		// 与 CompleteSubscriptionOrder 一致：先锁用户行，再做购买次数检查。
		var userRow User
		if err := lockForUpdate(tx).Select("id", "role").Where("id = ?", userId).First(&userRow).Error; err != nil {
			return err
		}
		if operatorRole != common.RoleRootUser && (operatorRole != common.RoleAdminUser || userRow.Role != common.RoleCommonUser) {
			return ErrSubscriptionTargetForbidden
		}
		subscription, err := CreateUserSubscriptionFromPlanTx(tx, userId, plan, "admin")
		if err == nil {
			groupChanged = subscription.PrevUserGroup != ""
		}
		return err
	})
	if err != nil {
		return "", err
	}
	if groupChanged {
		refreshSubscriptionUserGroupCache(userId, "admin subscription creation")
		return fmt.Sprintf("用户分组将升级到 %s", plan.UpgradeGroup), nil
	}
	return "", nil
}

func calcSubscriptionBalanceQuota(priceAmount float64) (int, error) {
	if priceAmount <= 0 {
		return 0, nil
	}
	if common.QuotaPerUnit <= 0 {
		return 0, errors.New("额度单位配置错误")
	}
	quota := decimal.NewFromFloat(priceAmount).
		Mul(decimal.NewFromFloat(common.QuotaPerUnit)).
		Ceil()
	return common.WalletQuotaFromDecimalStrict(quota)
}

// PurchaseSubscriptionWithBalance creates a subscription by deducting the user's wallet quota.
func PurchaseSubscriptionWithBalance(userId int, planId int) error {
	if userId <= 0 || planId <= 0 {
		return errors.New("invalid userId or planId")
	}

	var logPlanTitle string
	var logMoney float64
	var chargedQuota int
	var upgradeGroup string
	err := DB.Transaction(func(tx *gorm.DB) error {
		plan, err := getSubscriptionPlanByIdTx(tx, planId)
		if err != nil {
			return err
		}
		if !plan.Enabled {
			return errors.New("套餐未启用")
		}
		if plan.PriceAmount < 0 {
			return errors.New("套餐价格不能为负数")
		}
		if plan.AllowBalancePay != nil && !*plan.AllowBalancePay {
			return errors.New("该套餐不允许使用余额兑换")
		}

		requiredQuota, err := calcSubscriptionBalanceQuota(plan.PriceAmount)
		if err != nil {
			return err
		}

		var user User
		if err := lockForUpdate(tx).Where("id = ?", userId).First(&user).Error; err != nil {
			return err
		}
		if requiredQuota > 0 && user.Quota < requiredQuota {
			return errors.New("余额不足")
		}
		if requiredQuota > 0 {
			if err := tx.Model(&User{}).Where("id = ?", userId).
				Update("quota", gorm.Expr("quota - ?", requiredQuota)).Error; err != nil {
				return err
			}
		}

		subscription, err := CreateUserSubscriptionFromPlanTx(tx, userId, plan, PaymentMethodBalance)
		if err != nil {
			return err
		}

		now := common.GetTimestamp()
		tradeNo := fmt.Sprintf("SUBBALUSR%dNO%s%d", userId, common.GetRandomString(6), time.Now().UnixNano())
		order := &SubscriptionOrder{
			UserId:          userId,
			PlanId:          plan.Id,
			Money:           plan.PriceAmount,
			TradeNo:         tradeNo,
			PaymentMethod:   PaymentMethodBalance,
			PaymentProvider: PaymentProviderBalance,
			Status:          common.TopUpStatusSuccess,
			CreateTime:      now,
			CompleteTime:    now,
			ProviderPayload: fmt.Sprintf("charged_quota=%d", requiredQuota),
		}
		if err := tx.Create(order).Error; err != nil {
			return err
		}

		logPlanTitle = plan.Title
		logMoney = plan.PriceAmount
		chargedQuota = requiredQuota
		if subscription.PrevUserGroup != "" {
			upgradeGroup = strings.TrimSpace(subscription.UpgradeGroup)
		}
		return nil
	})
	if err != nil {
		return err
	}

	if chargedQuota > 0 {
		if err := cacheDecrUserQuota(userId, int64(chargedQuota)); err != nil {
			common.SysLog("failed to decrease user quota cache after subscription balance purchase: " + err.Error())
		}
	}
	if upgradeGroup != "" {
		refreshSubscriptionUserGroupCache(userId, "subscription balance purchase")
	}
	msg := fmt.Sprintf("使用余额购买订阅成功，套餐: %s，支付金额: %.2f，扣除额度: %d", logPlanTitle, logMoney, chargedQuota)
	RecordLog(userId, LogTypeTopup, msg)
	return nil
}

// GetAllActiveUserSubscriptions returns all active subscriptions for a user.
func GetAllActiveUserSubscriptions(userId int) ([]SubscriptionSummary, error) {
	if userId <= 0 {
		return nil, errors.New("invalid userId")
	}
	now := common.GetTimestamp()
	var subs []UserSubscription
	err := DB.Where("user_id = ? AND status = ? AND end_time > ?", userId, "active", now).
		Order("end_time desc, id desc").
		Find(&subs).Error
	if err != nil {
		return nil, err
	}
	return buildSubscriptionSummaries(subs)
}

// GetAdminSubscriptionUsage summarizes all subscription records without reading usage logs.
func GetAdminSubscriptionUsage(filter AdminSubscriptionUsageFilter) (*AdminSubscriptionUsage, error) {
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 {
		filter.PageSize = 20
	}
	filter.PageSize = min(filter.PageSize, 100)
	maxInt := int(^uint(0) >> 1)
	filter.Page = min(filter.Page, maxInt/filter.PageSize)
	now := common.GetTimestamp()
	var summary subscriptionUsageAggregateRow
	if err := DB.Model(&UserSubscription{}).
		Select(`
			COUNT(*) AS subscription_count,
			COUNT(DISTINCT user_id) AS user_count,
			COALESCE(SUM(amount_used), 0) AS amount_used,
			COALESCE(SUM(CASE WHEN amount_used_total > amount_used THEN amount_used_total ELSE amount_used END), 0) AS total_amount_used,
			COALESCE(SUM(CASE WHEN status = 'active' AND end_time > ? AND amount_total > 0 THEN amount_total ELSE 0 END), 0) AS limited_amount_total,
			COALESCE(SUM(CASE WHEN status = 'active' AND end_time > ? AND amount_total > 0 THEN amount_used ELSE 0 END), 0) AS limited_amount_used,
			COALESCE(SUM(CASE WHEN status = 'active' AND end_time > ? AND amount_total > amount_used AND amount_total > 0 THEN amount_total - amount_used ELSE 0 END), 0) AS limited_amount_remaining,
			COALESCE(SUM(CASE WHEN status = 'active' AND end_time > ? AND amount_total <= 0 THEN 1 ELSE 0 END), 0) AS unlimited_subscription_count`, now, now, now, now).
		Scan(&summary).Error; err != nil {
		return nil, err
	}

	var planRows []subscriptionPlanUsageRow
	if err := DB.Model(&UserSubscription{}).
		Joins("LEFT JOIN subscription_plans ON subscription_plans.id = user_subscriptions.plan_id").
		Select(`
			user_subscriptions.plan_id AS plan_id,
			COALESCE(subscription_plans.title, '') AS title,
			COUNT(*) AS subscription_count,
			COUNT(DISTINCT user_subscriptions.user_id) AS user_count,
			COALESCE(SUM(user_subscriptions.amount_used), 0) AS amount_used,
			COALESCE(SUM(CASE WHEN user_subscriptions.amount_used_total > user_subscriptions.amount_used THEN user_subscriptions.amount_used_total ELSE user_subscriptions.amount_used END), 0) AS total_amount_used,
			COALESCE(SUM(CASE WHEN user_subscriptions.status = 'active' AND user_subscriptions.end_time > ? AND user_subscriptions.amount_total > 0 THEN user_subscriptions.amount_total ELSE 0 END), 0) AS limited_amount_total,
			COALESCE(SUM(CASE WHEN user_subscriptions.status = 'active' AND user_subscriptions.end_time > ? AND user_subscriptions.amount_total > 0 THEN user_subscriptions.amount_used ELSE 0 END), 0) AS limited_amount_used,
			COALESCE(SUM(CASE WHEN user_subscriptions.status = 'active' AND user_subscriptions.end_time > ? AND user_subscriptions.amount_total > user_subscriptions.amount_used AND user_subscriptions.amount_total > 0 THEN user_subscriptions.amount_total - user_subscriptions.amount_used ELSE 0 END), 0) AS limited_amount_remaining,
			COALESCE(SUM(CASE WHEN user_subscriptions.status = 'active' AND user_subscriptions.end_time > ? AND user_subscriptions.amount_total <= 0 THEN 1 ELSE 0 END), 0) AS unlimited_subscription_count`, now, now, now, now).
		Group("user_subscriptions.plan_id, subscription_plans.title").
		Order("subscription_count DESC, user_subscriptions.plan_id ASC").
		Scan(&planRows).Error; err != nil {
		return nil, err
	}

	userQuery := adminSubscriptionUsageUserQuery(filter)

	var totalUsers int64
	if err := userQuery.Distinct("user_subscriptions.user_id").Count(&totalUsers).Error; err != nil {
		return nil, err
	}

	users := make([]SubscriptionUserUsage, 0)
	if totalUsers > 0 && int64(filter.Page-1)*int64(filter.PageSize) < totalUsers {
		var userRows []subscriptionUserUsageRow
		if err := adminSubscriptionUsageUserQuery(filter).
			Select(`
				user_subscriptions.user_id AS user_id,
				COALESCE(users.username, '') AS username,
				COUNT(*) AS subscription_count,
				COUNT(DISTINCT user_subscriptions.user_id) AS user_count,
				COALESCE(SUM(user_subscriptions.amount_used), 0) AS amount_used,
				COALESCE(SUM(CASE WHEN user_subscriptions.amount_used_total > user_subscriptions.amount_used THEN user_subscriptions.amount_used_total ELSE user_subscriptions.amount_used END), 0) AS total_amount_used,
				COALESCE(SUM(CASE WHEN user_subscriptions.status = 'active' AND user_subscriptions.end_time > ? AND user_subscriptions.amount_total > 0 THEN user_subscriptions.amount_total ELSE 0 END), 0) AS limited_amount_total,
				COALESCE(SUM(CASE WHEN user_subscriptions.status = 'active' AND user_subscriptions.end_time > ? AND user_subscriptions.amount_total > 0 THEN user_subscriptions.amount_used ELSE 0 END), 0) AS limited_amount_used,
				COALESCE(SUM(CASE WHEN user_subscriptions.status = 'active' AND user_subscriptions.end_time > ? AND user_subscriptions.amount_total > user_subscriptions.amount_used AND user_subscriptions.amount_total > 0 THEN user_subscriptions.amount_total - user_subscriptions.amount_used ELSE 0 END), 0) AS limited_amount_remaining,
				COALESCE(SUM(CASE WHEN user_subscriptions.status = 'active' AND user_subscriptions.end_time > ? AND user_subscriptions.amount_total <= 0 THEN 1 ELSE 0 END), 0) AS unlimited_subscription_count`, now, now, now, now).
			Group("user_subscriptions.user_id, users.username").
			Order("total_amount_used DESC, user_subscriptions.user_id ASC").
			Limit(filter.PageSize).
			Offset((filter.Page - 1) * filter.PageSize).
			Scan(&userRows).Error; err != nil {
			return nil, err
		}
		users = make([]SubscriptionUserUsage, 0, len(userRows))
		for _, row := range userRows {
			users = append(users, SubscriptionUserUsage{
				UserId:                  row.UserId,
				Username:                row.Username,
				SubscriptionUsageTotals: row.totals(),
			})
		}
	}

	plans := make([]SubscriptionPlanUsage, 0, len(planRows))
	for _, row := range planRows {
		plans = append(plans, SubscriptionPlanUsage{
			PlanId:                  row.PlanId,
			Title:                   row.Title,
			SubscriptionUsageTotals: row.totals(),
		})
	}

	return &AdminSubscriptionUsage{
		Summary:    summary.totals(),
		Plans:      plans,
		Users:      users,
		TotalUsers: totalUsers,
		Page:       filter.Page,
		PageSize:   filter.PageSize,
	}, nil
}

// HasActiveUserSubscription returns whether the user has any active subscription.
// This is a lightweight existence check to avoid heavy pre-consume transactions.
func HasActiveUserSubscription(userId int) (bool, error) {
	if userId <= 0 {
		return false, errors.New("invalid userId")
	}
	now := common.GetTimestamp()
	var count int64
	if err := DB.Model(&UserSubscription{}).
		Where("user_id = ? AND status = ? AND end_time > ?", userId, "active", now).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// UserActiveSubscriptionsAllowWalletOverflow returns whether wallet balance may be used
// after the user's subscription quota is exhausted. A single active subscription that
// disallows wallet overflow (allow_wallet_overflow = false) blocks the fallback.
func UserActiveSubscriptionsAllowWalletOverflow(userId int) (bool, error) {
	if userId <= 0 {
		return false, errors.New("invalid userId")
	}
	now := common.GetTimestamp()
	var strictCount int64
	if err := DB.Model(&UserSubscription{}).
		Where("user_id = ? AND status = ? AND end_time > ? AND allow_wallet_overflow = ?",
			userId, "active", now, false).
		Count(&strictCount).Error; err != nil {
		return false, err
	}
	return strictCount == 0, nil
}

// GetAllUserSubscriptions returns all subscriptions (active and expired) for a user.
func GetAllUserSubscriptions(userId int) ([]SubscriptionSummary, error) {
	if userId <= 0 {
		return nil, errors.New("invalid userId")
	}
	var subs []UserSubscription
	err := DB.Where("user_id = ?", userId).
		Order("end_time desc, id desc").
		Find(&subs).Error
	if err != nil {
		return nil, err
	}
	return buildSubscriptionSummaries(subs)
}

func buildSubscriptionSummaries(subs []UserSubscription) ([]SubscriptionSummary, error) {
	if len(subs) == 0 {
		return []SubscriptionSummary{}, nil
	}
	ids := make([]int, 0, len(subs))
	for _, sub := range subs {
		ids = append(ids, sub.PlanId)
	}
	var plans []SubscriptionPlan
	if err := DB.Select("id", "allowed_groups").Where("id IN ?", ids).Find(&plans).Error; err != nil {
		return nil, err
	}
	groups := make(map[int]SubscriptionAllowedGroups, len(plans))
	for _, plan := range plans {
		groups[plan.Id] = plan.AllowedGroups
	}
	result := make([]SubscriptionSummary, 0, len(subs))
	for _, sub := range subs {
		subCopy := sub
		result = append(result, SubscriptionSummary{
			Subscription:  &subCopy,
			AllowedGroups: append(SubscriptionAllowedGroups{}, groups[sub.PlanId]...),
		})
	}
	return result, nil
}

// AdminInvalidateUserSubscription marks a user subscription as cancelled and ends it immediately.
func AdminInvalidateUserSubscription(userSubscriptionId int, operatorRole int) (string, error) {
	if userSubscriptionId <= 0 {
		return "", errors.New("invalid userSubscriptionId")
	}
	now := common.GetTimestamp()
	cacheGroup := ""
	downgradeGroup := ""
	var userId int
	err := DB.Transaction(func(tx *gorm.DB) error {
		var sub UserSubscription
		if err := lockForUpdate(tx).
			Where("id = ?", userSubscriptionId).First(&sub).Error; err != nil {
			return err
		}
		userId = sub.UserId
		if err := requireManageableSubscriptionUser(tx, userId, operatorRole); err != nil {
			return err
		}
		if err := tx.Model(&sub).Updates(map[string]any{
			"status":     "cancelled",
			"end_time":   now,
			"updated_at": now,
		}).Error; err != nil {
			return err
		}
		target, err := downgradeUserGroupForSubscriptionTx(tx, &sub, now)
		if err != nil {
			return err
		}
		if target != "" {
			cacheGroup = target
			downgradeGroup = target
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if cacheGroup != "" && userId > 0 {
		refreshSubscriptionUserGroupCache(userId, "admin subscription update")
	}
	if downgradeGroup != "" {
		return fmt.Sprintf("用户分组将回退到 %s", downgradeGroup), nil
	}
	return "", nil
}

// AdminDeleteUserSubscription hard-deletes a user subscription.
func AdminDeleteUserSubscription(userSubscriptionId int, operatorRole int) (string, error) {
	if userSubscriptionId <= 0 {
		return "", errors.New("invalid userSubscriptionId")
	}
	now := common.GetTimestamp()
	cacheGroup := ""
	downgradeGroup := ""
	var userId int
	err := DB.Transaction(func(tx *gorm.DB) error {
		var sub UserSubscription
		if err := lockForUpdate(tx).
			Where("id = ?", userSubscriptionId).First(&sub).Error; err != nil {
			return err
		}
		userId = sub.UserId
		if err := requireManageableSubscriptionUser(tx, userId, operatorRole); err != nil {
			return err
		}
		target, err := downgradeUserGroupForSubscriptionTx(tx, &sub, now)
		if err != nil {
			return err
		}
		if target != "" {
			cacheGroup = target
			downgradeGroup = target
		}
		if err := tx.Where("id = ?", userSubscriptionId).Delete(&UserSubscription{}).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if cacheGroup != "" && userId > 0 {
		refreshSubscriptionUserGroupCache(userId, "admin subscription deletion")
	}
	if downgradeGroup != "" {
		return fmt.Sprintf("用户分组将回退到 %s", downgradeGroup), nil
	}
	return "", nil
}

func resetUserSubscriptionTx(tx *gorm.DB, sub *UserSubscription, plan *SubscriptionPlan, now int64, advanceResetTime bool) error {
	if tx == nil || sub == nil || plan == nil {
		return errors.New("invalid reset args")
	}
	if sub.QuotaResetVersion == math.MaxInt64 {
		return errors.New("subscription reset version overflow")
	}
	sub.QuotaResetVersion++
	sub.AmountUsed = 0
	if advanceResetTime {
		nextReset := calcNextResetTime(time.Unix(now, 0), plan, sub.EndTime)
		sub.NextResetTime = nextReset
		if nextReset > 0 {
			sub.LastResetTime = now
		} else {
			sub.LastResetTime = 0
		}
	}
	return tx.Save(sub).Error
}

func buildSubscriptionResetResult(plan *SubscriptionPlan, subs []UserSubscription, advanceResetTime bool) *SubscriptionResetResult {
	userIds := make([]int, 0, len(subs))
	seenUsers := make(map[int]struct{}, len(subs))
	for _, sub := range subs {
		if _, ok := seenUsers[sub.UserId]; ok {
			continue
		}
		seenUsers[sub.UserId] = struct{}{}
		userIds = append(userIds, sub.UserId)
	}
	return &SubscriptionResetResult{
		PlanId:           plan.Id,
		MatchedCount:     len(subs),
		ResetCount:       len(subs),
		UserCount:        len(userIds),
		AdvanceResetTime: advanceResetTime,
		PlanTitle:        plan.Title,
		AffectedUserIds:  userIds,
	}
}

func adminResetUserSubscriptionsByPlanTx(tx *gorm.DB, userId int, plan *SubscriptionPlan, now int64, advanceResetTime bool, operatorRole int) (*SubscriptionResetResult, error) {
	if tx == nil || plan == nil {
		return nil, errors.New("invalid reset args")
	}
	var subs []UserSubscription
	if err := lockForUpdate(tx).
		Where("user_id = ? AND plan_id = ? AND status = ? AND end_time > ?", userId, plan.Id, "active", now).
		Order("end_time asc, id asc").
		Find(&subs).Error; err != nil {
		return nil, err
	}
	// Use the same subscription -> user lock order as plan-wide resets and revocations.
	if err := requireManageableSubscriptionUser(tx, userId, operatorRole); err != nil {
		return nil, err
	}
	if len(subs) == 0 {
		return nil, errors.New("该用户没有有效的此套餐订阅")
	}
	for i := range subs {
		if err := resetUserSubscriptionTx(tx, &subs[i], plan, now, advanceResetTime); err != nil {
			return nil, err
		}
	}
	return buildSubscriptionResetResult(plan, subs, advanceResetTime), nil
}

func adminResetPlanSubscriptionsTx(tx *gorm.DB, plan *SubscriptionPlan, now int64, advanceResetTime bool, operatorRole int) (*SubscriptionResetResult, error) {
	if tx == nil || plan == nil {
		return nil, errors.New("invalid reset args")
	}
	var subs []UserSubscription
	query := lockForUpdate(tx).Where("plan_id = ? AND status = ? AND end_time > ?", plan.Id, "active", now)
	if operatorRole != common.RoleRootUser {
		query = query.Where("user_id IN (?)", tx.Model(&User{}).Select("id").Where("role = ?", common.RoleCommonUser))
	}
	if err := query.
		Order("user_id asc, end_time asc, id asc").
		Find(&subs).Error; err != nil {
		return nil, err
	}
	for i := range subs {
		if err := requireManageableSubscriptionUser(tx, subs[i].UserId, operatorRole); err != nil {
			return nil, err
		}
		if err := resetUserSubscriptionTx(tx, &subs[i], plan, now, advanceResetTime); err != nil {
			return nil, err
		}
	}
	return buildSubscriptionResetResult(plan, subs, advanceResetTime), nil
}

var ErrSubscriptionTargetForbidden = errors.New("You cannot manage subscriptions for this user.")

// Ordinary employees can only change a customer's subscriptions. Lock the user
// with the mutation so a simultaneous promotion cannot bypass this boundary.
func requireManageableSubscriptionUser(tx *gorm.DB, userID, operatorRole int) error {
	if operatorRole == common.RoleRootUser {
		return nil
	}
	if operatorRole != common.RoleAdminUser {
		return ErrSubscriptionTargetForbidden
	}
	var user User
	if err := lockForUpdate(tx).Select("id", "role").First(&user, userID).Error; err != nil {
		return err
	}
	if user.Role != common.RoleCommonUser {
		return ErrSubscriptionTargetForbidden
	}
	return nil
}

func AdminResetUserSubscriptionsByPlan(userId int, planId int, advanceResetTime bool, operatorRole int) (*SubscriptionResetResult, error) {
	if userId <= 0 || planId <= 0 {
		return nil, errors.New("invalid userId or planId")
	}
	var result *SubscriptionResetResult
	now := GetDBTimestamp()
	err := DB.Transaction(func(tx *gorm.DB) error {
		plan, err := getSubscriptionPlanByIdTx(tx, planId)
		if err != nil {
			return err
		}
		result, err = adminResetUserSubscriptionsByPlanTx(tx, userId, plan, now, advanceResetTime, operatorRole)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func AdminResetPlanSubscriptions(planId int, advanceResetTime bool, operatorRole int) (*SubscriptionResetResult, error) {
	if planId <= 0 {
		return nil, errors.New("invalid planId")
	}
	var result *SubscriptionResetResult
	now := GetDBTimestamp()
	err := DB.Transaction(func(tx *gorm.DB) error {
		plan, err := getSubscriptionPlanByIdTx(tx, planId)
		if err != nil {
			return err
		}
		result, err = adminResetPlanSubscriptionsTx(tx, plan, now, advanceResetTime, operatorRole)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

type SubscriptionPreConsumeResult struct {
	AllowedGroups      SubscriptionAllowedGroups
	PlanId             int
	PlanTitle          string
	UserSubscriptionId int
	QuotaResetVersion  int64
	PreConsumed        int64
	AmountTotal        int64
	AmountUsedBefore   int64
	AmountUsedAfter    int64
}

// ExpireDueSubscriptions marks expired subscriptions and handles group downgrade.
func ExpireDueSubscriptions(limit int) (int, error) {
	if limit <= 0 {
		limit = 200
	}
	now := GetDBTimestamp()
	var subs []UserSubscription
	if err := DB.Where("status = ? AND end_time > 0 AND end_time <= ?", "active", now).
		Order("end_time asc, id asc").
		Limit(limit).
		Find(&subs).Error; err != nil {
		return 0, err
	}
	if len(subs) == 0 {
		return 0, nil
	}
	expiredCount := 0
	userIds := make(map[int]struct{}, len(subs))
	for _, sub := range subs {
		if sub.UserId > 0 {
			userIds[sub.UserId] = struct{}{}
		}
	}
	for userId := range userIds {
		cacheGroup := ""
		err := DB.Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&UserSubscription{}).
				Where("user_id = ? AND status = ? AND end_time > 0 AND end_time <= ?", userId, "active", now).
				Updates(map[string]any{
					"status":     "expired",
					"updated_at": common.GetTimestamp(),
				})
			if res.Error != nil {
				return res.Error
			}
			expiredCount += int(res.RowsAffected)

			// If there's an active upgraded subscription, keep current group.
			var activeSub UserSubscription
			activeQuery := tx.Where("user_id = ? AND status = ? AND end_time > ? AND upgrade_group <> ''",
				userId, "active", now).
				Order("end_time desc, id desc").
				Limit(1).
				Find(&activeSub)
			if activeQuery.Error == nil && activeQuery.RowsAffected > 0 {
				return nil
			}

			// Find the most recently expired subscription that defines a group transition
			// (an explicit downgrade target or an upgrade snapshot to revert).
			var lastExpired UserSubscription
			expiredQuery := tx.Where("user_id = ? AND status = ? AND (downgrade_group <> '' OR upgrade_group <> '')",
				userId, "expired").
				Order("end_time desc, id desc").
				Limit(1).
				Find(&lastExpired)
			if expiredQuery.Error != nil || expiredQuery.RowsAffected == 0 {
				return nil
			}
			currentGroup, err := getUserGroupByIdTx(tx, userId)
			if err != nil {
				return err
			}
			// An explicit downgrade group takes precedence; otherwise revert to the
			// group held before purchase (legacy behavior, only when the subscription
			// actually elevated the user).
			target := strings.TrimSpace(lastExpired.DowngradeGroup)
			if target == "" {
				upgradeGroup := strings.TrimSpace(lastExpired.UpgradeGroup)
				prevGroup := strings.TrimSpace(lastExpired.PrevUserGroup)
				if upgradeGroup == "" || prevGroup == "" {
					return nil
				}
				if currentGroup != upgradeGroup {
					return nil
				}
				target = prevGroup
			}
			if target == "" || target == currentGroup {
				return nil
			}
			if err := tx.Model(&User{}).Where("id = ?", userId).
				Update("group", target).Error; err != nil {
				return err
			}
			cacheGroup = target
			return nil
		})
		if err != nil {
			return expiredCount, err
		}
		if cacheGroup != "" {
			refreshSubscriptionUserGroupCache(userId, "subscription expiration")
		}
	}
	return expiredCount, nil
}

// SubscriptionPreConsumeRecord stores idempotent pre-consume operations per request.
type SubscriptionPreConsumeRecord struct {
	AllowedGroups          SubscriptionAllowedGroups `json:"allowed_groups" gorm:"type:text"`
	Id                     int                       `json:"id"`
	RequestId              string                    `json:"request_id" gorm:"type:varchar(64);uniqueIndex"`
	UserId                 int                       `json:"user_id" gorm:"index"`
	UserSubscriptionId     int                       `json:"user_subscription_id" gorm:"index"`
	PreConsumed            int64                     `json:"pre_consumed" gorm:"type:bigint;not null;default:0"`
	QuotaResetVersion      int64                     `json:"quota_reset_version" gorm:"type:bigint;not null;default:0"`
	AmountUsedTotalApplied int64                     `json:"amount_used_total_applied" gorm:"type:bigint;not null;default:0"`
	SettledAmount          int64                     `json:"settled_amount" gorm:"type:bigint;not null;default:0"`
	LifecycleVersion       int64                     `json:"lifecycle_version" gorm:"type:bigint;not null;default:0"`
	Status                 string                    `json:"status" gorm:"type:varchar(32);index"` // consumed/settled/task_settled/refunded
	CreatedAt              int64                     `json:"created_at" gorm:"bigint"`
	UpdatedAt              int64                     `json:"updated_at" gorm:"bigint;index"`
}

func (r *SubscriptionPreConsumeRecord) BeforeCreate(tx *gorm.DB) error {
	now := common.GetTimestamp()
	r.CreatedAt = now
	r.UpdatedAt = now
	return nil
}

func (r *SubscriptionPreConsumeRecord) BeforeUpdate(tx *gorm.DB) error {
	r.UpdatedAt = common.GetTimestamp()
	return nil
}

func maybeResetUserSubscriptionWithPlanTx(tx *gorm.DB, sub *UserSubscription, plan *SubscriptionPlan, now int64) error {
	if tx == nil || sub == nil || plan == nil {
		return errors.New("invalid reset args")
	}
	lastReset, nextReset, resetDue, initializeSchedule := subscriptionResetState(sub, plan, now)
	if resetDue {
		if sub.QuotaResetVersion == math.MaxInt64 {
			return errors.New("subscription reset version overflow")
		}
		sub.QuotaResetVersion++
		sub.AmountUsed = 0
		sub.LastResetTime = lastReset
		sub.NextResetTime = nextReset
		return tx.Save(sub).Error
	}
	if !initializeSchedule {
		return nil
	}
	sub.LastResetTime = lastReset
	sub.NextResetTime = nextReset
	return tx.Save(sub).Error
}

// subscriptionResetState reports whether a reset period has elapsed without
// touching the database, so callers can order candidates before locking a row.
func subscriptionResetState(sub *UserSubscription, plan *SubscriptionPlan, now int64) (lastReset, nextReset int64, resetDue, initializeSchedule bool) {
	if sub == nil || plan == nil || (sub.NextResetTime > 0 && sub.NextResetTime > now) || NormalizeResetPeriod(plan.QuotaResetPeriod) == SubscriptionResetNever {
		return 0, 0, false, false
	}
	baseUnix := sub.LastResetTime
	if baseUnix <= 0 {
		baseUnix = sub.StartTime
	}
	base := time.Unix(baseUnix, 0)
	next := calcNextResetTime(base, plan, sub.EndTime)
	advanced := false
	for next > 0 && next <= now {
		advanced = true
		base = time.Unix(next, 0)
		next = calcNextResetTime(base, plan, sub.EndTime)
	}
	if advanced {
		return base.Unix(), next, true, false
	}
	if sub.NextResetTime == 0 && next > 0 {
		return base.Unix(), next, false, true
	}
	return 0, 0, false, false
}

// errSubscriptionCandidateUnavailable marks a subscription this request cannot
// use, so the caller moves on to the next active subscription. It must never
// escape the model package.
var errSubscriptionCandidateUnavailable = errors.New("subscription candidate unavailable")

// maxSubscriptionTransactionAttempts bounds per-candidate retries of a single
// rolled-back transaction. It never replays the upstream request.
const maxSubscriptionTransactionAttempts = 3

type subscriptionPreConsumeCandidate struct {
	UserSubscription `gorm:"embedded"`
	DBNow            int64          `gorm:"column:preconsume_now"`
	ExistingRecordId int            `gorm:"column:preconsume_record_id"`
	JoinedPlanId     int            `gorm:"column:preconsume_plan_id"`
	AllowedGroupsRaw sql.NullString `gorm:"column:preconsume_plan_allowed_groups"`
	ResetPeriod      string         `gorm:"column:preconsume_plan_reset_period"`
	ResetCustomSecs  int64          `gorm:"column:preconsume_plan_reset_custom_secs"`
}

// SubscriptionPreConsumePreparation belongs to one billing attempt. Its snapshot
// only selects candidates; PreConsume revalidates quota, plans and idempotency
// inside the short reservation transaction before any subscription is charged.
type SubscriptionPreConsumePreparation struct {
	parentContext context.Context
	deadline      time.Time
	requestId     string
	userId        int
	group         string
	amount        int64
	subs          []UserSubscription
	unavailable   SubscriptionQuotaError
}

// PrepareUserSubscriptionPreConsume determines eligibility before token quota is
// reserved. The clock, request ledger and subscriptions share one consistent
// SELECT snapshot, so a committed reservation cannot look like exhausted quota
// and accidentally fall back to the wallet. No row locks or writes are needed.
func PrepareUserSubscriptionPreConsume(requestId string, userId int, group string, amount int64) (*SubscriptionPreConsumePreparation, error) {
	return PrepareUserSubscriptionPreConsumeContext(DB.Statement.Context, requestId, userId, group, amount)
}

// PrepareUserSubscriptionPreConsumeContext shares one deadline with PreConsume,
// including token reservation between the two calls. Settlement keeps its own
// context and must still run after a downstream client disconnects.
func PrepareUserSubscriptionPreConsumeContext(parent context.Context, requestId string, userId int, group string, amount int64) (_ *SubscriptionPreConsumePreparation, retErr error) {
	if parent == nil {
		parent = context.Background()
	}
	if userId <= 0 || strings.TrimSpace(requestId) == "" || amount <= 0 {
		return nil, errors.New("invalid subscription pre-consume arguments")
	}
	ctx, cancel := context.WithTimeout(parent, subscriptionBillingBudget)
	defer cancel()
	deadline, _ := ctx.Deadline()
	diagnostics := newSubscriptionDBTrace(DB, requestId, "prepare")
	defer func() { diagnostics.finish(retErr) }()
	common.MarkRequestPhase(ctx, "subscription_snapshot_started")
	defer common.MarkRequestPhase(ctx, "subscription_snapshot_finished")
	db := DB.WithContext(ctx)

	var snapshots []subscriptionPreConsumeCandidate
	for attempt := 1; ; attempt++ {
		snapshots = nil
		err := db.Table("(?) AS clock", db.Raw("SELECT "+dbTimestampExpression()+" AS now")).
			Select("user_subscriptions.*, clock.now AS preconsume_now, ledger.id AS preconsume_record_id, subscription_plans.id AS preconsume_plan_id, subscription_plans.allowed_groups AS preconsume_plan_allowed_groups, subscription_plans.quota_reset_period AS preconsume_plan_reset_period, subscription_plans.quota_reset_custom_seconds AS preconsume_plan_reset_custom_secs").
			Joins("LEFT JOIN subscription_pre_consume_records AS ledger ON ledger.request_id = ?", requestId).
			Joins("LEFT JOIN user_subscriptions ON user_subscriptions.user_id = ? AND user_subscriptions.status = ? AND user_subscriptions.end_time > clock.now", userId, "active").
			Joins("LEFT JOIN subscription_plans ON subscription_plans.id = user_subscriptions.plan_id").
			Order("user_subscriptions.end_time asc, user_subscriptions.id asc").Scan(&snapshots).Error
		if err == nil {
			break
		}
		// This stage is read-only. Never use this retry around the whole billing
		// session, token deduction or a transaction with an unknown commit result.
		if attempt >= 2 || !IsTemporaryBillingError(err) || ctx.Err() != nil {
			return nil, err
		}
		if err := waitForSubscriptionRetry(ctx, time.Duration(25+rand.IntN(50))*time.Millisecond); err != nil {
			return nil, err
		}
	}

	prepared := &SubscriptionPreConsumePreparation{
		parentContext: parent, deadline: deadline,
		requestId: requestId, userId: userId, group: group, amount: amount,
		unavailable: SubscriptionQuotaError{NoMatchingGroup: true, AllowWallet: true},
	}
	if len(snapshots) == 0 || snapshots[0].DBNow <= 0 {
		return nil, errors.New("subscription snapshot did not return database time")
	}
	if snapshots[0].ExistingRecordId != 0 {
		// Validate ownership and lifecycle before any token write. PreConsume
		// reads the record again, so a concurrent refund is still terminal.
		if _, found, err := loadSubscriptionPreConsumeRecord(db, requestId, userId); err != nil {
			return nil, err
		} else if !found {
			return nil, gorm.ErrRecordNotFound
		}
		return prepared, nil
	}
	if snapshots[0].Id == 0 {
		// Preserve subscription_first wallet fallback for users without an
		// active subscription, including requests whose group is still auto.
		return nil, &SubscriptionQuotaError{NoMatchingGroup: true, AllowWallet: true}
	}
	if group == "" || group == "auto" {
		return nil, errors.New("subscription billing requires a resolved group")
	}

	now := snapshots[0].DBNow
	unavailable := &prepared.unavailable
	subs := make([]UserSubscription, 0, len(snapshots))
	for i := range snapshots {
		candidate := &snapshots[i]
		if candidate.JoinedPlanId == 0 {
			// Preserve the existing missing-plan error for corrupt references.
			subs = append(subs, candidate.UserSubscription)
			continue
		}
		allowedGroups := SubscriptionAllowedGroups{}
		if candidate.AllowedGroupsRaw.Valid {
			if err := allowedGroups.UnmarshalJSON([]byte(candidate.AllowedGroupsRaw.String)); err != nil {
				// Keep malformed rows in order so they fail only if reached, as they
				// did when each plan was loaded inside its candidate transaction.
				subs = append(subs, candidate.UserSubscription)
				continue
			}
		}
		if !allowedGroups.Allows(group) {
			continue
		}
		plan := &SubscriptionPlan{
			Id:                      candidate.JoinedPlanId,
			AllowedGroups:           allowedGroups,
			QuotaResetPeriod:        candidate.ResetPeriod,
			QuotaResetCustomSeconds: candidate.ResetCustomSecs,
		}
		_, _, resetDue, initializeSchedule := subscriptionResetState(&candidate.UserSubscription, plan, now)
		quotaUnavailable := candidate.AmountUsed >= 0 && candidate.AmountTotal > 0 &&
			candidate.AmountTotal-candidate.AmountUsed < amount
		if !resetDue && !initializeSchedule && quotaUnavailable {
			// The joined snapshot establishes group eligibility, fallback policy,
			// and that no reset is due, so skip the row without a transaction/lock.
			unavailable.NoMatchingGroup = false
			if !candidate.AllowWalletOverflow {
				unavailable.AllowWallet = false
			}
			continue
		}
		subs = append(subs, candidate.UserSubscription)
	}
	if len(subs) == 0 {
		return nil, unavailable
	}
	prepared.subs = subs
	return prepared, nil
}

// PreConsumeUserSubscription preserves the direct model entry point. Service
// callers prepare first and reuse the result after reserving token quota.
func PreConsumeUserSubscription(requestId string, userId int, group string, amount int64) (*SubscriptionPreConsumeResult, error) {
	if group == "" || group == "auto" {
		return nil, errors.New("subscription billing requires a resolved group")
	}
	prepared, err := PrepareUserSubscriptionPreConsume(requestId, userId, group, amount)
	if err != nil {
		return nil, err
	}
	return prepared.PreConsume()
}

// BillingDeadline is shared by snapshot reads, reservation and token quota.
func (p *SubscriptionPreConsumePreparation) BillingDeadline() time.Time { return p.deadline }

func (p *SubscriptionPreConsumePreparation) PreConsume() (_ *SubscriptionPreConsumeResult, retErr error) {
	if p == nil || p.userId <= 0 || p.amount <= 0 || p.requestId == "" || p.group == "" || p.group == "auto" {
		return nil, errors.New("invalid subscription pre-consume preparation")
	}
	requestId, userId, group, amount := p.requestId, p.userId, p.group, p.amount
	unavailable := p.unavailable
	// Keep the missing-key idempotency check free of MySQL gap locks.
	var txOptions *sql.TxOptions
	if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		txOptions = &sql.TxOptions{Isolation: sql.LevelReadCommitted}
	}
	parent := p.parentContext
	if parent == nil {
		parent = DB.Statement.Context
	}
	deadline := p.deadline
	if deadline.IsZero() {
		deadline = time.Now().Add(subscriptionBillingBudget)
	}
	ctx, cancel := context.WithDeadline(parent, deadline)
	defer cancel()
	diagnostics := newSubscriptionDBTrace(DB, requestId, "preconsume")
	defer func() { diagnostics.finish(retErr) }()
	ctx = context.WithValue(ctx, subscriptionDBTraceKey{}, diagnostics)
	db := DB.WithContext(ctx)
	var result *SubscriptionPreConsumeResult
	run := func(query *gorm.DB) error {
	candidates:
		for i := range p.subs {
			snapshot := &p.subs[i]
			for attempt := 1; ; attempt++ {
				if err := ctx.Err(); err != nil {
					return err
				}
				candidateResult, duplicate, err := reserveSubscriptionQuota(query, txOptions, requestId, userId, group, amount, snapshot, &unavailable)
				switch {
				case err == nil:
					result = candidateResult
					return nil
				case errors.Is(err, errSubscriptionCandidateUnavailable):
					continue candidates
				case duplicate:
					// A concurrent request won the unique request_id insert. Read
					// the winner's record in a fresh transaction so billing stays
					// idempotent instead of replaying the reservation.
					existing, lookupErr := getExistingSubscriptionPreConsume(query, requestId, userId)
					if lookupErr != nil {
						return lookupErr
					}
					result = existing
					return nil
				case isSubscriptionTransactionRetryable(err) && attempt < maxSubscriptionTransactionAttempts:
					// Retry only this database transaction; never replay the
					// upstream request.
					if waitErr := waitForSubscriptionRetry(ctx, time.Duration(25*attempt+rand.IntN(50))*time.Millisecond); waitErr != nil {
						return waitErr
					}
				default:
					return err
				}
			}
		}
		// Every candidate was rejected, but a concurrent request with the same
		// ID may have reserved quota after our last check.
		if existing, found, err := loadSubscriptionPreConsumeRecord(query, requestId, userId); err != nil {
			return err
		} else if found {
			result = existing
			return nil
		}
		return &unavailable
	}

	if !common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		if err := withSubscriptionConnection(db, run); err != nil {
			return nil, err
		}
		return result, nil
	}
	err := withSubscriptionConnection(db, func(conn *gorm.DB) (err error) {
		var session struct {
			LockWait     int
			ConnectionID uint64
		}
		if err = conn.Raw("SELECT @@SESSION.innodb_lock_wait_timeout AS lock_wait, CONNECTION_ID() AS connection_id").Scan(&session).Error; err != nil {
			return err
		}
		diagnostics.ConnectionID = session.ConnectionID
		if err = conn.Exec("SET SESSION innodb_lock_wait_timeout = ?", min(session.LockWait, 3)).Error; err != nil {
			return err
		}
		defer func() {
			if resetErr := conn.Exec("SET SESSION innodb_lock_wait_timeout = ?", session.LockWait).Error; resetErr != nil {
				// A committed reservation must not be reported as failed because
				// session cleanup failed. Discard this connection instead of
				// returning a changed session setting to the shared pool.
				if sqlConn, ok := conn.Statement.ConnPool.(*sql.Conn); ok {
					_ = sqlConn.Raw(func(any) error { return driver.ErrBadConn })
				}
				common.SysError("failed to restore subscription pre-consume MySQL lock wait timeout; connection discarded")
			}
		}()
		return run(conn)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// reserveSubscriptionQuota reserves quota from one subscription in its own
// transaction. It returns errSubscriptionCandidateUnavailable when the caller
// should try the next candidate, and duplicate=true when another request with
// the same ID won the unique insert and the transaction was rolled back.
func reserveSubscriptionQuota(query *gorm.DB, txOptions *sql.TxOptions, requestId string, userId int, group string, amount int64, snapshot *UserSubscription, unavailable *SubscriptionQuotaError) (*SubscriptionPreConsumeResult, bool, error) {
	var result *SubscriptionPreConsumeResult
	duplicate := false
	err := subscriptionTransaction(query, txOptions, func(tx *gorm.DB) error {
		var current struct {
			SubscriptionPlan `gorm:"embedded"`
			DBNow            int64 `gorm:"column:preconsume_now"`
		}
		if err := tx.Model(&SubscriptionPlan{}).Select("subscription_plans.*, "+dbTimestampExpression()+" AS preconsume_now").Where("id = ?", snapshot.PlanId).First(&current).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("subscription plan %d missing", snapshot.PlanId)
			}
			return err
		}
		plan, now := current.SubscriptionPlan, current.DBNow
		if now <= 0 {
			return errors.New("subscription plan did not return database time")
		}
		// Group restrictions come from the database, not the plan cache, so an
		// edit made on another instance applies on the next request.
		if !plan.AllowedGroups.Allows(group) {
			return errSubscriptionCandidateUnavailable
		}
		unavailable.NoMatchingGroup = false

		// Claim the unique request id before the shared subscription row. A
		// duplicate waits here without holding quota needed by other requests.
		// The claim and debit still commit or roll back in the same transaction.
		record := &SubscriptionPreConsumeRecord{
			LifecycleVersion: 1, QuotaResetVersion: snapshot.QuotaResetVersion,
			RequestId: requestId, UserId: userId, UserSubscriptionId: snapshot.Id,
			PreConsumed: amount, AmountUsedTotalApplied: 1, Status: "consumed", AllowedGroups: plan.AllowedGroups,
		}
		claimDone := traceSubscriptionLock(tx, "request_claim")
		claimErr := tx.Create(record).Error
		claimDone(claimErr == nil)
		if claimErr != nil {
			duplicate = isSubscriptionPreConsumeDuplicate(claimErr)
			return claimErr
		}

		if _, _, resetDue, initializeSchedule := subscriptionResetState(snapshot, &plan, now); !resetDue && !initializeSchedule {
			// Fast path: one conditional UPDATE both takes the row lock and
			// enforces the remaining quota. Its lock lasts until COMMIT, so the
			// request-id claim above must stay before this statement.
			// plan_id is part of the predicate: if another instance repointed the
			// subscription at a different plan, the row no longer matches and the
			// slow path below re-evaluates the current plan under the row lock.
			lockDone := traceSubscriptionLock(tx, "subscription_quota")
			updated := tx.Model(&UserSubscription{}).
				Where("id = ? AND user_id = ? AND plan_id = ? AND status = ? AND end_time > ?", snapshot.Id, userId, snapshot.PlanId, "active", now).
				Where("quota_reset_version = ? AND next_reset_time = ? AND last_reset_time = ? AND start_time = ?", snapshot.QuotaResetVersion, snapshot.NextResetTime, snapshot.LastResetTime, snapshot.StartTime).
				Where("amount_used >= 0 AND amount_used <= ?", int64(math.MaxInt64)-amount).
				Where("amount_used_total >= 0 AND CASE WHEN amount_used_total < amount_used THEN amount_used ELSE amount_used_total END <= ?", int64(math.MaxInt64)-amount).
				Where("(amount_total <= 0 OR amount_used + ? <= amount_total)", amount).
				UpdateColumns(map[string]any{
					"amount_used":       gorm.Expr("amount_used + ?", amount),
					"amount_used_total": subscriptionLifetimeAfterDeltaExpr(amount),
					"updated_at":        common.GetTimestamp(),
				})
			lockDone(updated.Error == nil && updated.RowsAffected == 1)
			if updated.Error != nil {
				return updated.Error
			}
			if updated.RowsAffected == 1 {
				finished, err := finalizeSubscriptionReservation(tx, record, &plan, unavailable)
				if err != nil {
					return err
				}
				result = finished
				return nil
			}
			// The unlocked snapshot was stale: a reset may have become due or the
			// row changed. Re-evaluate under a row lock before giving up.
		}

		var locked UserSubscription
		lockDone := traceSubscriptionLock(tx, "subscription_quota")
		lockErr := lockForUpdate(tx).Where("id = ? AND user_id = ? AND status = ? AND end_time > ?", snapshot.Id, userId, "active", now).
			First(&locked).Error
		lockDone(lockErr == nil)
		if err := lockErr; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errSubscriptionCandidateUnavailable
			}
			return err
		}
		if !locked.AllowWalletOverflow {
			unavailable.AllowWallet = false
		}
		// The row lock is held now, so this read reflects the plan that is
		// actually in effect even if another instance repointed the subscription.
		if locked.PlanId != plan.Id {
			if err := tx.Where("id = ?", locked.PlanId).First(&plan).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return fmt.Errorf("subscription plan %d missing", locked.PlanId)
				}
				return err
			}
			if !plan.AllowedGroups.Allows(group) {
				return errSubscriptionCandidateUnavailable
			}
		}
		if err := maybeResetUserSubscriptionWithPlanTx(tx, &locked, &plan, now); err != nil {
			return err
		}
		if locked.AmountUsed < 0 || locked.AmountUsed > math.MaxInt64-amount {
			return errors.New("subscription quota overflow")
		}
		if locked.AmountUsedTotal < 0 {
			return errors.New("subscription quota overflow")
		}
		if locked.AmountTotal > 0 && locked.AmountTotal-locked.AmountUsed < amount {
			return errSubscriptionCandidateUnavailable
		}
		lifetimeUsed := max(locked.AmountUsedTotal, locked.AmountUsed)
		if lifetimeUsed > math.MaxInt64-amount {
			return errors.New("subscription quota overflow")
		}
		updated := tx.Model(&UserSubscription{}).
			Where("id = ?", locked.Id).
			Where("(amount_total <= 0 OR amount_used + ? <= amount_total)", amount).
			UpdateColumns(map[string]any{
				"amount_used":       locked.AmountUsed + amount,
				"amount_used_total": lifetimeUsed + amount,
				"updated_at":        common.GetTimestamp(),
			})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected == 0 {
			return errSubscriptionCandidateUnavailable
		}
		finished, err := finalizeSubscriptionReservation(tx, record, &plan, unavailable)
		if err != nil {
			return err
		}
		result = finished
		return nil
	})
	if err != nil {
		return nil, duplicate, err
	}
	return result, duplicate, nil
}

// finalizeSubscriptionReservation returns the exact post-debit balance while
// the quota row is still locked. Only a reset or plan change needs another
// ledger write; the common path has already claimed the request before locking.
func finalizeSubscriptionReservation(tx *gorm.DB, record *SubscriptionPreConsumeRecord, plan *SubscriptionPlan, unavailable *SubscriptionQuotaError) (*SubscriptionPreConsumeResult, error) {
	var current UserSubscription
	if err := tx.Select("amount_total", "amount_used", "quota_reset_version", "allow_wallet_overflow").
		Where("id = ?", record.UserSubscriptionId).First(&current).Error; err != nil {
		return nil, err
	}
	if !current.AllowWalletOverflow {
		unavailable.AllowWallet = false
	}
	if record.QuotaResetVersion != current.QuotaResetVersion || !slices.Equal(record.AllowedGroups, plan.AllowedGroups) {
		record.QuotaResetVersion = current.QuotaResetVersion
		record.AllowedGroups = plan.AllowedGroups
		if err := tx.Model(record).Updates(map[string]any{
			"quota_reset_version": record.QuotaResetVersion,
			"allowed_groups":      record.AllowedGroups,
		}).Error; err != nil {
			return nil, err
		}
	}
	return &SubscriptionPreConsumeResult{
		UserSubscriptionId: record.UserSubscriptionId,
		QuotaResetVersion:  current.QuotaResetVersion,
		PreConsumed:        record.PreConsumed,
		AmountTotal:        current.AmountTotal,
		AmountUsedBefore:   current.AmountUsed - record.PreConsumed,
		AmountUsedAfter:    current.AmountUsed,
		AllowedGroups:      record.AllowedGroups,
		PlanId:             plan.Id,
		PlanTitle:          plan.Title,
	}, nil
}

func loadSubscriptionPreConsumeRecord(db *gorm.DB, requestId string, userId int) (*SubscriptionPreConsumeResult, bool, error) {
	var existing SubscriptionPreConsumeRecord
	query := db.Where("request_id = ?", requestId).Limit(1).Find(&existing)
	if query.Error != nil {
		return nil, false, query.Error
	}
	if query.RowsAffected == 0 {
		return nil, false, nil
	}
	result, err := subscriptionPreConsumeFromRecord(db, &existing, userId)
	if err != nil {
		return nil, true, err
	}
	return result, true, nil
}
func getExistingSubscriptionPreConsume(db *gorm.DB, requestId string, userId int) (*SubscriptionPreConsumeResult, error) {
	var result *SubscriptionPreConsumeResult
	err := db.Transaction(func(tx *gorm.DB) error {
		var existing SubscriptionPreConsumeRecord
		query := tx.Where("request_id = ?", requestId).Limit(1).Find(&existing)
		if query.Error != nil {
			return query.Error
		}
		if query.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		var err error
		result, err = subscriptionPreConsumeFromRecord(tx, &existing, userId)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func isSubscriptionPreConsumeDuplicate(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		return mysqlErr.Number == 1062
	}
	var postgresErr *pgconn.PgError
	if errors.As(err, &postgresErr) {
		return postgresErr.Code == "23505"
	}
	var sqliteErr *sqlitedriver.Error
	// SQLite extended constraint codes: PRIMARYKEY and UNIQUE.
	return errors.As(err, &sqliteErr) && (sqliteErr.Code() == 1555 || sqliteErr.Code() == 2067)
}

func isSubscriptionTransactionRetryable(err error) bool {
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && (mysqlErr.Number == 1205 || mysqlErr.Number == 1213) {
		return true
	}
	var postgresErr *pgconn.PgError
	return errors.As(err, &postgresErr) && postgresErr.Code == "40P01"
}

// Idempotent requests retain their original scope after administrator edits.
func subscriptionPreConsumeFromRecord(tx *gorm.DB, record *SubscriptionPreConsumeRecord, userId int) (*SubscriptionPreConsumeResult, error) {
	if record.UserId != userId || record.Status != "consumed" {
		return nil, errors.New("subscription pre-consume unavailable or already refunded")
	}
	var sub UserSubscription
	if err := tx.Where("id = ?", record.UserSubscriptionId).First(&sub).Error; err != nil {
		return nil, err
	}
	var plan SubscriptionPlan
	if err := tx.Select("title").Where("id = ?", sub.PlanId).First(&plan).Error; err != nil {
		return nil, err
	}
	return &SubscriptionPreConsumeResult{UserSubscriptionId: sub.Id, PreConsumed: record.PreConsumed, AmountTotal: sub.AmountTotal,
		QuotaResetVersion: record.QuotaResetVersion, AmountUsedBefore: sub.AmountUsed, AmountUsedAfter: sub.AmountUsed,
		AllowedGroups: record.AllowedGroups, PlanId: sub.PlanId, PlanTitle: plan.Title}, nil
}

// withSubscriptionPreConsumeTx serializes a request before its subscription.
// Reservations claim the unique request id before the subscription too;
// resets only lock subscriptions, so neither introduces a reverse record lock.
func withSubscriptionPreConsumeTx(db *gorm.DB, requestID, operation string, apply func(*gorm.DB, *SubscriptionPreConsumeRecord, *UserSubscription) error) (retErr error) {
	if strings.TrimSpace(requestID) == "" {
		return errors.New("requestId is empty")
	}
	// Observe existing settlement/refund behavior without introducing a new
	// timeout or retry policy before durable recovery is available.
	diagnostics := newSubscriptionDBTrace(db, requestID, operation)
	defer func() { diagnostics.finish(retErr) }()
	ctx := context.WithValue(db.Statement.Context, subscriptionDBTraceKey{}, diagnostics)
	return withSubscriptionConnection(db.WithContext(ctx), func(conn *gorm.DB) error {
		return subscriptionTransaction(conn, nil, func(tx *gorm.DB) error {
			var lockedRecord struct {
				SubscriptionPreConsumeRecord
				BillingConnectionID uint64 `gorm:"column:billing_connection_id"`
			}
			query := lockForUpdate(tx).Model(&SubscriptionPreConsumeRecord{}).Select("?.*", clause.Table{Name: clause.CurrentTable})
			if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
				query = query.Select("?.*, CONNECTION_ID() AS billing_connection_id", clause.Table{Name: clause.CurrentTable})
			}
			lockDone := traceSubscriptionLock(tx, "request_ledger")
			lockErr := query.Where("request_id = ?", requestID).First(&lockedRecord).Error
			lockDone(lockErr == nil)
			if lockErr != nil {
				return lockErr
			}
			diagnostics.ConnectionID = lockedRecord.BillingConnectionID
			record := lockedRecord.SubscriptionPreConsumeRecord
			if record.Status == "refunded" {
				return apply(tx, &record, nil)
			}
			var sub UserSubscription
			lockDone = traceSubscriptionLock(tx, "subscription_quota")
			lockErr = lockForUpdate(tx).Where("id = ?", record.UserSubscriptionId).First(&sub).Error
			lockDone(lockErr == nil)
			if lockErr != nil {
				return lockErr
			}
			if record.PreConsumed < 0 || record.SettledAmount < 0 || sub.AmountUsed < 0 {
				return errors.New("invalid subscription quota state")
			}
			return apply(tx, &record, &sub)
		})
	})
}

// applySubscriptionConsumptionTx adjusts actual consumption without a plan cap.
// Negative amounts cannot reverse another request's consumption. Both operands
// are validated nonnegative before subtraction by the lifecycle operations.
func applySubscriptionLifetimeConsumptionTx(tx *gorm.DB, sub *UserSubscription, delta int64) error {
	if sub == nil {
		return errors.New("subscription is nil")
	}
	if sub.AmountUsed < 0 || sub.AmountUsedTotal < 0 {
		return errors.New("invalid subscription quota state")
	}
	if delta == 0 {
		return nil
	}
	if delta == math.MinInt64 {
		return errors.New("subscription lifetime quota underflow")
	}
	lifetimeUsed := max(sub.AmountUsedTotal, sub.AmountUsed)
	if delta > 0 && lifetimeUsed > math.MaxInt64-delta {
		return errors.New("subscription lifetime quota overflow")
	}
	if delta < 0 && (lifetimeUsed < -delta || lifetimeUsed+delta < sub.AmountUsed) {
		return errors.New("subscription lifetime quota underflow")
	}
	sub.AmountUsedTotal = lifetimeUsed + delta
	return tx.Model(sub).UpdateColumns(map[string]any{
		"amount_used_total": sub.AmountUsedTotal,
		"updated_at":        common.GetTimestamp(),
	}).Error
}

func reconcileSubscriptionConsumptionTx(tx *gorm.DB, record *SubscriptionPreConsumeRecord, sub *UserSubscription, previous, actual int64) error {
	if record.QuotaResetVersion == sub.QuotaResetVersion {
		if err := applySubscriptionConsumptionTx(tx, sub, actual-previous); err != nil {
			return err
		}
	} else {
		delta := actual - previous
		if record.AmountUsedTotalApplied == 0 {
			// Legacy reservations from earlier cycles were lost when the old
			// amount_used counter reset, so add their finalized usage once.
			delta = actual
		}
		if err := applySubscriptionLifetimeConsumptionTx(tx, sub, delta); err != nil {
			return err
		}
	}
	record.AmountUsedTotalApplied = 1
	return nil
}

func applySubscriptionConsumptionTx(tx *gorm.DB, sub *UserSubscription, delta int64) error {
	if sub == nil {
		return errors.New("subscription is nil")
	}
	if sub.AmountUsed < 0 || sub.AmountUsedTotal < 0 {
		return errors.New("invalid subscription quota state")
	}
	if delta > 0 && sub.AmountUsed > math.MaxInt64-delta {
		return errors.New("subscription quota overflow")
	}
	if delta == math.MinInt64 {
		return errors.New("subscription quota underflow")
	}
	if delta < 0 && sub.AmountUsed < -delta {
		return errors.New("subscription quota underflow")
	}
	if delta == 0 {
		return nil
	}
	lifetimeUsed := max(sub.AmountUsedTotal, sub.AmountUsed)
	if delta > 0 && lifetimeUsed > math.MaxInt64-delta {
		return errors.New("subscription quota overflow")
	}
	if delta < 0 && lifetimeUsed < -delta {
		return errors.New("subscription quota underflow")
	}
	sub.AmountUsed += delta
	sub.AmountUsedTotal = lifetimeUsed + delta
	return tx.Model(sub).Updates(map[string]any{
		"amount_used":       sub.AmountUsed,
		"amount_used_total": sub.AmountUsedTotal,
		"updated_at":        common.GetTimestamp(),
	}).Error
}

// ReserveSubscriptionPreConsume changes an outstanding reservation. Unlike
// completed consumption, positive reservations must fit the subscription cap.
// This delta API is not idempotent; callers must not replay successful changes.
func ReserveSubscriptionPreConsume(requestID string, delta int64) error {
	return withSubscriptionPreConsumeTx(DB, requestID, "reserve", func(tx *gorm.DB, record *SubscriptionPreConsumeRecord, sub *UserSubscription) error {
		if record.Status != "consumed" {
			return errors.New("subscription reservation is no longer consumed")
		}
		if record.QuotaResetVersion != sub.QuotaResetVersion {
			return errors.New("subscription reservation belongs to an earlier quota cycle")
		}
		if delta == math.MinInt64 || delta < -record.PreConsumed || delta > 0 && record.PreConsumed > math.MaxInt64-delta {
			return errors.New("invalid subscription reservation delta")
		}
		if delta > 0 && sub.AmountTotal > 0 && (sub.AmountUsed > sub.AmountTotal || delta > sub.AmountTotal-sub.AmountUsed) {
			return errors.New("subscription used exceeds total")
		}
		if err := applySubscriptionConsumptionTx(tx, sub, delta); err != nil {
			return err
		}
		record.PreConsumed += delta
		record.AmountUsedTotalApplied = 1
		return tx.Save(record).Error
	})
}

// SettleSubscriptionPreConsume finalizes actual consumption. Repeating the same
// amount is safe; a different amount requires explicit task correction instead.
func SettleSubscriptionPreConsume(requestID string, actual int64) error {
	return settleSubscriptionPreConsume(DB, requestID, actual)
}

func settleSubscriptionPreConsume(db *gorm.DB, requestID string, actual int64) error {
	if actual < 0 {
		return errors.New("subscription actual consumption cannot be negative")
	}
	return withSubscriptionPreConsumeTx(db, requestID, "settle", func(tx *gorm.DB, record *SubscriptionPreConsumeRecord, sub *UserSubscription) error {
		previous := record.PreConsumed
		switch record.Status {
		case "task_settled":
			return nil
		case "settled":
			if record.SettledAmount == actual {
				return nil
			}
			return errors.New("subscription already settled with a different amount")
		case "consumed":
		default:
			return errors.New("subscription consumption cannot be settled")
		}
		if err := reconcileSubscriptionConsumptionTx(tx, record, sub, previous, actual); err != nil {
			return err
		}
		record.Status = "settled"
		record.SettledAmount = actual
		return tx.Save(record).Error
	})
}

// AdjustTaskSubscriptionPreConsume publishes a task's absolute consumption.
// Legacy consumed records did not track submission settlement, so their baseline
// comes from the persisted task quota. Modern reservations track it themselves.
// Task completion wins over a later session settlement; subsequent corrections
// compare the caller's previous task quota to prevent stale absolute replays.
func AdjustTaskSubscriptionPreConsume(requestID string, previousTaskQuota, actual int64) error {
	return adjustTaskSubscriptionPreConsume(DB, requestID, previousTaskQuota, actual)
}

func adjustTaskSubscriptionPreConsume(db *gorm.DB, requestID string, previousTaskQuota, actual int64) error {
	if previousTaskQuota < 0 || actual < 0 {
		return errors.New("subscription task consumption cannot be negative")
	}
	return withSubscriptionPreConsumeTx(db, requestID, "task_adjust", func(tx *gorm.DB, record *SubscriptionPreConsumeRecord, sub *UserSubscription) error {
		previous := record.PreConsumed
		switch record.Status {
		case "consumed":
			if record.LifecycleVersion == 0 {
				previous = previousTaskQuota
			}
		case "settled", "task_settled":
			if record.SettledAmount != actual && record.SettledAmount != previousTaskQuota {
				return errors.New("subscription task consumption conflicts with previous quota")
			}
			previous = record.SettledAmount
		default:
			return errors.New("subscription task consumption cannot be adjusted")
		}
		if err := reconcileSubscriptionConsumptionTx(tx, record, sub, previous, actual); err != nil {
			return err
		}
		record.Status = "task_settled"
		record.SettledAmount = actual
		return tx.Save(record).Error
	})
}

// RefundSubscriptionPreConsume only cancels an outstanding reservation. A
// settled consumption must use the explicit task correction API instead.
func RefundSubscriptionPreConsume(requestID string) error {
	return withSubscriptionPreConsumeTx(DB, requestID, "refund", refundSubscriptionReservation)
}

func refundSubscriptionReservation(tx *gorm.DB, record *SubscriptionPreConsumeRecord, sub *UserSubscription) error {
	if record.Status == "refunded" || record.Status == "settled" || record.Status == "task_settled" {
		return nil
	}
	if record.Status != "consumed" {
		return errors.New("settled subscription consumption cannot be refunded")
	}
	if record.QuotaResetVersion == sub.QuotaResetVersion {
		if err := applySubscriptionConsumptionTx(tx, sub, -record.PreConsumed); err != nil {
			return err
		}
	} else if record.AmountUsedTotalApplied > 0 {
		if err := applySubscriptionLifetimeConsumptionTx(tx, sub, -record.PreConsumed); err != nil {
			return err
		}
	}
	record.Status = "refunded"
	return tx.Save(record).Error
}

// CancelSubscriptionPreConsumeContext fences a failed pre-consume by its unique
// request id. The insert serializes against an in-flight reservation, including
// one whose COMMIT reply was lost. A tombstone prevents any later debit with
// this id; an existing committed reservation is refunded exactly once.
func CancelSubscriptionPreConsumeContext(ctx context.Context, requestID string, userID int) error {
	if requestID == "" || userID <= 0 {
		return errors.New("invalid subscription cancellation")
	}
	db := DB.WithContext(ctx)
	for attempt := 1; ; attempt++ {
		record := SubscriptionPreConsumeRecord{RequestId: requestID, UserId: userID, Status: "refunded", LifecycleVersion: 1}
		err := db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "request_id"}}, DoNothing: true}).Create(&record).Error
		if err == nil {
			err = withSubscriptionPreConsumeTx(db, requestID, "cancel", func(tx *gorm.DB, r *SubscriptionPreConsumeRecord, sub *UserSubscription) error {
				if r.UserId != userID {
					return errors.New("subscription cancellation ownership mismatch")
				}
				return refundSubscriptionReservation(tx, r, sub)
			})
		}
		if err == nil || attempt >= 3 || !IsTemporaryBillingError(err) || ctx.Err() != nil {
			return err
		}
		if err := waitForSubscriptionRetry(ctx, time.Duration(25*attempt+rand.IntN(50))*time.Millisecond); err != nil {
			return err
		}
	}
}

// ResetDueSubscriptions resets subscriptions whose next_reset_time has passed.
func ResetDueSubscriptions(limit int) (int, error) {
	if limit <= 0 {
		limit = 200
	}
	now := GetDBTimestamp()
	var subs []UserSubscription
	if err := DB.Where("next_reset_time > 0 AND next_reset_time <= ? AND status = ?", now, "active").
		Order("next_reset_time asc").
		Limit(limit).
		Find(&subs).Error; err != nil {
		return 0, err
	}
	if len(subs) == 0 {
		return 0, nil
	}
	resetCount := 0
	for _, sub := range subs {
		subCopy := sub
		plan, err := getSubscriptionPlanByIdTx(nil, sub.PlanId)
		if err != nil || plan == nil {
			continue
		}
		err = DB.Transaction(func(tx *gorm.DB) error {
			var locked UserSubscription
			if err := lockForUpdate(tx).
				Where("id = ? AND next_reset_time > 0 AND next_reset_time <= ?", subCopy.Id, now).
				First(&locked).Error; err != nil {
				return nil
			}
			if err := maybeResetUserSubscriptionWithPlanTx(tx, &locked, plan, now); err != nil {
				return err
			}
			resetCount++
			return nil
		})
		if err != nil {
			return resetCount, err
		}
	}
	return resetCount, nil
}

// CleanupSubscriptionPreConsumeRecords removes old idempotency records to keep table small.
func CleanupSubscriptionPreConsumeRecords(olderThanSeconds int64) (int64, error) {
	if olderThanSeconds <= 0 {
		olderThanSeconds = 7 * 24 * 3600
	}
	cutoff := GetDBTimestamp() - olderThanSeconds
	res := DB.Where("updated_at < ?", cutoff).Delete(&SubscriptionPreConsumeRecord{})
	return res.RowsAffected, res.Error
}

type SubscriptionPlanInfo struct {
	PlanId    int
	PlanTitle string
}

func GetSubscriptionPlanInfoByUserSubscriptionId(userSubscriptionId int) (*SubscriptionPlanInfo, error) {
	if userSubscriptionId <= 0 {
		return nil, errors.New("invalid userSubscriptionId")
	}
	cacheKey := fmt.Sprintf("sub:%d", userSubscriptionId)
	if cached, found, err := getSubscriptionPlanInfoCache().Get(cacheKey); err == nil && found {
		return &cached, nil
	}
	var sub UserSubscription
	if err := DB.Where("id = ?", userSubscriptionId).First(&sub).Error; err != nil {
		return nil, err
	}
	plan, err := getSubscriptionPlanByIdTx(nil, sub.PlanId)
	if err != nil {
		return nil, err
	}
	info := &SubscriptionPlanInfo{
		PlanId:    sub.PlanId,
		PlanTitle: plan.Title,
	}
	_ = getSubscriptionPlanInfoCache().SetWithTTL(cacheKey, *info, subscriptionPlanInfoCacheTTL())
	return info, nil
}

// Update subscription used amount by delta (positive consume more, negative refund).
func PostConsumeUserSubscriptionDelta(userSubscriptionId int, delta int64) error {
	if userSubscriptionId <= 0 {
		return errors.New("invalid userSubscriptionId")
	}
	if delta == 0 {
		return nil
	}
	return postConsumeUserSubscriptionDeltaTx(DB, userSubscriptionId, delta)
}

// PostConsumeUserSubscriptionDeltaForCycle applies an asynchronous task
// adjustment to its original quota cycle. If the subscription has since reset,
// only the lifetime counter changes because the task did not use the new cycle.
func PostConsumeUserSubscriptionDeltaForCycle(userSubscriptionId int, delta, quotaResetVersion int64) error {
	if userSubscriptionId <= 0 {
		return errors.New("invalid userSubscriptionId")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var sub UserSubscription
		if err := lockForUpdate(tx).Select("id", "amount_total", "amount_used", "amount_used_total", "quota_reset_version").
			Where("id = ?", userSubscriptionId).First(&sub).Error; err != nil {
			return err
		}
		if sub.AmountUsed < 0 || sub.AmountUsedTotal < 0 {
			return errors.New("invalid subscription quota state")
		}
		if sub.QuotaResetVersion != quotaResetVersion {
			return applySubscriptionLifetimeDeltaClampedTx(tx, &sub, delta)
		}
		return applySubscriptionCurrentCycleDeltaTx(tx, &sub, delta)
	})
}

func applySubscriptionLifetimeDeltaClampedTx(tx *gorm.DB, sub *UserSubscription, delta int64) error {
	if delta == 0 {
		return nil
	}
	lifetimeUsed := max(sub.AmountUsedTotal, sub.AmountUsed)
	newLifetimeUsed := int64(0)
	if delta != math.MinInt64 {
		if delta > 0 && lifetimeUsed > math.MaxInt64-delta {
			return errors.New("subscription lifetime quota overflow")
		}
		newLifetimeUsed = max(lifetimeUsed+delta, 0)
	}
	if newLifetimeUsed == sub.AmountUsedTotal {
		return nil
	}
	return tx.Model(&UserSubscription{}).Where("id = ?", sub.Id).UpdateColumns(map[string]any{
		"amount_used_total": newLifetimeUsed,
		"updated_at":        common.GetTimestamp(),
	}).Error
}

func applySubscriptionCurrentCycleDeltaTx(tx *gorm.DB, sub *UserSubscription, delta int64) error {
	if delta == 0 {
		return nil
	}
	if delta > 0 && sub.AmountUsed > math.MaxInt64-delta {
		return errors.New("subscription used amount overflow")
	}
	lifetimeUsed := max(sub.AmountUsedTotal, sub.AmountUsed)
	if delta > 0 && lifetimeUsed > math.MaxInt64-delta {
		return errors.New("subscription used amount overflow")
	}
	newUsed := int64(0)
	newLifetimeUsed := int64(0)
	if delta != math.MinInt64 {
		newUsed = max(sub.AmountUsed+delta, 0)
		newLifetimeUsed = max(lifetimeUsed+delta, 0)
	}
	if sub.AmountTotal > 0 && newUsed > sub.AmountTotal {
		return fmt.Errorf("subscription used exceeds total, used=%d total=%d", newUsed, sub.AmountTotal)
	}
	if newUsed == sub.AmountUsed && newLifetimeUsed == sub.AmountUsedTotal {
		return nil
	}
	return tx.Model(&UserSubscription{}).Where("id = ?", sub.Id).UpdateColumns(map[string]any{
		"amount_used":       newUsed,
		"amount_used_total": newLifetimeUsed,
		"updated_at":        common.GetTimestamp(),
	}).Error
}

// subscriptionLifetimeAfterDeltaExpr keeps the lifetime counter based on
// the pre-update current-cycle amount. MySQL evaluates assignments in a
// multi-column UPDATE from left to right, so amount_used_total must reconstruct
// the old amount_used after amount_used has already been updated. SQLite and
// PostgreSQL evaluate both expressions from the old row, so they use the
// ordinary column reference.
func subscriptionLifetimeAfterDeltaExpr(delta int64) clause.Expr {
	if delta == math.MinInt64 {
		return gorm.Expr("?", int64(0))
	}
	oldUsedSQL := "amount_used"
	oldUsedVars := []any(nil)
	if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		oldUsedSQL = "amount_used - ?"
		oldUsedVars = []any{delta}
	}
	maxUsedSQL := "CASE WHEN amount_used_total < " + oldUsedSQL + " THEN " + oldUsedSQL + " ELSE amount_used_total END"
	maxUsedVars := make([]any, 0, len(oldUsedVars)*2)
	maxUsedVars = append(maxUsedVars, oldUsedVars...)
	maxUsedVars = append(maxUsedVars, oldUsedVars...)
	if delta >= 0 {
		return gorm.Expr(maxUsedSQL+" + ?", append(maxUsedVars, delta)...)
	}
	vars := make([]any, 0, len(maxUsedVars)*2+2)
	vars = append(vars, maxUsedVars...)
	vars = append(vars, -delta)
	vars = append(vars, maxUsedVars...)
	vars = append(vars, delta)
	return gorm.Expr("CASE WHEN "+maxUsedSQL+" < ? THEN 0 ELSE "+maxUsedSQL+" + ? END", vars...)
}

func postConsumeUserSubscriptionDeltaTx(tx *gorm.DB, userSubscriptionId int, delta int64) error {
	// A conditional UPDATE takes the row lock and checks the current quota in
	// one statement. Concurrent nodes cannot overwrite a stale read or overdraw
	// a limited subscription. The caller's transaction is retained for refunds.
	query := tx.Session(&gorm.Session{SkipDefaultTransaction: true}).Model(&UserSubscription{}).
		Where("id = ?", userSubscriptionId)
	var amountUsed any
	var amountUsedTotal any
	if delta > 0 {
		query = query.Where("amount_used <= ?", int64(math.MaxInt64)-delta).
			Where("amount_used >= 0 AND amount_used_total >= 0 AND CASE WHEN amount_used_total < amount_used THEN amount_used ELSE amount_used_total END <= ?", int64(math.MaxInt64)-delta).
			Where("amount_used <= CASE WHEN amount_total > 0 THEN amount_total - ? ELSE ? END", delta, int64(math.MaxInt64)-delta)
		amountUsed = gorm.Expr("amount_used + ?", delta)
		amountUsedTotal = subscriptionLifetimeAfterDeltaExpr(delta)
	} else if delta == math.MinInt64 {
		// Every valid nonnegative balance is smaller than this refund; avoid
		// negating MinInt64 while preserving the existing clamp-to-zero rule.
		amountUsed = int64(0)
		amountUsedTotal = int64(0)
	} else {
		amountUsed = gorm.Expr("CASE WHEN amount_used < ? THEN 0 ELSE amount_used + ? END", -delta, delta)
		amountUsedTotal = subscriptionLifetimeAfterDeltaExpr(delta)
		query = query.Where("amount_total <= 0 OR CASE WHEN amount_used < ? THEN 0 ELSE amount_used + ? END <= amount_total", -delta, delta)
	}
	result := query.UpdateColumns(map[string]any{
		"amount_used":       amountUsed,
		"amount_used_total": amountUsedTotal,
		"updated_at":        common.GetTimestamp(),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected > 0 {
		return nil
	}
	// MySQL can report zero changed rows for a refund already clamped at zero
	// in the same second. Nothing was changed, so resolve this cold path under
	// a row lock; a concurrent charge/plan edit must not make us acknowledge an
	// unapplied refund. Preserve a caller's outer transaction via a savepoint.
	return tx.Transaction(func(locked *gorm.DB) error {
		var sub UserSubscription
		if err := lockForUpdate(locked).Select("id", "amount_total", "amount_used", "amount_used_total").
			Where("id = ?", userSubscriptionId).First(&sub).Error; err != nil {
			return err
		}
		if sub.AmountUsed < 0 || sub.AmountUsedTotal < 0 {
			return errors.New("invalid subscription quota state")
		}
		if delta > 0 && sub.AmountUsed > math.MaxInt64-delta {
			return errors.New("subscription used amount overflow")
		}
		lifetimeUsed := max(sub.AmountUsedTotal, sub.AmountUsed)
		newUsed := int64(0)
		newLifetimeUsed := int64(0)
		if delta != math.MinInt64 {
			newUsed = max(sub.AmountUsed+delta, 0)
			if delta > 0 {
				if lifetimeUsed > math.MaxInt64-delta {
					return errors.New("subscription used amount overflow")
				}
				newLifetimeUsed = lifetimeUsed + delta
			} else {
				newLifetimeUsed = max(lifetimeUsed+delta, 0)
			}
		}
		if sub.AmountTotal > 0 && newUsed > sub.AmountTotal {
			return fmt.Errorf("subscription used exceeds total, used=%d total=%d", newUsed, sub.AmountTotal)
		}
		if newUsed == sub.AmountUsed && newLifetimeUsed == sub.AmountUsedTotal {
			return nil
		}
		return locked.Model(&UserSubscription{}).Where("id = ?", userSubscriptionId).
			UpdateColumns(map[string]any{
				"amount_used":       newUsed,
				"amount_used_total": newLifetimeUsed,
				"updated_at":        common.GetTimestamp(),
			}).Error
	})
}
