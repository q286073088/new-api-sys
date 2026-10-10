package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These cases protect the shared log contract, including provider semantics and
// the independently configured log DB. External DSNs must point to disposable
// loopback instances; newAuditTestDatabase creates a fresh isolated database.
func TestTokenUsageDatabases(t *testing.T) {
	for _, database := range []struct{ kind, env string }{
		{"sqlite", ""}, {"mysql", "TOKEN_TREND_MYSQL_DSN"},
		{"postgres", "TOKEN_TREND_POSTGRES_DSN"}, {"clickhouse", "TOKEN_TREND_CLICKHOUSE_DSN"},
	} {
		t.Run(database.kind, func(t *testing.T) {
			dsn := os.Getenv(database.env)
			if database.env != "" && dsn == "" {
				t.Skip(database.env + " not configured")
			}
			db, _ := newAuditTestDatabase(t, database.kind, dsn)
			if database.kind == "sqlite" {
				connection, err := db.DB()
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, connection.Close()) })
			}
			previous := model.LOG_DB
			model.LOG_DB = db
			t.Cleanup(func() { model.LOG_DB = previous })
			if database.kind == "clickhouse" {
				require.NoError(t, db.Exec(strings.Replace(releasedClickHouseLogSchema, "other String DEFAULT ''", "other String DEFAULT '', hidden_for_user UInt8 DEFAULT 0", 1)).Error)
			} else {
				require.NoError(t, db.AutoMigrate(&model.Log{}))
			}
			versionSQL := "SELECT version()"
			if database.kind == "sqlite" {
				versionSQL = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, db.Raw(versionSQL).Scan(&version).Error)
			t.Logf("%s version %s", database.kind, version)
			cases := []struct {
				name               string
				prompt             int
				other              string
				included           int64
				input, write, read int64
			}{
				{"openai", 1000, `{"cache_tokens":800}`, 1, 200, 0, 800},
				{"claude", 100, `{"usage_semantic":"anthropic","cache_tokens":850,"cache_creation_tokens":50}`, 1, 100, 50, 850},
				{"explicit-total", 999, `{"input_tokens_total":1200,"cache_tokens":700,"cache_write_tokens":100}`, 1, 400, 100, 700},
				{"claude-split", 100, `{"usage_semantic":"anthropic","cache_tokens":600,"cache_creation_tokens":300,"cache_creation_tokens_5m":100,"cache_creation_tokens_1h":200}`, 1, 100, 300, 600},
				{"zero", 0, `{"cache_tokens":0}`, 1, 0, 0, 0},
				{"missing", 100, `{}`, 0, 0, 0, 0},
				{"malformed", 100, `{`, 0, 0, 0, 0},
				{"negative", 100, `{"cache_tokens":-1}`, 0, 0, 0, 0},
				{"inconsistent", 100, `{"cache_tokens":200}`, 0, 0, 0, 0},
				{"overflow", 100, `{"cache_tokens":9223372036854775807}`, 0, 0, 0, 0},
				{"legacy-ambiguous", 100, `{"cache_tokens":50,"cache_creation_tokens_1h":25}`, 0, 0, 0, 0},
				{"estimated", 100, `{"cache_tokens":0,"admin_info":{"usage_billing_path":"billing-usage-openai-estimated"}}`, 0, 0, 0, 0},
			}
			for i, tc := range cases {
				log := model.Log{Id: i + 1, UserId: 1, Username: "alice", Type: model.LogTypeConsume, CreatedAt: 7200, ModelName: tc.name, PromptTokens: tc.prompt, CompletionTokens: 10, Other: tc.other}
				require.NoError(t, db.Create(&log).Error)
				points, err := model.GetTokenUsageTrend(context.Background(), 7200, 14400, 1, "", tc.name)
				require.NoError(t, err, tc.name)
				require.Len(t, points, 3)
				assert.Equal(t, model.TokenUsagePoint{CreatedAt: 7200, Requests: 1, IncludedRequests: tc.included, InputUncachedTokens: tc.input, OutputTokens: tc.included * 10, CacheWriteTokens: tc.write, CacheReadTokens: tc.read, InputTotalTokens: tc.input + tc.write + tc.read}, points[0], tc.name)
				assert.Equal(t, model.TokenUsagePoint{CreatedAt: 10800}, points[1])
				assert.Equal(t, model.TokenUsagePoint{CreatedAt: 14400}, points[2])
			}
			for i, row := range []model.Log{
				{UserId: 2, Username: "bob", Type: model.LogTypeConsume, CreatedAt: 14400},
				{UserId: 1, Username: "alice", Type: model.LogTypeConsume, CreatedAt: 14401},
				{UserId: 1, Username: "alice", Type: model.LogTypeConsume, CreatedAt: 7199},
				{UserId: 1, Username: "alice", Type: model.LogTypeRefund, CreatedAt: 8000},
				{UserId: 1, Username: "alice", Type: model.LogTypeConsume, CreatedAt: 14400, HiddenForUser: true},
			} {
				row.Id, row.ModelName, row.PromptTokens, row.Other = 100+i, "other", 50, `{"cache_tokens":10}`
				require.NoError(t, db.Create(&row).Error)
			}
			points, err := model.GetTokenUsageTrend(context.Background(), 7200, 14400, 0, "bob", "")
			require.NoError(t, err)
			assert.EqualValues(t, 1, points[2].Requests)
			assert.EqualValues(t, 40, points[2].InputUncachedTokens)
			points, err = model.GetTokenUsageTrend(context.Background(), 7200, 14400, 1, "bob", "")
			require.NoError(t, err)
			assert.EqualValues(t, len(cases), points[0].Requests, "user ID takes precedence over a supplied username")
			assert.Zero(t, points[2].Requests)
			_, err = model.GetTokenUsageTrend(context.Background(), 7200, 7201+model.TokenUsageMaxRange, 1, "", "")
			assert.ErrorIs(t, err, model.ErrTokenUsageRange)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, err = model.GetTokenUsageTrend(ctx, 7200, 14400, 1, "", "")
			assert.ErrorIs(t, err, context.Canceled)
		})
	}
}

// Authorization regression scope: OWASP ASVS v5.0.0 8.2.1, 8.2.2,
// 8.2.3 and 8.3.1: function gate, owner scope and aggregate-only response.
// Existing UserAuth validates sessions/PATs; this feature does not replace it.
// References: https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html
// https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html
// https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html
func TestTokenUsageAccess(t *testing.T) {
	user, token := setupAccessTokenAudit(t)
	previous := common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() { common.OptionMap = previous })
	for _, log := range []model.Log{
		{UserId: user.Id, Username: user.Username, CreatedAt: 7200, Type: model.LogTypeConsume, PromptTokens: 100, Other: `{"cache_tokens":80}`},
		{UserId: user.Id + 1, Username: "someone-else", CreatedAt: 7200, Type: model.LogTypeConsume, PromptTokens: 900, Other: `{"cache_tokens":0}`},
	} {
		require.NoError(t, model.LOG_DB.Create(&log).Error)
	}
	router := gin.New()
	router.GET("/api/data/token-usage", middleware.UserAuth(), GetTokenUsageTrend)
	path := "/api/data/token-usage?start_timestamp=7200&end_timestamp=10800&username=someone-else&user_id=999"
	for _, account := range []struct {
		name       string
		role       int
		statistics bool
	}{
		{"personal account", common.RoleCommonUser, false},
		{"staff without statistics permission", common.RoleAdminUser, false},
		{"statistics staff", common.RoleAdminUser, true},
		{"root", common.RoleRootUser, true},
	} {
		require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", user.Id).Update("role", account.role).Error)
		if account.role == common.RoleAdminUser && account.statistics {
			grantControllerRole(t, user.Id, authz.PermissionsMap{"statistics": {"read": true}})
		}
		for _, config := range []string{"", `{}`, `{bad`, `{"console":{"token_usage":"true"}}`, `{"console":{"enabled":false,"token_usage":true}}`, `{"console":{"detail":false,"token_usage":true}}`, `{"console":{"enabled":true,"detail":true,"token_usage":true}}`} {
			common.OptionMap["SidebarModulesAdmin"] = config
			response := auditRequest(router, http.MethodGet, path, token)
			if !account.statistics && !common.UserTokenUsageEnabled(config) {
				assert.Equal(t, http.StatusForbidden, response.Code, "%s: %s", account.name, config)
				assert.NotContains(t, response.Body.String(), "input_total_tokens")
				continue
			}
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var payload struct {
				Success bool
				Data    []model.TokenUsagePoint
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
			require.True(t, payload.Success)
			require.Len(t, payload.Data, 2)
			expected := int64(900)
			if !account.statistics {
				expected = 100
			}
			assert.Equal(t, expected, payload.Data[0].InputTotalTokens)
			assert.Equal(t, "no-store", response.Header().Get("Cache-Control"))
			assert.NotContains(t, response.Body.String(), "username")
		}
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	assert.Equal(t, http.StatusUnauthorized, response.Code)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", user.Id).Update("status", common.UserStatusDisabled).Error)
	assert.Equal(t, http.StatusUnauthorized, auditRequest(router, http.MethodGet, path, token).Code)
}

func TestTokenUsageRejectsPartialResults(t *testing.T) {
	_, _ = setupAccessTokenAudit(t)
	// A deterministic boundary fixture verifies that exceeding the row limit
	// fails instead of displaying a plausible but incomplete trend.
	rows := make([]model.Log, 100001)
	for i := range rows {
		rows[i] = model.Log{CreatedAt: 7200, Type: model.LogTypeConsume, Other: `{"cache_tokens":0}`}
	}
	require.NoError(t, model.LOG_DB.CreateInBatches(rows, 100).Error)
	points, err := model.GetTokenUsageTrend(context.Background(), 7200, 7200, 0, "", "")
	assert.ErrorIs(t, err, model.ErrTokenUsageLimit)
	assert.Nil(t, points)
	for _, path := range []string{"start_timestamp=bad&end_timestamp=8000", "start_timestamp=8000&end_timestamp=7200", fmt.Sprintf("start_timestamp=7200&end_timestamp=%d", 7201+model.TokenUsageMaxRange)} {
		response := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(response)
		ctx.Set("role", common.RoleRootUser)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/data/token-usage?"+path, nil)
		GetTokenUsageTrend(ctx)
		assert.Contains(t, response.Body.String(), `"success":false`)
	}
}
