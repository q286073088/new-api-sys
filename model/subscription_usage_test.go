package model

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type subscriptionUsageTestUser struct {
	Id       int    `gorm:"primaryKey"`
	Username string `gorm:"unique"`
}

func (subscriptionUsageTestUser) TableName() string { return "users" }

type subscriptionUsageTestPlan struct {
	Id    int    `gorm:"primaryKey"`
	Title string `gorm:"type:varchar(128)"`
}

func (subscriptionUsageTestPlan) TableName() string { return "subscription_plans" }

type subscriptionUsageTestSubscription struct {
	Id              int `gorm:"primaryKey"`
	UserId          int
	PlanId          int
	AmountTotal     int64
	AmountUsed      int64
	AmountUsedTotal int64
	EndTime         int64
	Status          string `gorm:"type:varchar(32)"`
}

func (subscriptionUsageTestSubscription) TableName() string { return "user_subscriptions" }

func setupSubscriptionUsageDatabase(t *testing.T, dialect string) {
	t.Helper()
	var db *gorm.DB
	var databaseType common.DatabaseType
	if dialect == "sqlite" {
		var err error
		db, err = gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "subscription-usage.db")), &gorm.Config{})
		require.NoError(t, err)
		databaseType = common.DatabaseTypeSQLite
	} else {
		dsn := os.Getenv("TEST_" + strings.ToUpper(dialect) + "_DSN")
		if dsn == "" {
			t.Skip("set TEST_" + strings.ToUpper(dialect) + "_DSN to run the real database matrix")
		}
		t.Setenv("SUBSCRIPTION_USAGE_TEST_DSN", dsn)
		var err error
		db, databaseType, err = chooseDB("SUBSCRIPTION_USAGE_TEST_DSN", false)
		require.NoError(t, err)
	}

	tables, err := db.Migrator().GetTables()
	require.NoError(t, err)
	require.Empty(t, tables, "subscription usage tests require an empty disposable database")
	sqlDB, err := db.DB()
	require.NoError(t, err)
	if dialect == "sqlite" {
		sqlDB.SetMaxOpenConns(1)
	}
	previousDB := DB
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	DB = db
	common.SetDatabaseTypes(databaseType, previousLogType)
	t.Cleanup(func() {
		assert.NoError(t, db.Migrator().DropTable(&subscriptionUsageTestSubscription{}, &subscriptionUsageTestPlan{}, &subscriptionUsageTestUser{}))
		assert.NoError(t, sqlDB.Close())
		DB = previousDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
	})

	require.NoError(t, db.AutoMigrate(&subscriptionUsageTestUser{}, &subscriptionUsageTestPlan{}, &subscriptionUsageTestSubscription{}))
	versionQuery := "SELECT version()"
	if dialect == "sqlite" {
		versionQuery = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
	t.Logf("%s: %s", dialect, version)
}

func TestGetAdminSubscriptionUsage(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupSubscriptionUsageDatabase(t, dialect)
			now := common.GetTimestamp()
			future := now + 3600
			require.NoError(t, DB.Create(&[]subscriptionUsageTestUser{
				{Id: 1, Username: "alice"},
				{Id: 2, Username: "bob"},
				{Id: 3, Username: "carol"},
			}).Error)
			require.NoError(t, DB.Create(&[]subscriptionUsageTestPlan{
				{Id: 1, Title: "Limited"},
				{Id: 2, Title: "Unlimited"},
			}).Error)
			require.NoError(t, DB.Create(&[]subscriptionUsageTestSubscription{
				{Id: 1, UserId: 1, PlanId: 1, AmountTotal: 100, AmountUsed: 30, AmountUsedTotal: 130, EndTime: future, Status: "active"},
				{Id: 2, UserId: 1, PlanId: 1, AmountTotal: 50, AmountUsed: 60, AmountUsedTotal: 160, EndTime: future, Status: "active"},
				{Id: 3, UserId: 2, PlanId: 2, AmountTotal: 0, AmountUsed: 7, AmountUsedTotal: 27, EndTime: future, Status: "active"},
				{Id: 4, UserId: 3, PlanId: 1, AmountTotal: 40, AmountUsed: 5, AmountUsedTotal: 45, EndTime: future, Status: "active"},
				{Id: 5, UserId: 2, PlanId: 1, AmountTotal: 200, AmountUsed: 99, AmountUsedTotal: 199, EndTime: future, Status: "expired"},
				{Id: 6, UserId: 1, PlanId: 2, AmountTotal: 100, AmountUsed: 99, AmountUsedTotal: 199, EndTime: future, Status: "cancelled"},
				{Id: 7, UserId: 3, PlanId: 2, AmountTotal: 100, AmountUsed: 88, AmountUsedTotal: 188, EndTime: now - 1, Status: "active"},
			}).Error)

			all, err := GetAdminSubscriptionUsage(AdminSubscriptionUsageFilter{Page: 1, PageSize: 20})
			require.NoError(t, err)
			assert.Equal(t, SubscriptionUsageTotals{
				SubscriptionCount:          7,
				UserCount:                  3,
				AmountUsed:                 388,
				TotalAmountUsed:            948,
				LimitedAmountTotal:         190,
				LimitedAmountUsed:          95,
				LimitedAmountRemaining:     105,
				UnlimitedSubscriptionCount: 1,
			}, all.Summary)
			require.Len(t, all.Plans, 2)
			assert.Equal(t, SubscriptionPlanUsage{
				PlanId: 1, Title: "Limited",
				SubscriptionUsageTotals: SubscriptionUsageTotals{
					SubscriptionCount: 4, UserCount: 3, AmountUsed: 194, TotalAmountUsed: 534,
					LimitedAmountTotal: 190, LimitedAmountUsed: 95, LimitedAmountRemaining: 105,
				},
			}, all.Plans[0])
			assert.Equal(t, int64(1), all.Plans[1].UnlimitedSubscriptionCount)
			assert.Equal(t, int64(194), all.Plans[1].AmountUsed)
			assert.Equal(t, int64(414), all.Plans[1].TotalAmountUsed)
			require.Len(t, all.Users, 3)
			assert.Equal(t, "alice", all.Users[0].Username)
			assert.Equal(t, int64(3), all.Users[0].SubscriptionCount)
			assert.Equal(t, int64(189), all.Users[0].AmountUsed)
			assert.Equal(t, int64(489), all.Users[0].TotalAmountUsed)
			assert.Equal(t, int64(70), all.Users[0].LimitedAmountRemaining)
			assert.Equal(t, "carol", all.Users[1].Username)
			assert.Equal(t, int64(2), all.Users[1].SubscriptionCount)
			assert.Equal(t, int64(93), all.Users[1].AmountUsed)
			assert.Equal(t, int64(233), all.Users[1].TotalAmountUsed)
			assert.Equal(t, int64(35), all.Users[1].LimitedAmountRemaining)
			assert.Equal(t, "bob", all.Users[2].Username)
			assert.Equal(t, int64(2), all.Users[2].SubscriptionCount)
			assert.Equal(t, int64(106), all.Users[2].AmountUsed)
			assert.Equal(t, int64(226), all.Users[2].TotalAmountUsed)
			assert.Equal(t, int64(1), all.Users[2].UnlimitedSubscriptionCount)

			byName, err := GetAdminSubscriptionUsage(AdminSubscriptionUsageFilter{Search: "ali", Page: 1, PageSize: 20})
			require.NoError(t, err)
			require.Len(t, byName.Users, 1)
			assert.Equal(t, "alice", byName.Users[0].Username)

			byId, err := GetAdminSubscriptionUsage(AdminSubscriptionUsageFilter{Search: "2", Page: 1, PageSize: 20})
			require.NoError(t, err)
			require.Len(t, byId.Users, 1)
			assert.Equal(t, 2, byId.Users[0].UserId)

			filteredPage, err := GetAdminSubscriptionUsage(AdminSubscriptionUsageFilter{PlanId: 1, Page: 1, PageSize: 1})
			require.NoError(t, err)
			assert.Equal(t, int64(3), filteredPage.TotalUsers)
			require.Len(t, filteredPage.Users, 1)
			assert.Equal(t, "alice", filteredPage.Users[0].Username)
			assert.Equal(t, int64(7), filteredPage.Summary.SubscriptionCount, "user filters must not affect global totals")
			assert.Len(t, filteredPage.Plans, 2, "user filters must not affect plan totals")

			secondPage, err := GetAdminSubscriptionUsage(AdminSubscriptionUsageFilter{PlanId: 1, Page: 2, PageSize: 1})
			require.NoError(t, err)
			require.Len(t, secondPage.Users, 1)
			assert.Equal(t, "bob", secondPage.Users[0].Username)

			thirdPage, err := GetAdminSubscriptionUsage(AdminSubscriptionUsageFilter{PlanId: 1, Page: 3, PageSize: 1})
			require.NoError(t, err)
			require.Len(t, thirdPage.Users, 1)
			assert.Equal(t, "carol", thirdPage.Users[0].Username)

			empty, err := GetAdminSubscriptionUsage(AdminSubscriptionUsageFilter{Search: "nobody", Page: 1, PageSize: 20})
			require.NoError(t, err)
			assert.Empty(t, empty.Users)
			assert.Zero(t, empty.TotalUsers)
			assert.Equal(t, int64(7), empty.Summary.SubscriptionCount)
			assert.NotEmpty(t, empty.Plans)

			invalidPlan, err := GetAdminSubscriptionUsage(AdminSubscriptionUsageFilter{PlanId: 99, Page: 1, PageSize: 20})
			require.NoError(t, err)
			assert.Empty(t, invalidPlan.Users)
			assert.Zero(t, invalidPlan.TotalUsers)
			assert.Equal(t, 1, invalidPlan.Page)
		})
	}
}
