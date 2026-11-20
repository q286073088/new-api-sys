package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBusinessReportGlobalFieldsAndWeeklyUserCounts(t *testing.T) {
	dialect := common.DatabaseTypeSQLite
	var driver gorm.Dialector = sqlite.Open(":memory:")
	switch os.Getenv("BUSINESS_REPORT_DB_DIALECT") {
	case "mysql":
		dialect = common.DatabaseTypeMySQL
		driver = mysql.Open(os.Getenv("BUSINESS_REPORT_DB_DSN"))
	case "postgres":
		dialect = common.DatabaseTypePostgreSQL
		driver = postgres.Open(os.Getenv("BUSINESS_REPORT_DB_DSN"))
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	if dialect == common.DatabaseTypeSQLite {
		sqlDB.SetMaxOpenConns(1)
	}
	previousDB := model.DB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	model.DB = db
	common.SetDatabaseTypes(dialect, dialect)
	t.Cleanup(func() {
		model.DB = previousDB
		common.SetDatabaseTypes(previousMain, previousLog)
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.TopUp{}, &model.ReferralReward{}))

	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	// A fixed Wednesday keeps week and month boundaries deterministic.
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, loc)
	previousNow := businessReportNow
	businessReportNow = func() time.Time { return now }
	t.Cleanup(func() { businessReportNow = previousNow })
	weekStart := time.Date(2026, 9, 21, 0, 0, 0, 0, loc)
	oldRangeDay := weekStart.AddDate(0, 0, -10)
	lastWeekDay := weekStart.AddDate(0, 0, -3)

	type weeklyTrendPoint struct {
		WeekStart       string  `json:"week_start"`
		RegisteredUsers int64   `json:"registered_users"`
		Revenue         float64 `json:"revenue"`
		Orders          int64   `json:"orders"`
		PaidUsers       int64   `json:"paid_users"`
		Arppu           float64 `json:"arppu"`
	}
	type reportResponse struct {
		Success bool `json:"success"`
		Data    struct {
			Overview struct {
				RegisteredUsers int64   `json:"registered_users"`
				PaidUsers       int64   `json:"paid_users"`
				PaidConversion  float64 `json:"paid_conversion"`
				Revenue         float64 `json:"revenue"`
			} `json:"overview"`
			Periods struct {
				Today           float64 `json:"today"`
				Week            float64 `json:"week"`
				Month           float64 `json:"month"`
				Total           float64 `json:"total"`
				PaidUsers       int64   `json:"week_paid_users"`
				RegisteredUsers int64   `json:"week_registered_users"`
			} `json:"periods"`
			Trend []struct {
				Date    string  `json:"date"`
				Revenue float64 `json:"revenue"`
			} `json:"trend"`
			WeeklyTrend    []weeklyTrendPoint `json:"weekly_trend"`
			PaymentQuality struct {
				Arppu     float64 `json:"arppu"`
				Arpu      float64 `json:"arpu"`
				PaidUsers int64   `json:"paid_users"`
			} `json:"payment_quality"`
			Referral struct {
				Registrations int64   `json:"registrations"`
				DirectRebate  float64 `json:"direct_rebate"`
				TeamRebate    float64 `json:"team_rebate"`
				TotalRebate   float64 `json:"total_rebate"`
			} `json:"referral"`
			Gifts struct {
				Amount      float64 `json:"amount"`
				QuotaOrders int64   `json:"quota_orders"`
			} `json:"gifts"`
		} `json:"data"`
	}
	runReport := func(rangeStart, rangeEnd time.Time) reportResponse {
		t.Helper()
		query := fmt.Sprintf("/api/dashboard/business-report?start=%s&end=%s", rangeStart.Format("2006-01-02"), rangeEnd.Format("2006-01-02"))
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodGet, query, nil)
		GetBusinessReport(c)
		require.Equal(t, http.StatusOK, recorder.Code)
		var response reportResponse
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		require.True(t, response.Success)
		return response
	}
	// MySQL/PostgreSQL runs may reuse a database, so assert report deltas.
	before := runReport(weekStart, now).Data

	createUser := func(name string, createdAt int64, inviterID, status int) model.User {
		t.Helper()
		user := model.User{
			Username: name, Password: "test-password", DisplayName: name,
			AffCode: name, Role: common.RoleCommonUser, Status: status,
			Group: "default", CreatedAt: createdAt, InviterId: inviterID,
		}
		require.NoError(t, db.Create(&user).Error)
		return user
	}
	today := now.Unix()
	inviter := createUser("report-inviter-"+common.GetRandomString(8), oldRangeDay.AddDate(0, 0, -30).Unix(), 0, common.UserStatusEnabled)
	newUnreferred := createUser("report-new-"+common.GetRandomString(8), today, 0, common.UserStatusEnabled)
	deletedInvitee := createUser("report-deleted-"+common.GetRandomString(8), today, inviter.Id, common.UserStatusEnabled)
	newInvitee := createUser("report-invite-"+common.GetRandomString(8), today, inviter.Id, common.UserStatusEnabled)
	lastWeekPayer := createUser("report-last-week-"+common.GetRandomString(8), lastWeekDay.Unix(), 0, common.UserStatusEnabled)
	lastWeekDeleted := createUser("report-last-deleted-"+common.GetRandomString(8), lastWeekDay.Unix(), 0, common.UserStatusEnabled)
	currentWeekDisabled := createUser("report-current-disabled-"+common.GetRandomString(8), today, inviter.Id, common.UserStatusDisabled)
	lastWeekDisabled := createUser("report-last-disabled-"+common.GetRandomString(8), lastWeekDay.Unix(), inviter.Id, common.UserStatusDisabled)
	for _, topUp := range []model.TopUp{
		{UserId: inviter.Id, Money: 15, Status: common.TopUpStatusSuccess, CompleteTime: oldRangeDay.Unix()},
		{UserId: inviter.Id, Money: 10, Status: common.TopUpStatusSuccess, CompleteTime: today},
		{UserId: inviter.Id, Money: 20, Status: common.TopUpStatusSuccess, CompleteTime: today},
		{UserId: newUnreferred.Id, Money: 5, Status: common.TopUpStatusSuccess, CompleteTime: today},
		{UserId: deletedInvitee.Id, Money: 7, Status: common.TopUpStatusSuccess, CompleteTime: today},
		{UserId: newInvitee.Id, Amount: int64(2 * common.QuotaPerUnit), PaymentMethod: model.PaymentMethodAdmin, PaymentProvider: model.PaymentProviderAdmin, Status: common.TopUpStatusSuccess, CompleteTime: today, IsGift: true},
		{UserId: newInvitee.Id, Money: 100, Status: "pending", CompleteTime: today},
		{UserId: currentWeekDisabled.Id, Money: 40, Status: common.TopUpStatusSuccess, CompleteTime: today},
		{UserId: lastWeekPayer.Id, Money: 8, Status: common.TopUpStatusSuccess, CompleteTime: lastWeekDay.Unix()},
		{UserId: lastWeekPayer.Id, Money: 3, Status: common.TopUpStatusSuccess, CompleteTime: lastWeekDay.Unix()},
		{UserId: lastWeekDeleted.Id, Money: 6, Status: common.TopUpStatusSuccess, CompleteTime: lastWeekDay.Unix()},
		{UserId: lastWeekDisabled.Id, Money: 50, Status: common.TopUpStatusSuccess, CompleteTime: lastWeekDay.Unix()},
		// The last second of Sunday belongs to last week, not the current week.
		{UserId: inviter.Id, Money: 4, Status: common.TopUpStatusSuccess, CompleteTime: weekStart.Unix() - 1},
	} {
		topUp.TradeNo = common.GetRandomString(32)
		require.NoError(t, db.Create(&topUp).Error)
	}
	require.NoError(t, db.Delete(&deletedInvitee).Error)
	require.NoError(t, db.Delete(&lastWeekDeleted).Error)
	require.NoError(t, db.Create(&model.ReferralReward{
		UserID: inviter.Id, InviteeID: newInvitee.Id, DirectInviteeID: newInvitee.Id,
		Level: 1, Quota: int(common.QuotaPerUnit), Status: model.ReferralRewardSettled,
		CreatedAt: today,
	}).Error)

	response := runReport(weekStart, now)
	oldRangeResponse := runReport(oldRangeDay, oldRangeDay)
	after := response.Data
	assert.Equal(t, before.Overview.RegisteredUsers+4, after.Overview.RegisteredUsers, "registered user total excludes disabled and soft-deleted accounts")
	assert.Equal(t, before.Overview.PaidUsers+3, after.Overview.PaidUsers, "paid users exclude disabled and soft-deleted accounts, gifts and pending top-ups")
	assert.InDelta(t, before.Overview.Revenue+168, after.Overview.Revenue, 1e-9, "cumulative revenue keeps disabled and deleted accounts' payments")
	assert.InDelta(t, float64(after.Overview.PaidUsers)*100/float64(after.Overview.RegisteredUsers), after.Overview.PaidConversion, 1e-9)
	activeRevenue := before.PaymentQuality.Arppu*float64(before.PaymentQuality.PaidUsers) + 65
	assert.InDelta(t, activeRevenue/float64(after.PaymentQuality.PaidUsers), after.PaymentQuality.Arppu, 1e-6, "ARPPU uses active payers' revenue only")
	assert.InDelta(t, activeRevenue/float64(after.Overview.RegisteredUsers), after.PaymentQuality.Arpu, 1e-6, "ARPU uses active users' revenue only")
	assert.Equal(t, before.Referral.Registrations+1, after.Referral.Registrations, "global referral registrations exclude disabled and soft-deleted invitees")
	assert.Equal(t, before.Periods.PaidUsers+2, after.Periods.PaidUsers, "weekly paid users include returning payers once and exclude deleted accounts")
	assert.Equal(t, before.Periods.RegisteredUsers+2, after.Periods.RegisteredUsers, "weekly registrations exclude soft-deleted accounts")
	assert.InDelta(t, before.Gifts.Amount+2, after.Gifts.Amount, 1e-9, "gift amount is the credited gift quota, not the empty Money field")
	assert.Equal(t, before.Gifts.QuotaOrders+1, after.Gifts.QuotaOrders)
	assert.Equal(t, response.Data.Overview, oldRangeResponse.Data.Overview, "overview fields are independent of the revenue trend range")
	assert.Equal(t, response.Data.Periods, oldRangeResponse.Data.Periods, "revenue period fields are independent of the revenue trend range")
	assert.Equal(t, response.Data.PaymentQuality, oldRangeResponse.Data.PaymentQuality, "payment quality fields are independent of the revenue trend range")
	assert.Equal(t, response.Data.Referral, oldRangeResponse.Data.Referral, "referral fields are independent of the revenue trend range")
	assert.Equal(t, response.Data.WeeklyTrend, oldRangeResponse.Data.WeeklyTrend, "weekly trend is independent of the revenue trend range")
	assert.Equal(t, response.Data.Gifts, oldRangeResponse.Data.Gifts, "gift fields are independent of the revenue trend range")
	assert.NotEqual(t, response.Data.Trend, oldRangeResponse.Data.Trend, "only the revenue trend changes with the selected range")

	require.Len(t, after.WeeklyTrend, businessReportTrendWeeks)
	require.Len(t, before.WeeklyTrend, businessReportTrendWeeks)
	currentBefore, currentAfter := before.WeeklyTrend[businessReportTrendWeeks-1], after.WeeklyTrend[businessReportTrendWeeks-1]
	lastBefore, lastAfter := before.WeeklyTrend[businessReportTrendWeeks-2], after.WeeklyTrend[businessReportTrendWeeks-2]
	assert.Equal(t, "2026-09-21", currentAfter.WeekStart, "the last bucket is the current Monday-based week")
	assert.Equal(t, "2026-09-14", lastAfter.WeekStart)
	assert.Equal(t, "2026-07-06", after.WeeklyTrend[0].WeekStart, "buckets run oldest to newest")

	assert.Equal(t, currentBefore.RegisteredUsers+2, currentAfter.RegisteredUsers, "weekly registrations exclude disabled and soft-deleted accounts")
	assert.InDelta(t, currentBefore.Revenue+82, currentAfter.Revenue, 1e-9, "weekly revenue keeps disabled and deleted accounts' payments and excludes gifts and pending orders")
	assert.Equal(t, currentBefore.Orders+5, currentAfter.Orders, "weekly orders count successful non-gift top-ups")
	assert.Equal(t, currentBefore.PaidUsers+2, currentAfter.PaidUsers, "weekly payers count each enabled account once")
	currentActiveRevenue := currentBefore.Arppu*float64(currentBefore.PaidUsers) + 35
	assert.InDelta(t, currentActiveRevenue/float64(currentAfter.PaidUsers), currentAfter.Arppu, 1e-6, "weekly ARPPU uses active payers' revenue")

	assert.Equal(t, lastBefore.RegisteredUsers+1, lastAfter.RegisteredUsers, "weekly registrations exclude disabled and soft-deleted accounts")
	assert.InDelta(t, lastBefore.Revenue+71, lastAfter.Revenue, 1e-9, "weekly revenue keeps disabled/deleted payments and the Sunday boundary payment")
	assert.Equal(t, lastBefore.Orders+5, lastAfter.Orders)
	assert.Equal(t, lastBefore.PaidUsers+2, lastAfter.PaidUsers, "weekly payers count each enabled account once")
	lastActiveRevenue := lastBefore.Arppu*float64(lastBefore.PaidUsers) + 15
	assert.InDelta(t, lastActiveRevenue/float64(lastAfter.PaidUsers), lastAfter.Arppu, 1e-6)

	weekly, err := model.GetWeeklyBusinessReport(weekStart)
	require.NoError(t, err)
	assert.Equal(t, lastAfter.RegisteredUsers, weekly.LastWeek.Registered)
	assert.Equal(t, lastAfter.PaidUsers, weekly.LastWeek.PaidUsers)
	assert.InDelta(t, lastAfter.Revenue, weekly.LastWeek.Revenue.InexactFloat64(), 1e-9)
	assert.GreaterOrEqual(t, weekly.PreviousWeek.Registered, int64(0))
	assert.GreaterOrEqual(t, weekly.PreviousWeek.PaidUsers, int64(0))
}
