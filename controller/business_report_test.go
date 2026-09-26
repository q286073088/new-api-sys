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
	today := time.Now().In(loc)
	dayStart := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	weekStart := dayStart.AddDate(0, 0, -(int(dayStart.Weekday())+6)%7)
	oldRangeDay := weekStart.AddDate(0, 0, -10)
	start, end := weekStart.Unix(), dayStart.AddDate(0, 0, 1).Add(-time.Nanosecond).Unix()

	var registeredBefore, referralsBefore, newRegistrationsBefore, paidUsersBefore int64
	require.NoError(t, db.Model(&model.User{}).Count(&registeredBefore).Error)
	require.NoError(t, db.Model(&model.User{}).Where("inviter_id > 0").Count(&referralsBefore).Error)
	require.NoError(t, db.Model(&model.User{}).Where("created_at >= ? AND created_at <= ?", start, end).Count(&newRegistrationsBefore).Error)
	require.NoError(t, db.Model(&model.TopUp{}).Where("status = ? AND (is_gift = ? OR is_gift IS NULL) AND money > 0 AND complete_time >= ? AND complete_time <= ?", common.TopUpStatusSuccess, false, start, end).Distinct("user_id").Count(&paidUsersBefore).Error)

	createUser := func(name string, createdAt int64, inviterID int) model.User {
		t.Helper()
		user := model.User{
			Username: name, Password: "test-password", DisplayName: name,
			AffCode: name, Role: common.RoleCommonUser, Status: common.UserStatusEnabled,
			Group: "default", CreatedAt: createdAt, InviterId: inviterID,
		}
		require.NoError(t, db.Create(&user).Error)
		return user
	}
	inviter := createUser("report-inviter-"+common.GetRandomString(8), oldRangeDay.AddDate(0, 0, -30).Unix(), 0)
	newUnreferred := createUser("report-new-"+common.GetRandomString(8), today.Unix(), 0)
	deletedInvitee := createUser("report-deleted-"+common.GetRandomString(8), today.Unix(), inviter.Id)
	newInvitee := createUser("report-invite-"+common.GetRandomString(8), today.Unix(), inviter.Id)
	require.NoError(t, db.Delete(&deletedInvitee).Error)

	for _, topUp := range []model.TopUp{
		{UserId: inviter.Id, Money: 10, Status: common.TopUpStatusSuccess, CompleteTime: today.Unix()},
		{UserId: inviter.Id, Money: 20, Status: common.TopUpStatusSuccess, CompleteTime: today.Unix()},
		{UserId: newUnreferred.Id, Money: 5, Status: common.TopUpStatusSuccess, CompleteTime: today.Unix()},
		{UserId: newInvitee.Id, Money: 100, Status: common.TopUpStatusSuccess, CompleteTime: today.Unix(), IsGift: true},
		{UserId: newInvitee.Id, Money: 100, Status: "pending", CompleteTime: today.Unix()},
	} {
		topUp.TradeNo = common.GetRandomString(32)
		require.NoError(t, db.Create(&topUp).Error)
	}
	require.NoError(t, db.Create(&model.ReferralReward{
		UserID: inviter.Id, InviteeID: newInvitee.Id, DirectInviteeID: newInvitee.Id,
		Level: 1, Quota: int(common.QuotaPerUnit), Status: model.ReferralRewardSettled,
		CreatedAt: today.Unix(),
	}).Error)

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
				Today              float64 `json:"today"`
				Week               float64 `json:"week"`
				Month              float64 `json:"month"`
				Total              float64 `json:"total"`
				NewPaidUsers       int64   `json:"week_new_paid_users"`
				NewRegisteredUsers int64   `json:"week_registered_users"`
			} `json:"periods"`
			Trend []struct {
				Date    string  `json:"date"`
				Revenue float64 `json:"revenue"`
			} `json:"trend"`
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

	response := runReport(weekStart, dayStart)
	oldRangeResponse := runReport(oldRangeDay, oldRangeDay)
	assert.Equal(t, registeredBefore+3, response.Data.Overview.RegisteredUsers, "registered user total excludes soft-deleted accounts")
	assert.Equal(t, referralsBefore+1, response.Data.Referral.Registrations, "global referral registrations exclude soft-deleted invitees")
	assert.Equal(t, paidUsersBefore+2, response.Data.Periods.NewPaidUsers, "weekly paid users count distinct paying users and excludes gifts and pending top-ups")
	assert.Equal(t, newRegistrationsBefore+2, response.Data.Periods.NewRegisteredUsers, "weekly registrations exclude soft-deleted accounts")
	assert.Equal(t, response.Data.Overview, oldRangeResponse.Data.Overview, "overview fields are independent of the revenue trend range")
	assert.Equal(t, response.Data.Periods, oldRangeResponse.Data.Periods, "revenue period fields are independent of the revenue trend range")
	assert.Equal(t, response.Data.PaymentQuality, oldRangeResponse.Data.PaymentQuality, "payment quality fields are independent of the revenue trend range")
	assert.Equal(t, response.Data.Referral, oldRangeResponse.Data.Referral, "referral fields are independent of the revenue trend range")
	assert.Equal(t, response.Data.Gifts, oldRangeResponse.Data.Gifts, "gift fields are independent of the revenue trend range")
	assert.NotEqual(t, response.Data.Trend, oldRangeResponse.Data.Trend, "only the revenue trend changes with the selected range")
}
