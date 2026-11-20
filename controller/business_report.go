package controller

import (
	"encoding/csv"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

type businessReport struct {
	UpdatedAt      int64            `json:"updated_at"`
	Timezone       string           `json:"timezone"`
	Overview       map[string]any   `json:"overview"`
	Periods        map[string]any   `json:"periods"`
	Trend          []map[string]any `json:"trend"`
	WeeklyTrend    []map[string]any `json:"weekly_trend"`
	PaymentQuality map[string]any   `json:"payment_quality"`
	Referral       map[string]any   `json:"referral"`
	Gifts          map[string]any   `json:"gifts"`
}

// businessReportTrendWeeks is the number of calendar weeks in the weekly trend,
// counting the current partial week.
const businessReportTrendWeeks = 12

// businessReportNow lets tests pin calendar boundaries such as week and month starts.
var businessReportNow = time.Now

func reportBounds(c *gin.Context) (time.Time, time.Time) {
	loc, _ := time.LoadLocation("Asia/Shanghai")
	now := businessReportNow().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	start := today.AddDate(0, 0, -29)
	end := today.AddDate(0, 0, 1).Add(-time.Nanosecond)
	if raw := c.Query("start"); raw != "" {
		if t, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
			start = t
		}
	}
	if raw := c.Query("end"); raw != "" {
		if t, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
			end = t.AddDate(0, 0, 1).Add(-time.Nanosecond)
		}
	}
	return start, end
}

func moneyBetween(start, end time.Time) (float64, int64) {
	var row struct {
		Money float64
		Count int64
	}
	model.DB.Model(&model.TopUp{}).Select("COALESCE(SUM(money),0) AS money, COUNT(*) AS count").Where("status = ? AND (is_gift = ? OR is_gift IS NULL) AND complete_time >= ? AND complete_time <= ?", common.TopUpStatusSuccess, false, start.Unix(), end.Unix()).Scan(&row)
	return row.Money, row.Count
}

func userCountBetween(start, end time.Time) int64 {
	var n int64
	model.DB.Model(&model.User{}).Where("status = ? AND created_at >= ? AND created_at <= ?", common.UserStatusEnabled, start.Unix(), end.Unix()).Count(&n)
	return n
}

// paidUsersBetween counts active accounts with a paid, non-gift top-up in the
// window; returning payers count once and soft-deleted accounts are excluded.
func paidUsersBetween(start, end time.Time) int64 {
	var n int64
	model.DB.Model(&model.TopUp{}).
		Where("status = ? AND (is_gift = ? OR is_gift IS NULL) AND money > 0 AND complete_time >= ? AND complete_time <= ? AND user_id IN (?)", common.TopUpStatusSuccess, false, start.Unix(), end.Unix(), model.DB.Model(&model.User{}).Select("id").Where("status = ?", common.UserStatusEnabled)).
		Distinct("user_id").
		Count(&n)
	return n
}

// activeRevenueBetween sums paid, non-gift top-ups of enabled accounts that are
// not soft-deleted, matching the population used by paid-user counts.
func activeRevenueBetween(start, end time.Time) float64 {
	var revenue float64
	model.DB.Model(&model.TopUp{}).Select("COALESCE(SUM(money),0)").
		Where("status = ? AND (is_gift = ? OR is_gift IS NULL) AND complete_time >= ? AND complete_time <= ? AND user_id IN (?)", common.TopUpStatusSuccess, false, start.Unix(), end.Unix(), model.DB.Model(&model.User{}).Select("id").Where("status = ?", common.UserStatusEnabled)).
		Scan(&revenue)
	return revenue
}

func referralStats() (int64, float64, float64) {
	var registrations int64
	model.DB.Model(&model.User{}).Where("status = ? AND inviter_id > 0", common.UserStatusEnabled).Count(&registrations)
	var rows []struct {
		Level int
		Quota int64
	}
	model.DB.Model(&model.ReferralReward{}).Select("level, COALESCE(SUM(quota),0) AS quota").Where("status <> ?", model.ReferralRewardCancelled).Group("level").Find(&rows)
	var direct, team float64
	for _, row := range rows {
		if row.Level == 1 {
			direct += float64(row.Quota) / common.QuotaPerUnit
		} else if row.Level == 2 {
			team += float64(row.Quota) / common.QuotaPerUnit
		}
	}
	return registrations, direct, team
}

func GetBusinessReport(c *gin.Context) {
	start, end := reportBounds(c)
	now := businessReportNow()
	revenue, _ := moneyBetween(time.Unix(0, 0), now)
	// User ratios share the enabled registered-user population, excluding
	// disabled and soft-deleted accounts from conversion, ARPU and ARPPU.
	paidUsers := int64(0)
	model.DB.Model(&model.TopUp{}).
		Where("status = ? AND (is_gift = ? OR is_gift IS NULL) AND money > 0 AND user_id IN (?)", common.TopUpStatusSuccess, false, model.DB.Model(&model.User{}).Select("id").Where("status = ?", common.UserStatusEnabled)).
		Distinct("user_id").
		Count(&paidUsers)
	activeRevenue := activeRevenueBetween(time.Unix(0, 0), now)
	totalUsers := int64(0)
	model.DB.Model(&model.User{}).Where("status = ?", common.UserStatusEnabled).Count(&totalUsers)
	today := now.In(start.Location())
	dayStart := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location())
	dayEnd := dayStart.AddDate(0, 0, 1).Add(-time.Nanosecond)
	dayRevenue, _ := moneyBetween(dayStart, dayEnd)
	weekStart := dayStart.AddDate(0, 0, -(int(dayStart.Weekday())+6)%7)
	weekRevenue, _ := moneyBetween(weekStart, dayEnd)
	weekPaidUsers := paidUsersBetween(weekStart, dayEnd)
	weekRegisteredUsers := userCountBetween(weekStart, dayEnd)
	monthStart := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location())
	monthRevenue, _ := moneyBetween(monthStart, dayEnd)
	trend := make([]map[string]any, 0)
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		dayEnd := d.AddDate(0, 0, 1).Add(-time.Nanosecond)
		r, _ := moneyBetween(d, dayEnd)
		trend = append(trend, map[string]any{"date": d.Format("2006-01-02"), "revenue": r})
	}
	// Weekly buckets follow the Monday-based calendar week and are independent of
	// the daily trend range. ARPPU uses active payers' revenue, like the overview.
	weeklyTrend := make([]map[string]any, 0, businessReportTrendWeeks)
	for i := businessReportTrendWeeks - 1; i >= 0; i-- {
		bucketStart := weekStart.AddDate(0, 0, -7*i)
		bucketEnd := bucketStart.AddDate(0, 0, 7).Add(-time.Nanosecond)
		bucketRevenue, bucketOrders := moneyBetween(bucketStart, bucketEnd)
		bucketPayers := paidUsersBetween(bucketStart, bucketEnd)
		arppu := float64(0)
		if bucketPayers > 0 {
			arppu = activeRevenueBetween(bucketStart, bucketEnd) / float64(bucketPayers)
		}
		weeklyTrend = append(weeklyTrend, map[string]any{
			"week_start":       bucketStart.Format("2006-01-02"),
			"registered_users": userCountBetween(bucketStart, bucketEnd),
			"revenue":          bucketRevenue,
			"orders":           bucketOrders,
			"paid_users":       bucketPayers,
			"arppu":            arppu,
		})
	}
	reg, direct, team := referralStats()
	// Gift orders carry no payment in Money; their value is the credited quota.
	var giftOrders []model.TopUp
	model.DB.Select("amount", "money", "payment_method", "payment_provider").
		Where("status = ? AND is_gift = ? AND complete_time <= ?", common.TopUpStatusSuccess, true, now.Unix()).
		Find(&giftOrders)
	giftQuota := int64(0)
	for _, order := range giftOrders {
		if quota, err := order.CreditedQuota(); err == nil {
			giftQuota += int64(quota)
		}
	}
	periods := map[string]any{
		"today":                 dayRevenue,
		"week":                  weekRevenue,
		"month":                 monthRevenue,
		"total":                 revenue,
		"week_paid_users":       weekPaidUsers,
		"week_registered_users": weekRegisteredUsers,
	}
	report := businessReport{UpdatedAt: now.Unix(), Timezone: "UTC+8", Overview: map[string]any{"registered_users": totalUsers, "paid_users": paidUsers, "paid_conversion": func() float64 {
		if totalUsers == 0 {
			return 0
		}
		return float64(paidUsers) * 100 / float64(totalUsers)
	}(), "revenue": revenue}, Periods: periods, Trend: trend, WeeklyTrend: weeklyTrend, PaymentQuality: map[string]any{"arppu": func() float64 {
		if paidUsers == 0 {
			return 0
		}
		return activeRevenue / float64(paidUsers)
	}(), "arpu": func() float64 {
		if totalUsers == 0 {
			return 0
		}
		return activeRevenue / float64(totalUsers)
	}(), "paid_users": paidUsers}, Referral: map[string]any{"registrations": reg, "direct_rebate": direct, "team_rebate": team, "total_rebate": direct + team}, Gifts: map[string]any{"amount": float64(giftQuota) / common.QuotaPerUnit, "quota_orders": len(giftOrders)}}
	common.ApiSuccess(c, report)
}

func ExportBusinessReport(c *gin.Context) { GetBusinessReportCSV(c) }
func GetBusinessReportCSV(c *gin.Context) {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename=business-report.csv")
	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{"date", "revenue"})
	start, end := reportBounds(c)
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		dayEnd := d.AddDate(0, 0, 1).Add(-time.Nanosecond)
		r, _ := moneyBetween(d, dayEnd)
		_ = w.Write([]string{d.Format("2006-01-02"), strconv.FormatInt(int64(r), 10)})
	}
	w.Flush()
}
