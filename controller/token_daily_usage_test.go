package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The disposable loopback database exercises the real aggregate SQL and the
// existing UserAuth boundary. No API key material is exposed by this endpoint.
func TestTokenDailyUsageMySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not configured")
	}
	db, _ := newAuditTestDatabase(t, "mysql", dsn)
	var database, version string
	require.NoError(t, db.Raw("SELECT DATABASE()").Scan(&database).Error)
	require.True(t, strings.HasPrefix(database, "newapi_audit_"))
	require.NoError(t, db.Raw("SELECT VERSION()").Scan(&version).Error)
	t.Logf("MySQL version: %s", version)
	t.Cleanup(func() { require.NoError(t, db.Exec("DROP DATABASE "+database).Error) })
	require.NoError(t, db.AutoMigrate(&model.QuotaData{}, &model.Token{}, &model.User{}, &model.UserSession{}, &model.Log{}, &model.AuditLog{}, &model.CasbinRule{}, &model.AuthzRole{}, &model.AuthzUserRole{}, &model.AuthzState{}))
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis, previousMaster := common.RedisEnabled, common.IsMasterNode
	previousExport, previousConsume, previousInterval := common.DataExportEnabled, common.LogConsumeEnabled, common.DataExportInterval
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeMySQL, common.DatabaseTypeMySQL)
	common.RedisEnabled, common.IsMasterNode = false, true
	common.DataExportEnabled, common.LogConsumeEnabled, common.DataExportInterval = true, true, 5
	require.NoError(t, authz.Init(db))
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMain, previousLog)
		common.RedisEnabled, common.IsMasterNode = previousRedis, previousMaster
		common.DataExportEnabled, common.LogConsumeEnabled, common.DataExportInterval = previousExport, previousConsume, previousInterval
	})
	pat := "daily-usage-personal-token"
	user := model.User{Username: "daily-owner", Password: "placeholder", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", AccessToken: &pat, AuthVersion: 1, AffCode: "daily-owner"}
	require.NoError(t, db.Create(&user).Error)
	for _, token := range []model.Token{
		{Id: 11, UserId: user.Id, Key: "employee-a-secret", Name: "Employee"},
		{Id: 12, UserId: user.Id, Key: "employee-b-secret", Name: "Employee"},
		{Id: 13, UserId: user.Id, Key: "deleted-secret", Name: "Former employee"},
		{Id: 14, UserId: user.Id, Key: "idle-secret", Name: "Idle"},
		{Id: 21, UserId: user.Id + 1, Key: "foreign-secret", Name: "Foreign employee"},
	} {
		require.NoError(t, db.Create(&token).Error)
	}
	require.NoError(t, db.Delete(&model.Token{}, 13).Error)
	midnight := time.Date(2026, 10, 19, 16, 0, 0, 0, time.UTC).Unix() // October 20 00:00 Shanghai.
	for _, row := range []model.QuotaData{
		{UserID: user.Id, TokenID: 11, CreatedAt: midnight, ModelName: "a", Count: 2, TokenUsed: 100, Quota: 10},
		{UserID: user.Id, TokenID: 11, CreatedAt: midnight, ModelName: "b", ChannelID: 2, Count: 3, TokenUsed: 200, Quota: 20},
		{UserID: user.Id, TokenID: 11, CreatedAt: midnight + 3600, Count: 1, TokenUsed: 50, Quota: 5},
		{UserID: user.Id, TokenID: 11, CreatedAt: midnight - 3600, Count: 4, TokenUsed: 80, Quota: 15},
		{UserID: user.Id, TokenID: 12, CreatedAt: midnight, Count: 1, TokenUsed: 0, Quota: 0},
		{UserID: user.Id, TokenID: 13, CreatedAt: midnight, Count: 2, TokenUsed: 500, Quota: 50},
		{UserID: user.Id + 1, TokenID: 21, CreatedAt: midnight, Count: 9, TokenUsed: 999, Quota: 999},
		{UserID: user.Id, TokenID: 0, CreatedAt: midnight, Count: 100, Quota: 100},
		{UserID: user.Id, TokenID: 11, CreatedAt: midnight + 86400, Count: 9, Quota: 999},
	} {
		require.NoError(t, db.Create(&row).Error)
	}
	router := gin.New()
	router.GET("/api/data/token/daily-usage", middleware.UserAuth(), middleware.DisableCache(), GetTokenDailyUsage)
	base := fmt.Sprintf("/api/data/token/daily-usage?start_timestamp=%d&end_timestamp=%d", midnight-86400, midnight+86400-1)
	expected := []model.TokenDailyUsage{
		{Date: "2026-10-20", TokenID: 13, TokenName: "", Count: 2, TokenUsed: 500, Quota: 50},
		{Date: "2026-10-20", TokenID: 11, TokenName: "Employee", Count: 6, TokenUsed: 350, Quota: 35},
		{Date: "2026-10-20", TokenID: 12, TokenName: "Employee", Count: 1, TokenUsed: 0, Quota: 0},
		{Date: "2026-10-19", TokenID: 11, TokenName: "Employee", Count: 4, TokenUsed: 80, Quota: 15},
	}
	t.Run("daily aggregation and owner scope for users and admins", func(t *testing.T) {
		for _, role := range []int{common.RoleCommonUser, common.RoleAdminUser, common.RoleRootUser} {
			require.NoError(t, db.Model(&model.User{}).Where("id = ?", user.Id).Update("role", role).Error)
			response := auditRequest(router, http.MethodGet, base+"&user_id=999&username=foreign", pat)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var payload struct {
				Success           bool
				Data              []model.TokenDailyUsage
				CollectionEnabled bool `json:"collection_enabled"`
				UpdateInterval    int  `json:"update_interval_minutes"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
			require.True(t, payload.Success)
			assert.Equal(t, expected, payload.Data)
			assert.True(t, payload.CollectionEnabled)
			assert.Equal(t, 5, payload.UpdateInterval)
			assert.Equal(t, "no-store", response.Header().Get("Cache-Control"))
			for _, secret := range []string{pat, "employee-a-secret", "foreign-secret", "Former employee", "username", "user_id"} {
				assert.NotContains(t, response.Body.String(), secret)
			}
		}
	})
	t.Run("multi key filtering retains deleted keys and deduplicates IDs", func(t *testing.T) {
		response := auditRequest(router, http.MethodGet, base+"&token_ids=12,13,12,21", pat)
		require.Equal(t, http.StatusOK, response.Code)
		var payload struct{ Data []model.TokenDailyUsage }
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
		assert.Equal(t, []model.TokenDailyUsage{expected[0], expected[2]}, payload.Data)
	})
	t.Run("no usage and foreign keys return an empty array", func(t *testing.T) {
		for _, ids := range []string{"14", "21", "999999"} {
			response := auditRequest(router, http.MethodGet, base+"&token_ids="+ids, pat)
			require.Equal(t, http.StatusOK, response.Code)
			assert.Contains(t, response.Body.String(), `"data":[]`)
		}
	})
	t.Run("disabled collection preserves existing data", func(t *testing.T) {
		defer func() { common.DataExportEnabled, common.LogConsumeEnabled = true, true }()
		for _, settings := range [][2]bool{{false, true}, {true, false}, {false, false}} {
			common.DataExportEnabled, common.LogConsumeEnabled = settings[0], settings[1]
			response := auditRequest(router, http.MethodGet, base, pat)
			require.Equal(t, http.StatusOK, response.Code)
			var payload struct {
				Data    []model.TokenDailyUsage
				Enabled bool `json:"collection_enabled"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
			assert.Equal(t, expected, payload.Data)
			assert.False(t, payload.Enabled)
		}
	})
	t.Run("reject invalid dates and key lists", func(t *testing.T) {
		paths := []string{
			"?start_timestamp=bad&end_timestamp=1", "?end_timestamp=1",
			"?start_timestamp=0&end_timestamp=1", "?start_timestamp=2&end_timestamp=1",
			fmt.Sprintf("?start_timestamp=%d&end_timestamp=%d", midnight, midnight+31*86400),
		}
		for _, ids := range []string{"0", "-1", "bad", "11,,12", "9223372036854775808"} {
			paths = append(paths, strings.TrimPrefix(base, "/api/data/token/daily-usage")+"&token_ids="+ids)
		}
		ids := make([]string, 501)
		for i := range ids {
			ids[i] = fmt.Sprint(i + 1)
		}
		paths = append(paths, strings.TrimPrefix(base, "/api/data/token/daily-usage")+"&token_ids="+strings.Join(ids, ","))
		for _, query := range paths {
			response := auditRequest(router, http.MethodGet, "/api/data/token/daily-usage"+query, pat)
			assert.Equal(t, http.StatusBadRequest, response.Code, query)
			assert.NotContains(t, response.Body.String(), `"data":`)
		}
		response := auditRequest(router, http.MethodGet, fmt.Sprintf("/api/data/token/daily-usage?start_timestamp=%d&end_timestamp=%d", midnight-30*86400, midnight+86400-1), pat)
		assert.Equal(t, http.StatusOK, response.Code, "31 complete days are allowed")
	})
	t.Run("unauthenticated requests cannot read totals", func(t *testing.T) {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, base, nil))
		assert.Equal(t, http.StatusUnauthorized, response.Code)
		assert.NotContains(t, response.Body.String(), "token_used")
	})
	t.Run("cancelled database work fails without partial totals", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		rows, err := model.GetTokenDailyUsage(ctx, user.Id, midnight-86400, midnight+86400-1, nil)
		assert.ErrorIs(t, err, context.Canceled)
		assert.Nil(t, rows)
	})
}
