package controller

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupManageUserTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	require.NoError(t, i18n.Init())
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousRedisEnabled := common.RedisEnabled
	previousMainDatabaseType, previousLogDatabaseType := common.MainDatabaseType(), common.LogDatabaseType()
	dialect := os.Getenv("TEST_MANAGE_USER_DIALECT")
	if dialect == "" {
		dialect = "sqlite"
	}
	databaseTypes := map[string]common.DatabaseType{
		"sqlite": common.DatabaseTypeSQLite, "mysql": common.DatabaseTypeMySQL, "postgres": common.DatabaseTypePostgreSQL,
	}
	require.Contains(t, databaseTypes, dialect)
	dsn := os.Getenv("TEST_" + strings.ToUpper(dialect) + "_DSN")
	db, _ := newAuditTestDatabase(t, dialect, dsn)
	logDB := db
	if os.Getenv("TEST_MANAGE_USER_SEPARATE_LOG_DB") == "1" {
		logDB, _ = newAuditTestDatabase(t, dialect, dsn)
	}
	model.DB, model.LOG_DB = db, logDB
	common.RedisEnabled = false
	common.SetDatabaseTypes(databaseTypes[dialect], databaseTypes[dialect])

	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.RedisEnabled = previousRedisEnabled
		common.SetDatabaseTypes(previousMainDatabaseType, previousLogDatabaseType)
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
		if logDB != db {
			sqlLogDB, err := logDB.DB()
			if err == nil {
				_ = sqlLogDB.Close()
			}
		}
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserOAuthBinding{}, &model.CustomOAuthProvider{}, &model.UserSession{}, &model.CasbinRule{}, &model.AuthzRole{}, &model.AuthzUserRole{}, &model.AuthzState{}, &model.TopUp{}, &model.ReferralReward{}, &model.EmailNotification{}))
	require.NoError(t, logDB.AutoMigrate(&model.Log{}, &model.AuditLog{}))
	versionQuery := "SELECT version()"
	if dialect == "sqlite" {
		versionQuery = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
	t.Logf("database: %s %s, separate log database: %v", dialect, version, logDB != db)
	return db
}

func TestUserEmailRecipientsAndAuthorization(t *testing.T) {
	for _, tc := range []struct {
		name        string
		role        int
		ids         []int
		subject     string
		content     string
		all, noAuth bool
		wantQueued  int
		wantSuccess bool
	}{
		{name: "selected", role: common.RoleRootUser, ids: []int{2, 2, 3, 4, 7, 999}, wantQueued: 1, wantSuccess: true},
		{name: "root_all", role: common.RoleRootUser, all: true, wantQueued: 3, wantSuccess: true},
		{name: "admin_all", role: common.RoleAdminUser, all: true, wantQueued: 2, wantSuccess: true},
		{name: "peer_admin_rejected_atomically", role: common.RoleAdminUser, ids: []int{2, 5}},
		{name: "ordinary_user", role: common.RoleCommonUser, ids: []int{2}},
		{name: "anonymous", role: common.RoleRootUser, noAuth: true, ids: []int{2}},
		{name: "invalid_id", role: common.RoleRootUser, ids: []int{0}},
		{name: "no_recipients", role: common.RoleRootUser},
		{name: "ambiguous_scope", role: common.RoleRootUser, ids: []int{2}, all: true},
		{name: "subject_newline", role: common.RoleRootUser, ids: []int{2}, subject: "Hello\r\nBcc: other@example.test"},
		{name: "subject_too_long", role: common.RoleRootUser, ids: []int{2}, subject: strings.Repeat("标", 161)},
		{name: "empty_content", role: common.RoleRootUser, ids: []int{2}, content: " \n "},
		{name: "content_too_long", role: common.RoleRootUser, ids: []int{2}, content: strings.Repeat("文", 20001)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			require.NoError(t, db.AutoMigrate(&model.EmailNotification{}))
			oldServer, oldFrom := common.SMTPServer, common.SMTPFrom
			common.SMTPServer, common.SMTPFrom = "smtp.example.invalid", "sender@example.test"
			t.Cleanup(func() { common.SMTPServer, common.SMTPFrom = oldServer, oldFrom })
			pat := "email-test-token"
			operator := model.User{Id: 9999, Username: "mail-operator", Role: tc.role, Status: common.UserStatusEnabled, AuthVersion: 1, AccessToken: &pat}
			require.NoError(t, db.Create(&operator).Error)
			if operator.Role == common.RoleAdminUser {
				grantControllerRole(t, operator.Id, authz.PermissionsMap{"user": {"email": true}})
			}
			for _, user := range []model.User{
				{Id: 2, Username: "recipient", Role: common.RoleCommonUser, Email: "recipient@example.test"},
				{Id: 3, Username: "no-email", Role: common.RoleCommonUser},
				{Id: 4, Username: "deleted", Role: common.RoleCommonUser, Email: "deleted@example.test"},
				{Id: 5, Username: "peer-admin", Role: common.RoleAdminUser, Email: "peer@example.test"},
				{Id: 6, Username: "dormant", Role: common.RoleCommonUser, Status: common.UserStatusDisabled, Email: "dormant@example.test"},
				{Id: 7, Username: "invalid-email", Role: common.RoleCommonUser, Email: "bad@example.test\r\nBcc: other@example.test"},
			} {
				user.AffCode = user.Username
				require.NoError(t, db.Create(&user).Error)
			}
			require.NoError(t, db.Delete(&model.User{}, 4).Error)
			router := gin.New()
			router.POST("/api/user/email", middleware.AdminAuth(), SendUserEmails)
			subject, content := tc.subject, tc.content
			if subject == "" {
				subject = "Welcome back"
			}
			if content == "" {
				content = "<b>Welcome</b>\nA new message"
			}
			payload := common.GetJsonString(map[string]any{"ids": tc.ids, "all_users": tc.all, "request_id": "20cec7e0-7371-4df3-8ce7-af9b0bff439a", "subject": subject, "content": content})
			for range 2 {
				r := httptest.NewRequest(http.MethodPost, "/api/user/email", strings.NewReader(payload))
				r.Header.Set("Content-Type", "application/json")
				if !tc.noAuth {
					r.Header.Set("Authorization", "Bearer "+pat)
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				assert.Contains(t, w.Body.String(), fmt.Sprintf(`"success":%t`, tc.wantSuccess))
			}
			var emails []model.EmailNotification
			require.NoError(t, db.Find(&emails).Error)
			assert.Len(t, emails, tc.wantQueued, "replaying a request must not enqueue duplicates")
			for _, email := range emails {
				assert.NotEqual(t, 4, email.UserID)
				assert.Equal(t, "pending", email.Status)
				assert.Contains(t, email.Content, "&lt;b&gt;Welcome&lt;/b&gt;")
			}
		})
	}
}

func TestAnnouncementViewsUseAuthenticatedAccount(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.AnnouncementView{}))
	for _, body := range []string{
		`{"user_id":8,"key":"id:news"}`,
		`{"keys":["id:news","id:release","id:release","notice:updated"]}`,
		`{"key":"id:news","keys":["id:release","notice:updated"]}`,
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("id", 7)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/user/self/announcement-views", strings.NewReader(body))
		MarkAnnouncementViewed(c)
		assert.Contains(t, w.Body.String(), `"success":true`)
	}
	for _, body := range []string{
		`{}`, `{"keys":[]}`, `{"keys":["id:must-not-be-written",""]}`,
		`{"keys":["id:must-not-be-written","   "]}`,
		`{"keys":["id:must-not-be-written","` + strings.Repeat("x", 129) + `"]}`,
		`{"keys":[` + strings.Repeat(`"id:too-many",`, 256) + `"id:too-many"]}`,
		`{"keys":[123]}`, `{"key":"` + strings.Repeat("x", 65536) + `"}`,
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("id", 7)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/user/self/announcement-views", strings.NewReader(body))
		MarkAnnouncementViewed(c)
		assert.Contains(t, w.Body.String(), `"success":false`)
	}
	for _, id := range []int{7, 8} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("id", id)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/user/self/announcement-views", nil)
		GetAnnouncementViews(c)
		var response struct {
			Success bool
			Data    []string
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
		assert.True(t, response.Success)
		if id == 7 {
			assert.ElementsMatch(t, []string{"id:news", "id:release", "notice:updated"}, response.Data)
		} else {
			assert.Empty(t, response.Data)
		}
	}
}

func TestReferralEndpointsKeepAuthenticatedUserScope(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.TopUp{}, &model.ReferralReward{}))
	for _, user := range []model.User{
		{Id: 1, Username: "owner", AffCode: "owner", AffQuota: 500},
		{Id: 2, Username: "invited", AffCode: "invited", InviterId: 1, InviteSource: "Linux.do", Email: "private@example.com"},
		{Id: 3, Username: "team", AffCode: "team", InviterId: 2},
		{Id: 4, Username: "other", AffCode: "other", AffQuota: 9999},
	} {
		require.NoError(t, db.Create(&user).Error)
	}
	for _, test := range []struct {
		query string
		code  int
		name  string
	}{
		{"?user_id=4", http.StatusOK, "invited"},
		{"?parent_id=2", http.StatusOK, "team"},
		{"?parent_id=3", http.StatusForbidden, ""},
		{"?parent_id=4", http.StatusForbidden, ""},
		{"?parent_id=-1", http.StatusBadRequest, ""},
		{"?p=-1", http.StatusBadRequest, ""},
		{"?page_size=-1", http.StatusBadRequest, ""},
	} {
		t.Run(test.query, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Set("id", 1)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/api/user/referrals"+test.query, nil)
			GetReferralInvitees(ctx)
			assert.Equal(t, test.code, recorder.Code)
			assert.NotContains(t, recorder.Body.String(), "private@example.com")
			if test.name != "" {
				assert.Contains(t, recorder.Body.String(), `"username":"`+test.name+`"`)
				assert.NotContains(t, recorder.Body.String(), `"username":"other"`)
			}
		})
	}

	for _, test := range []struct {
		query   string
		total   int
		sources []string
	}{
		{"?source=Linux.do", 1, []string{"Linux.do"}},
		{"?source=", 0, []string{"Linux.do"}},
		{"?source=unknown", 0, []string{"Linux.do"}},
		{"?parent_id=2&source=", 1, []string{""}},
	} {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Set("id", 1)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/user/referrals"+test.query, nil)
		GetReferralInvitees(ctx)
		var response struct {
			Success bool
			Data    struct {
				Total   int
				Sources []string
				Items   []model.ReferralInvitee
			}
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		require.True(t, response.Success, recorder.Body.String())
		assert.Equal(t, test.total, response.Data.Total)
		assert.Equal(t, test.sources, response.Data.Sources)
		if test.total > 0 {
			require.Len(t, response.Data.Items, 1)
		}
	}
	for _, reward := range []model.ReferralReward{
		{TopUpID: 1, UserID: 1, InviteeID: 2, DirectInviteeID: 2, Level: 1, Quota: 100, Status: model.ReferralRewardPending},
		{TopUpID: 2, UserID: 4, InviteeID: 3, DirectInviteeID: 3, Level: 1, Quota: 9999, Status: model.ReferralRewardPending},
	} {
		require.NoError(t, db.Create(&reward).Error)
	}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Set("id", 1)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/user/referrals/rewards?user_id=4", nil)
	GetReferralRewards(ctx)
	assert.Contains(t, recorder.Body.String(), `"quota":100`)
	assert.NotContains(t, recorder.Body.String(), "9999")

	recorder = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Set("id", 1)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/user/referrals/summary?user_id=4", nil)
	GetReferralSummary(ctx)
	assert.Contains(t, recorder.Body.String(), `"available_quota":500`)
	assert.Contains(t, recorder.Body.String(), `"pending_quota":100`)
	assert.NotContains(t, recorder.Body.String(), "9999")
}

func performManageUserRequest(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/user/manage", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("id", 9999)
	c.Set("role", common.RoleRootUser)
	c.Set("username", "root-operator")
	c.Set(common.RequestIdKey, "quota-test-request")
	ManageUser(c)
	return recorder
}

func TestManageUserDisableAdvancesAuthVersionOnceAndRevokesSession(t *testing.T) {
	db := setupManageUserTestDB(t)
	now := time.Now().Unix()
	user := model.User{
		Username: "managed-disable-user", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1,
	}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create(&model.UserSession{
		SID: "managed-disable-session", UserID: user.Id, Version: 1, UserAuthVersion: 1,
		Status: model.UserSessionStatusActive, RefreshHash: "refresh-hash", LoginMethod: "password",
		LastActiveAt: now, ExpiresAt: now + 3600,
	}).Error)

	recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"disable"}`, user.Id))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"success":true`)

	var updated model.User
	require.NoError(t, db.First(&updated, user.Id).Error)
	assert.Equal(t, common.UserStatusDisabled, updated.Status)
	assert.EqualValues(t, 2, updated.AuthVersion)
	var session model.UserSession
	require.NoError(t, db.First(&session, "sid = ?", "managed-disable-session").Error)
	assert.Equal(t, model.UserSessionStatusRevoked, session.Status)
}

func TestManageUserRejectsLegacyRolePromotion(t *testing.T) {
	db := setupManageUserTestDB(t)
	user := model.User{Username: "managed-staff", Role: common.RoleAdminUser, AuthVersion: 1}
	require.NoError(t, db.Create(&user).Error)
	for _, action := range []string{"promote", "demote"} {
		response := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":%q}`, user.Id, action))
		assert.Equal(t, http.StatusBadRequest, response.Code)
	}
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, common.RoleAdminUser, user.Role)
	assert.EqualValues(t, 1, user.AuthVersion)
}

func TestManageUserDeleteReturnsImmediatelyAndUnknownActionFails(t *testing.T) {
	db := setupManageUserTestDB(t)
	deleted := model.User{
		Username: "managed-delete-user", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "delete-aff",
	}
	require.NoError(t, db.Create(&deleted).Error)

	recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"delete"}`, deleted.Id))
	assert.Contains(t, recorder.Body.String(), `"success":true`)
	var deletedCount int64
	require.NoError(t, db.Unscoped().Model(&model.User{}).Where("id = ? AND deleted_at IS NOT NULL", deleted.Id).Count(&deletedCount).Error)
	assert.EqualValues(t, 1, deletedCount)

	unchanged := model.User{
		Username: "managed-unknown-user", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "unknown-aff",
	}
	require.NoError(t, db.Create(&unchanged).Error)
	recorder = performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"unknown"}`, unchanged.Id))
	assert.Contains(t, recorder.Body.String(), `"success":false`)
	require.NoError(t, db.First(&unchanged, unchanged.Id).Error)
	assert.EqualValues(t, 1, unchanged.AuthVersion)
	assert.Equal(t, common.UserStatusEnabled, unchanged.Status)
}

func createQuotaTestOperator(t *testing.T, db *gorm.DB, role int) model.User {
	t.Helper()
	if role == 0 {
		role = common.RoleRootUser
	}
	operator := model.User{Id: 9999, Username: "root-operator", Role: role, Status: common.UserStatusEnabled, AuthVersion: 1, AffCode: "root-operator-aff"}
	require.NoError(t, db.Create(&operator).Error)
	if role == common.RoleAdminUser {
		grantControllerRole(t, operator.Id, authz.PermissionsMap{"user": {"quota": true}})
	}
	return operator
}

func TestManageUserQuotaRecordsTopupAndAudit(t *testing.T) {
	for _, tc := range []struct {
		name, mode, action, content string
		value, wantQuota            int
	}{
		{"add", "add", "user.quota_add", "Increased user quota by 500", 500, 1500},
		{"subtract", "subtract", "user.quota_subtract", "Decreased user quota by 500", 500, 500},
		{"override_up", "override", "user.quota_override", "Overrode user quota from 1000 to 1500", 1500, 1500},
		{"override_down", "override", "user.quota_override", "Overrode user quota from 1000 to 500", 500, 500},
		{"override_unchanged", "override", "user.quota_override", "Overrode user quota from 1000 to 1000", 1000, 1000},
		{"override_zero", "override", "user.quota_override", "Overrode user quota from 1000 to 0", 0, 0},
		{"override_negative", "override", "user.quota_override", "Overrode user quota from 1000 to -1", -1, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			user := model.User{Username: "quota-owner", Role: common.RoleCommonUser, Quota: 1000, AffCode: "quota-owner-aff"}
			require.NoError(t, db.Create(&user).Error)
			createQuotaTestOperator(t, db, common.RoleRootUser)

			recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":%q,"value":%d}`, user.Id, tc.mode, tc.value))
			assert.Equal(t, http.StatusOK, recorder.Code)
			require.Contains(t, recorder.Body.String(), `"success":true`)
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, tc.wantQuota, user.Quota)

			logs, total, err := model.GetAllLogs(model.LogTypeTopup, 0, 0, "", "", "", 0, 20, 0, "", "", "")
			require.NoError(t, err)
			assert.EqualValues(t, 1, total)
			require.Len(t, logs, 1)
			assert.Equal(t, user.Id, logs[0].UserId)
			assert.Equal(t, user.Username, logs[0].Username)
			assert.Equal(t, tc.content, logs[0].Content)
			model.FormatAdminLogs(logs)
			var other model.AuditOther
			require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &other))
			assert.Equal(t, &model.AuditAdminInfo{AdminID: 9999, AdminUsername: "root-operator", AdminRole: common.RoleRootUser, AuthMethod: "session"}, other.AdminInfo)

			logs, total, err = model.GetUserLogs(user.Id, model.LogTypeTopup, 0, 0, "", "", 0, 20, "", "", "")
			require.NoError(t, err)
			assert.EqualValues(t, 1, total)
			require.Len(t, logs, 1)
			other = model.AuditOther{}
			require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &other))
			assert.Nil(t, other.AdminInfo)
			require.NotNil(t, other.Op)
			assert.Equal(t, tc.action, other.Op.Action)
			params, err := common.Marshal(other.Op.Params)
			require.NoError(t, err)
			expectedParams := model.AuditFields{"target_user_id": user.Id, "target_username": user.Username, "mode": tc.mode, "requested_quota": tc.value, "from": 1000, "to": tc.wantQuota}
			if tc.mode != "override" {
				expectedParams["quota"] = tc.value
				expectedParams["gift"] = false
			}
			expected, err := common.Marshal(expectedParams)
			require.NoError(t, err)
			assert.JSONEq(t, string(expected), string(params))
			assert.Equal(t, "quota-test-request", logs[0].RequestId)
			assert.Empty(t, logs[0].Ip, "recipient logs must not disclose the administrator IP")

			logs, total, err = model.GetUserLogs(9999, model.LogTypeTopup, 0, 0, "", "", 0, 20, "", "", "")
			require.NoError(t, err)
			assert.Zero(t, total)
			assert.Empty(t, logs)
			var audits []model.AuditLog
			require.NoError(t, model.LOG_DB.Find(&audits).Error)
			require.Len(t, audits, 1)
			assert.Equal(t, 9999, audits[0].UserId)
			assert.Equal(t, "root-operator", audits[0].Username)
			assert.Equal(t, tc.action, audits[0].Action)
			assert.True(t, audits[0].Success)
			params, err = common.Marshal(audits[0].Other.Op.Params)
			require.NoError(t, err)
			assert.JSONEq(t, string(expected), string(params))
			assert.Equal(t, "quota-test-request", audits[0].RequestId)
		})
	}
}

func TestManageUserQuotaFailuresDoNotRecordTopup(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		value      int
		failUpdate bool
	}{
		{"zero_add", "add", 0, false},
		{"negative_subtract", "subtract", -1, false},
		{"invalid_mode", "invalid", 500, false},
		{"add_update_error", "add", 500, true},
		{"subtract_update_error", "subtract", 500, true},
		{"override_update_error", "override", 500, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			createQuotaTestOperator(t, db, common.RoleRootUser)
			user := model.User{Username: "quota-owner", Role: common.RoleCommonUser, Quota: 1000}
			require.NoError(t, db.Create(&user).Error)
			if tc.failUpdate {
				require.NoError(t, db.Callback().Update().Before("gorm:update").Register("test:fail_quota_update", func(tx *gorm.DB) {
					if tx.Statement.Table == "users" {
						tx.AddError(errors.New("quota update unavailable"))
					}
				}))
			}
			recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":%q,"value":%d}`, user.Id, tc.mode, tc.value))
			assert.Contains(t, recorder.Body.String(), `"success":false`)
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, 1000, user.Quota)
			var logCount, auditCount int64
			require.NoError(t, model.LOG_DB.Model(&model.Log{}).Count(&logCount).Error)
			require.NoError(t, model.LOG_DB.Model(&model.AuditLog{}).Count(&auditCount).Error)
			assert.Zero(t, logCount)
			assert.EqualValues(t, 1, auditCount)
			var audit model.AuditLog
			require.NoError(t, model.LOG_DB.First(&audit).Error)
			assert.False(t, audit.Success)
			params, err := common.Marshal(audit.Other.Op.Params)
			require.NoError(t, err)
			assert.NotContains(t, string(params), `"from"`)
			assert.NotContains(t, string(params), `"to"`)
			assert.NotContains(t, string(params), `"target_username"`)
			assert.NotContains(t, string(params), "quota update unavailable")
			reason := "invalid_parameters"
			if tc.failUpdate {
				reason = "database_error"
			}
			assert.Contains(t, string(params), `"failure_reason":"`+reason+`"`)
			assert.Contains(t, string(params), fmt.Sprintf(`"requested_quota":%d`, tc.value))
		})
	}
}

func TestManageUserQuotaLogFailureKeepsSuccessfulAdjustment(t *testing.T) {
	for _, failedTable := range []string{"logs", "audit_logs"} {
		t.Run(failedTable, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			createQuotaTestOperator(t, db, common.RoleRootUser)
			user := model.User{Username: "quota-owner", Role: common.RoleCommonUser, Quota: 1000}
			require.NoError(t, db.Create(&user).Error)
			require.NoError(t, model.LOG_DB.Callback().Create().Before("gorm:create").Register("test:fail_quota_log", func(tx *gorm.DB) {
				if tx.Statement.Table == failedTable {
					tx.AddError(errors.New("quota log unavailable"))
				}
			}))
			recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":"add","value":500}`, user.Id))
			assert.Contains(t, recorder.Body.String(), `"success":true`)
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, 1500, user.Quota)
			var logCount, auditCount int64
			require.NoError(t, model.LOG_DB.Model(&model.Log{}).Count(&logCount).Error)
			require.NoError(t, model.LOG_DB.Model(&model.AuditLog{}).Count(&auditCount).Error)
			if failedTable == "logs" {
				assert.Zero(t, logCount)
				assert.EqualValues(t, 1, auditCount)
			} else {
				assert.EqualValues(t, 1, logCount)
				assert.Zero(t, auditCount)
			}
		})
	}
}

func TestManageUserQuotaTargetsAndWalletBounds(t *testing.T) {
	for _, tc := range []struct {
		name, mode, reason                                string
		before, value, targetID, targetRole, operatorRole int
		deleted, failRead                                 bool
	}{
		{name: "zero_id", mode: "add", value: 1, reason: "invalid_parameters"},
		{name: "negative_id", mode: "subtract", value: 1, targetID: -1, reason: "invalid_parameters"},
		{name: "missing", mode: "override", value: 1, targetID: 12345, reason: "target_not_found"},
		{name: "deleted", mode: "add", value: 1, targetID: 1, deleted: true, reason: "target_not_found"},
		{name: "peer_admin", mode: "add", value: 1, targetID: 1, targetRole: common.RoleAdminUser, operatorRole: common.RoleAdminUser, reason: "permission_denied"},
		{name: "higher_role", mode: "override", value: 1, targetID: 1, targetRole: common.RoleRootUser, operatorRole: common.RoleAdminUser, reason: "permission_denied"},
		{name: "read_error", mode: "add", value: 1, targetID: 1, failRead: true, reason: "database_error"},
		{name: "add_overflow", mode: "add", before: common.MaxWalletQuota, value: 1, targetID: 1, reason: "quota_limit_exceeded"},
		{name: "subtract_underflow", mode: "subtract", before: -common.MaxWalletQuota, value: 1, targetID: 1, reason: "quota_limit_exceeded"},
		{name: "oversized_add", mode: "add", value: common.MaxWalletQuota + 1, targetID: 1, reason: "quota_limit_exceeded"},
		{name: "oversized_subtract", mode: "subtract", value: common.MaxWalletQuota + 1, targetID: 1, reason: "quota_limit_exceeded"},
		{name: "oversized_override", mode: "override", value: -common.MaxWalletQuota - 1, targetID: 1, reason: "quota_limit_exceeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			createQuotaTestOperator(t, db, tc.operatorRole)
			user := model.User{Id: 1, Username: "private-target-name", Role: tc.targetRole, Quota: tc.before}
			require.NoError(t, db.Create(&user).Error)
			if tc.deleted {
				require.NoError(t, db.Delete(&user).Error)
			}
			if tc.failRead {
				require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:quota_read_error", func(tx *gorm.DB) {
					if tx.Statement.Table == "users" && len(tx.Statement.Selects) == 0 {
						tx.AddError(errors.New("private database error"))
					}
				}))
			}
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/user/manage", strings.NewReader(fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":%q,"value":%d}`, tc.targetID, tc.mode, tc.value)))
			role := tc.operatorRole
			if role == 0 {
				role = common.RoleRootUser
			}
			c.Set("id", 9999)
			c.Set("role", role)
			ManageUser(c)
			require.Contains(t, recorder.Body.String(), `"success":false`)
			if tc.failRead {
				require.NoError(t, db.Callback().Query().Remove("test:quota_read_error"))
			}
			require.NoError(t, db.Unscoped().First(&user, user.Id).Error)
			assert.Equal(t, tc.before, user.Quota)
			var audits []model.AuditLog
			require.NoError(t, model.LOG_DB.Find(&audits).Error)
			require.Len(t, audits, 1)
			assert.False(t, audits[0].Success)
			params, err := common.Marshal(audits[0].Other.Op.Params)
			require.NoError(t, err)
			expected, err := common.Marshal(model.AuditFields{"target_user_id": tc.targetID, "mode": tc.mode, "requested_quota": tc.value, "failure_reason": tc.reason})
			require.NoError(t, err)
			assert.JSONEq(t, string(expected), string(params))
			assert.NotContains(t, audits[0].Content, user.Username)
			var count int64
			require.NoError(t, model.LOG_DB.Model(&model.Log{}).Count(&count).Error)
			assert.Zero(t, count)
		})
	}
}

func TestManageUserQuotaMiddlewareKeepsOneOperationPerRequest(t *testing.T) {
	db := setupManageUserTestDB(t)
	pat := "quota-middleware-test-token"
	operator := model.User{Id: 9999, Username: "root-operator", Role: common.RoleRootUser, Status: common.UserStatusEnabled, AuthVersion: 1, AccessToken: &pat, Quota: 1000}
	require.NoError(t, db.Create(&operator).Error)
	router := gin.New()
	router.Use(middleware.RequestId(), middleware.AccessTokenAudit())
	router.POST("/api/user/manage", middleware.AdminAuth(), ManageUser)
	for _, tc := range []struct {
		body, action string
		success      bool
	}{
		{`{"id":9999,"action":"add_quota","mode":"add","value":100}`, "user.quota_add", true},
		{`{"id":9999,"action":"add_quota","mode":"subtract","value":0}`, "user.quota_subtract", false},
		{`{"id":9999,"action":"add_quota","mode":"invalid","value":1}`, "generic", false},
		{`{"id":`, "generic", false},
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/user/manage", strings.NewReader(tc.body))
		request.Header.Set("Authorization", "Bearer "+pat)
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, request)
		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), fmt.Sprintf(`"success":%t`, tc.success))
		requestID := recorder.Header().Get(common.RequestIdKey)
		require.NotEmpty(t, requestID)
		var audits []model.AuditLog
		require.NoError(t, model.LOG_DB.Where("request_id = ?", requestID).Find(&audits).Error)
		require.Len(t, audits, 2, "one operation audit and one PAT request audit")
		for _, audit := range audits {
			assert.Equal(t, tc.success, audit.Success)
			if audit.Category != model.AuditCategoryOperation {
				continue
			}
			assert.Equal(t, tc.action, audit.Action)
			assert.Equal(t, operator.Id, audit.UserId)
			assert.Equal(t, "/api/user/manage", audit.Route)
			if tc.success {
				params, err := common.Marshal(audit.Other.Op.Params)
				require.NoError(t, err)
				assert.Contains(t, string(params), `"target_user_id":9999`)
				assert.Contains(t, string(params), `"target_username":"root-operator"`)
			}
		}
		var count int64
		require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("request_id = ?", requestID).Count(&count).Error)
		if tc.success {
			assert.EqualValues(t, 1, count)
		} else {
			assert.Zero(t, count)
		}
	}
	require.NoError(t, db.First(&operator, operator.Id).Error)
	assert.Equal(t, 1100, operator.Quota)
}

func TestManageUserQuotaConcurrentSnapshots(t *testing.T) {
	db := setupManageUserTestDB(t)
	user := model.User{Username: "concurrent-quota", Quota: 1000}
	require.NoError(t, db.Create(&user).Error)
	var ready sync.WaitGroup
	ready.Add(2)
	var initialReads atomic.Int32
	release := make(chan struct{})
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:concurrent_quota_start", func(tx *gorm.DB) {
		// Only synchronize the initial balance reads. Referral and notification
		// recipient lookups happen later in the same transactions.
		if tx.Statement.Table == "users" && initialReads.Add(1) <= 2 {
			ready.Done()
			<-release
		}
	}))
	type result struct {
		adjustment *model.UserQuotaAdjustment
		err        error
		value      int
	}
	results := make(chan result, 2)
	for _, value := range []int{10, 20} {
		go func(value int) {
			adjustment, err := model.AdjustUserQuota(user.Id, common.RoleRootUser, "add", value)
			results <- result{adjustment, err, value}
		}(value)
	}
	ready.Wait()
	close(release)
	var committed []model.UserQuotaAdjustment
	for range 2 {
		result := <-results
		if result.err != nil {
			require.True(t, common.UsingMainDatabase(common.DatabaseTypeSQLite), "row-locking databases must serialize both adjustments: %v", result.err)
			assert.Contains(t, strings.ToLower(result.err.Error()), "locked")
			assert.Nil(t, result.adjustment)
			continue
		}
		require.NotNil(t, result.adjustment)
		assert.Equal(t, result.value, result.adjustment.After-result.adjustment.Before)
		committed = append(committed, *result.adjustment)
	}
	require.NoError(t, db.Callback().Query().Remove("test:concurrent_quota_start"))
	require.NotEmpty(t, committed)
	sort.Slice(committed, func(i, j int) bool { return committed[i].Before < committed[j].Before })
	balance := 1000
	for _, adjustment := range committed {
		assert.Equal(t, balance, adjustment.Before)
		balance = adjustment.After
	}
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, balance, user.Quota)
}

func TestManageUserQuotaCacheUsesCommittedIntegerDifference(t *testing.T) {
	for _, tc := range []struct {
		name, mode                               string
		before, cached, value, after, wantCached int
		failUpdate, failCache, missingCache      bool
	}{
		{name: "add_preserves_reservations", mode: "add", before: 1000, cached: 900, value: 500, after: 1500, wantCached: 1400},
		{name: "subtract_preserves_reservations", mode: "subtract", before: 1000, cached: 900, value: 500, after: 500, wantCached: 400},
		{name: "override_preserves_reservations", mode: "override", before: 1000, cached: 900, value: 2000, after: 2000, wantCached: 1900},
		{name: "large_odd_difference", mode: "override", before: common.MaxWalletQuota - 1, cached: common.MaxWalletQuota - 1, value: -common.MaxWalletQuota, after: -common.MaxWalletQuota, wantCached: -common.MaxWalletQuota},
		{name: "rollback_does_not_change_cache", mode: "subtract", before: 1000, cached: 900, value: 500, after: 1000, wantCached: 900, failUpdate: true},
		{name: "cache_error_keeps_committed_change", mode: "add", before: 1000, value: 500, after: 1500, failCache: true},
		{name: "missing_cache_is_not_partially_created", mode: "add", before: 1000, value: 500, after: 1500, missingCache: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			operator := createQuotaTestOperator(t, db, common.RoleRootUser)
			server := miniredis.RunT(t)
			oldRDB := common.RDB
			common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
			common.RedisEnabled = true
			t.Cleanup(func() { _ = common.RDB.Close(); common.RDB = oldRDB })
			user := model.User{Username: "cached-quota", Quota: tc.before, AuthVersion: 1}
			require.NoError(t, db.Create(&user).Error)
			cache, err := model.GetUserCache(user.Id)
			require.NoError(t, err)
			assert.Equal(t, tc.before, cache.Quota)
			_, err = model.GetUserCache(operator.Id)
			require.NoError(t, err)
			keys := server.Keys()
			var quotaKey string
			for _, key := range keys {
				if server.HGet(key, "Id") == strconv.Itoa(user.Id) && server.HGet(key, "Quota") != "" {
					quotaKey = key
					break
				}
			}
			require.NotEmpty(t, quotaKey)
			server.HSet(quotaKey, "Quota", strconv.Itoa(tc.cached))
			if tc.missingCache {
				server.Del(quotaKey)
			}
			if tc.failCache {
				server.SetError("ERR quota cache unavailable")
			}
			if tc.failUpdate {
				require.NoError(t, db.Callback().Update().After("gorm:update").Register("test:cache_quota_rollback", func(tx *gorm.DB) {
					if tx.Statement.Table == "users" {
						tx.AddError(errors.New("quota rollback"))
					}
				}))
			}
			recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":%q,"value":%d}`, user.Id, tc.mode, tc.value))
			assert.Contains(t, recorder.Body.String(), fmt.Sprintf(`"success":%t`, !tc.failUpdate))
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, tc.after, user.Quota)
			if tc.missingCache {
				// Log username lookup may hydrate the whole user after commit.
				if server.Exists(quotaKey) {
					assert.Equal(t, strconv.Itoa(user.Id), server.HGet(quotaKey, "Id"))
					assert.NotEmpty(t, server.HGet(quotaKey, "CacheSchema"))
					assert.Equal(t, strconv.Itoa(tc.after), server.HGet(quotaKey, "Quota"))
				}
			} else if !tc.failCache {
				assert.Equal(t, strconv.Itoa(tc.wantCached), server.HGet(quotaKey, "Quota"))
			}
		})
	}
}

func TestUsersWithRolesIncludesOAuthBindingSummaries(t *testing.T) {
	db := setupManageUserTestDB(t)
	token := "summary-test-management-token"
	users := []*model.User{
		{Id: 1, Username: "binding-root", AffCode: "binding-root", Role: common.RoleRootUser},
		{Id: 2, Username: "bound-user", AffCode: "bound-user", Role: common.RoleCommonUser, Email: "bound@example.com", GitHubId: "github-user", DiscordId: "discord-user", WeChatId: "wechat-user", OidcId: "oidc-user", TelegramId: "telegram-user", LinuxDOId: "linuxdo-user", Password: "summary-test-password", AccessToken: &token},
	}
	require.NoError(t, db.Create(&users).Error)
	require.NoError(t, db.Create(&[]model.CustomOAuthProvider{
		{Id: 11, Name: "Active provider", Slug: "active", Enabled: true, ClientSecret: "summary-test-client-secret"},
		{Id: 12, Name: "Disabled provider", Slug: "disabled", Enabled: false},
	}).Error)
	require.NoError(t, db.Create(&[]model.UserOAuthBinding{
		{UserId: 2, ProviderId: 12, ProviderUserId: "disabled-account"},
		{UserId: 2, ProviderId: 11, ProviderUserId: "active-account"},
		{UserId: 2, ProviderId: 999, ProviderUserId: "orphan-account"},
		{UserId: 99, ProviderId: 11, ProviderUserId: "unlisted-account"},
	}).Error)
	bindingQueries := 0
	require.NoError(t, db.Callback().Row().Before("gorm:row").Register("test:binding_summary_queries", func(tx *gorm.DB) {
		if tx.Statement.Table == "user_oauth_bindings" {
			bindingQueries++
		}
	}))
	t.Cleanup(func() { require.NoError(t, db.Callback().Row().Remove("test:binding_summary_queries")) })
	empty, err := usersWithRoles(nil)
	require.NoError(t, err)
	assert.Equal(t, []userWithRoles{}, empty)
	assert.Zero(t, bindingQueries)
	for _, test := range []struct {
		name    string
		path    string
		handler gin.HandlerFunc
		total   int
	}{
		{"list", "/api/user/?page_size=20", GetAllUsers, 2},
		{"search", "/api/user/search?keyword=bound-user", SearchUsers, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			bindingQueries = 0
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Set("role", common.RoleRootUser)
			ctx.Request = httptest.NewRequest(http.MethodGet, test.path, nil)
			test.handler(ctx)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			var response struct {
				Success bool
				Data    struct {
					Total int
					Items []userWithRoles
				}
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			require.True(t, response.Success, recorder.Body.String())
			assert.Equal(t, test.total, response.Data.Total)
			require.Len(t, response.Data.Items, test.total)
			assert.Equal(t, 1, bindingQueries, "bindings are fetched once for the entire page")
			for _, user := range response.Data.Items {
				if user.Id == 1 {
					assert.Equal(t, []model.UserOAuthBindingSummary{}, user.OAuthBindings)
					assert.Equal(t, []authz.RoleSummary{{Key: authz.BuiltInRoleRoot, Name: "Root", Enabled: true}}, user.Roles)
					continue
				}
				assert.Equal(t, 2, user.Id)
				assert.Equal(t, "bound@example.com", user.Email)
				assert.Equal(t, "github-user", user.GitHubId)
				assert.Equal(t, "discord-user", user.DiscordId)
				assert.Equal(t, "wechat-user", user.WeChatId)
				assert.Equal(t, "oidc-user", user.OidcId)
				assert.Equal(t, "telegram-user", user.TelegramId)
				assert.Equal(t, "linuxdo-user", user.LinuxDOId)
				assert.Equal(t, []authz.RoleSummary{}, user.Roles)
				assert.Equal(t, []model.UserOAuthBindingSummary{
					{ProviderId: 11, ProviderName: "Active provider", ProviderUserId: "active-account"},
					{ProviderId: 12, ProviderName: "Disabled provider", ProviderUserId: "disabled-account"},
					{ProviderId: 999, ProviderName: "", ProviderUserId: "orphan-account"},
				}, user.OAuthBindings)
			}
			for _, secret := range []string{token, "summary-test-password", "summary-test-client-secret", "unlisted-account"} {
				assert.NotContains(t, recorder.Body.String(), secret)
			}
		})
	}
	require.NoError(t, db.Migrator().DropTable(&model.CustomOAuthProvider{}))
	items, err := usersWithRoles(users)
	require.Error(t, err, "binding query errors must not be hidden")
	assert.Nil(t, items)
}
