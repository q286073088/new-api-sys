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

func TestBusinessReportRegistrationAndWeeklyUserCounts(t *testing.T) {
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
	weekEnd := dayStart.AddDate(0, 0, 1).Add(-time.Nanosecond)
	start, end := weekStart.Unix(), weekEnd.Unix()

	var registeredBefore, referralsBefore, oldReferralBefore, newRegistrationsBefore, paidUsersBefore int64
	require.NoError(t, db.Model(&model.User{}).Count(&registeredBefore).Error)
	require.NoError(t, db.Unscoped().Model(&model.User{}).Where("inviter_id > 0 AND created_at >= ? AND created_at <= ?", start, end).Count(&referralsBefore).Error)
	require.NoError(t, db.Unscoped().Model(&model.User{}).Where("created_at >= ? AND created_at <= ?", start, end).Count(&newRegistrationsBefore).Error)
	oldReferralDay := weekStart.AddDate(0, 0, -10)
	oldReferralDayEnd := oldReferralDay.AddDate(0, 0, 1).Add(-time.Nanosecond)
	require.NoError(t, db.Unscoped().Model(&model.User{}).Where("inviter_id > 0 AND created_at >= ? AND created_at <= ?", oldReferralDay.Unix(), oldReferralDayEnd.Unix()).Count(&oldReferralBefore).Error)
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
	inviter := createUser("report-inviter-"+common.GetRandomString(8), weekStart.AddDate(0, 0, -30).Unix(), 0)
	newUnreferred := createUser("report-new-"+common.GetRandomString(8), today.Unix(), 0)
	deletedInvitee := createUser("report-deleted-"+common.GetRandomString(8), today.Unix(), inviter.Id)
	newInvitee := createUser("report-invite-"+common.GetRandomString(8), today.Unix(), inviter.Id)
	_ = createUser("report-old-invite-"+common.GetRandomString(8), oldReferralDay.Unix(), inviter.Id)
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

	type reportResponse struct {
		Success bool `json:"success"`
		Data    struct {
			Overview struct {
				RegisteredUsers int64 `json:"registered_users"`
			} `json:"overview"`
			Periods struct {
				NewPaidUsers       int64 `json:"week_new_paid_users"`
				NewRegisteredUsers int64 `json:"week_registered_users"`
			} `json:"periods"`
			Referral struct {
				Registrations int64 `json:"registrations"`
			} `json:"referral"`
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
	oldRangeResponse := runReport(oldReferralDay, oldReferralDay)
	assert.Equal(t, registeredBefore+4, response.Data.Overview.RegisteredUsers, "registered user total excludes soft-deleted accounts")
	assert.Equal(t, response.Data.Overview.RegisteredUsers, oldRangeResponse.Data.Overview.RegisteredUsers, "registered user total is independent of report date range")
	assert.Equal(t, referralsBefore+2, response.Data.Referral.Registrations, "selected-range referral registrations include registrations in the selected period")
	assert.Equal(t, oldReferralBefore+1, oldRangeResponse.Data.Referral.Registrations, "referral registrations change with the selected date range")
	assert.Equal(t, paidUsersBefore+2, response.Data.Periods.NewPaidUsers, "weekly paid users count distinct paying users and excludes gifts and pending top-ups")
	assert.Equal(t, newRegistrationsBefore+3, response.Data.Periods.NewRegisteredUsers, "weekly registrations include accounts created in the selected week")
}
