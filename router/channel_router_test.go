package router

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestChannelDefaultBaseURLsRequireReadPermission(t *testing.T) {
	assertChannelRoutePermission(t, http.MethodGet, "/default_base_urls", authz.ChannelRead, controller.GetChannelDefaultBaseURLs)

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	registerChannelRoutes(engine.Group("/api"))
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/channel/default_base_urls", nil))
	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
}

func TestAdministrativeRoutesDenyUnassignedEmployeeSessionsAndPATs(t *testing.T) {
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis, previousMaster := common.RedisEnabled, common.IsMasterNode
	previousGlobalLimit, previousCriticalLimit := common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable
	previousSecret := common.SessionSecret
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	connection, err := db.DB()
	require.NoError(t, err)
	connection.SetMaxOpenConns(1)
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled, common.IsMasterNode = false, true
	common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable = false, false
	common.SessionSecret = "authorization-route-test-secret"
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMain, previousLog)
		common.RedisEnabled, common.IsMasterNode = previousRedis, previousMaster
		common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable = previousGlobalLimit, previousCriticalLimit
		common.SessionSecret = previousSecret
		_ = connection.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserSession{}, &model.AuditLog{}, &model.CasbinRule{}, &model.AuthzRole{}, &model.AuthzUserRole{}, &model.AuthzState{}))
	require.NoError(t, authz.Init(db))
	pat := "unassigned-employee-pat"
	employee := model.User{Username: "unassigned", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AuthVersion: 1, AccessToken: &pat}
	require.NoError(t, db.Create(&employee).Error)
	session, err := service.CreateLoginSession(employee.Id, "password", "127.0.0.1", "route-test")
	require.NoError(t, err)
	engine := gin.New()
	SetApiRouter(engine)
	for _, route := range []string{
		"GET /api/user/", "GET /api/user/search", "GET /api/user/1", "POST /api/user/", "PUT /api/user/", "DELETE /api/user/1",
		"POST /api/user/manage", "POST /api/user/email", "DELETE /api/user/1/reset_passkey", "DELETE /api/user/1/2fa",
		"GET /api/user/topup/details", "GET /api/user/topup/details/export", "POST /api/user/topup/complete",
		"GET /api/user/invoice/admin", "GET /api/user/invoice/admin/export", "POST /api/user/invoice/1/review",
		"GET /api/dashboard/business-report", "GET /api/dashboard/business-report/export", "GET /api/data/", "GET /api/data/flow", "GET /api/data/users",
		"GET /api/subscription/admin/plans", "GET /api/subscription/admin/usage", "POST /api/subscription/admin/plans", "POST /api/subscription/admin/bind", "POST /api/subscription/admin/plans/1/subscriptions/reset",
		"GET /api/subscription/admin/users/1/subscriptions", "POST /api/subscription/admin/users/1/subscriptions", "POST /api/subscription/admin/user_subscriptions/1/invalidate",
		"GET /api/redemption/", "POST /api/redemption/", "PUT /api/redemption/", "DELETE /api/redemption/1",
		"GET /api/channel/", "POST /api/channel/", "PUT /api/channel/", "DELETE /api/channel/1",
		"GET /api/models/", "POST /api/models/", "DELETE /api/models/1", "GET /api/vendors/", "POST /api/vendors/operations",
		"GET /api/quality-tests", "POST /api/quality-tests", "POST /api/quality-tests/1/run", "PUT /api/quality-tests/results/1/review",
		"GET /api/log/", "GET /api/log/stat", "GET /api/task", "GET /api/mj/", "GET /api/audit",
		"GET /api/deployments/", "GET /api/deployments/settings", "POST /api/deployments/", "DELETE /api/deployments/1",
		"GET /api/group/", "GET /api/prefill_group/", "POST /api/prefill_group/", "DELETE /api/prefill_group/1",
		"GET /api/option/", "GET /api/task_plugin_options", "GET /api/authz/roles", "GET /api/authz/roles/finance/users",
		"POST /api/authz/roles", "PUT /api/authz/roles/finance", "DELETE /api/authz/roles/finance", "POST /api/authz/roles/finance/clone", "PUT /api/authz/users/1/roles",
	} {
		t.Run(route, func(t *testing.T) {
			method, path, _ := strings.Cut(route, " ")
			for _, credential := range []string{session.AccessToken, pat} {
				request := httptest.NewRequest(method, path, strings.NewReader(`{}`))
				request.Header.Set("Authorization", "Bearer "+credential)
				request.Header.Set("Content-Type", "application/json")
				response := httptest.NewRecorder()
				engine.ServeHTTP(response, request)
				assert.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
			}
		})
	}
}

func TestChannelStatusRoutesUseExpectedPermissions(t *testing.T) {
	assertChannelRoutePermission(t, http.MethodGet, "/:id/vllm/status", authz.ChannelRead, controller.GetVLLMChannelStatus)
	assertChannelRoutePermission(t, http.MethodGet, "/:id/sglang/status", authz.ChannelRead, controller.GetSGLangChannelStatus)
	assertChannelRoutePermission(t, http.MethodPost, "/:id/status", authz.ChannelOperate, controller.UpdateChannelStatus)
	assertChannelRoutePermission(t, http.MethodPost, "/status/batch", authz.ChannelOperate, controller.BatchUpdateChannelStatus)
	assertChannelRoutePermission(t, http.MethodPut, "/", authz.ChannelWrite, controller.UpdateChannel)
}

func TestChannelDeleteRoutesUseSensitiveWritePermission(t *testing.T) {
	assertChannelRoutePermission(t, http.MethodDelete, "/:id", authz.ChannelSensitiveWrite, controller.DeleteChannel)
	assertChannelRoutePermission(t, http.MethodPost, "/batch", authz.ChannelSensitiveWrite, controller.DeleteChannelBatch)
	assertChannelRoutePermission(t, http.MethodDelete, "/disabled", authz.ChannelSensitiveWrite, controller.DeleteDisabledChannel)
	assertChannelRoutePermission(t, http.MethodPut, "/", authz.ChannelWrite, controller.UpdateChannel)
	assertChannelRoutePermission(t, http.MethodPut, "/tag", authz.ChannelWrite, controller.EditTagChannels)
	assertChannelRoutePermission(t, http.MethodPost, "/batch/tag", authz.ChannelWrite, controller.BatchSetChannelTag)
}

func TestChannelStatusRoutesRegisterWithoutConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	api := engine.Group("/api")

	require.NotPanics(t, func() {
		registerChannelRoutes(api)
	})
}

func assertChannelRoutePermission(t *testing.T, method string, path string, permission authz.Permission, handler any) {
	t.Helper()
	for _, route := range channelPermissionRoutes {
		if route.method == method && route.path == path {
			assert.Equal(t, permission, route.permission)
			assert.Equal(t, reflect.ValueOf(handler).Pointer(), reflect.ValueOf(route.handler).Pointer())
			return
		}
	}
	t.Fatalf("route %s %s not found", method, path)
}
