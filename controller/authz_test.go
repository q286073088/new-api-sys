package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Existing controller fixtures use this to grant exactly the rights a test needs.
func grantControllerRole(t *testing.T, userID int, permissions authz.PermissionsMap) {
	t.Helper()
	previousMaster := common.IsMasterNode
	common.IsMasterNode = true
	defer func() { common.IsMasterNode = previousMaster }()
	require.NoError(t, model.DB.AutoMigrate(&model.CasbinRule{}, &model.AuthzRole{}, &model.AuthzUserRole{}, &model.AuthzState{}))
	require.NoError(t, authz.Init(model.DB))
	key, _, err := authz.SaveRole("", authz.RoleInput{Name: "Test permissions", Enabled: true, Grants: permissions})
	require.NoError(t, err)
	_, err = authz.AssignUserRoles(userID, []string{key})
	require.NoError(t, err)
}

func authorizationTestRequest(router http.Handler, method, path, body, token, proof string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Security-Proof", proof)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestPermissionCatalogAlwaysEnablesRoleManagement(t *testing.T) {
	for _, config := range []struct{ name, value string }{
		{"unset", ""},
		{"empty", ""},
		{"legacy false", "false"},
		{"legacy true", "true"},
	} {
		t.Run(config.name, func(t *testing.T) {
			t.Setenv("AUTHZ_ROLE_MANAGEMENT_ENABLED", config.value)
			if config.name == "unset" {
				require.NoError(t, os.Unsetenv("AUTHZ_ROLE_MANAGEMENT_ENABLED"))
			}
			router := gin.New()
			router.GET("/api/authz/catalog", GetPermissionCatalog)
			response := authorizationTestRequest(router, "GET", "/api/authz/catalog", "", "", "")
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var catalog struct {
				Success bool `json:"success"`
				Data    struct {
					RoleManagementEnabled bool  `json:"role_management_enabled"`
					Resources             []any `json:"resources"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &catalog))
			assert.True(t, catalog.Success)
			assert.True(t, catalog.Data.RoleManagementEnabled)
			assert.NotEmpty(t, catalog.Data.Resources)
		})
	}
}

func TestAuthorizationProofBindsTargetPayloadSessionAndSingleUse(t *testing.T) {
	user, identity := setupSecurityEnrollmentTest(t)
	t.Setenv("AUTHZ_ROLE_MANAGEMENT_ENABLED", "false")
	require.NoError(t, model.DB.Model(user).Update("role", common.RoleRootUser).Error)
	require.NoError(t, model.PublishUserAuthCache(user.Id))
	token, _, err := service.IssueAccessToken(identity)
	require.NoError(t, err)
	router := gin.New()
	writes := 0
	router.PUT("/api/authz/users/:id/roles", middleware.RootAuth(), AuthorizationChangeProof, func(c *gin.Context) { writes++; c.Status(http.StatusOK) })
	path, body := "/api/authz/users/2/roles", `{"role_keys":["finance"]}`
	context, err := common.Marshal(service.AuthorizationChangeContext{Method: "PUT", Path: path, Body: body})
	require.NoError(t, err)
	operation := service.VerificationOperation{Scope: service.VerificationScopeAuthorizationChange, Context: context}
	proof := issueSecurityEnrollmentProof(t, identity, operation, "password")
	for _, test := range []struct{ name, path, body, proof string }{
		{"missing proof", path, body, ""},
		{"different target", "/api/authz/users/3/roles", body, proof},
		{"different grants", path, `{"role_keys":["admin"]}`, proof},
		{"different bytes", path, body + " ", proof},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := authorizationTestRequest(router, "PUT", test.path, test.body, token, test.proof)
			assert.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
		})
	}
	otherSession, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "other-session")
	require.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "PUT", path, body, otherSession.AccessToken, proof).Code)
	assert.Zero(t, writes)
	assert.Equal(t, http.StatusOK, authorizationTestRequest(router, "PUT", path, body, token, proof).Code)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "PUT", path, body, token, proof).Code)
	assert.Equal(t, 1, writes)
	expired := issueSecurityEnrollmentProof(t, identity, operation, "password")
	require.NoError(t, model.DB.Model(&model.AuthFlow{}).Where("user_id = ?", user.Id).Update("expires_at", time.Now().Add(-time.Second)).Error)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "PUT", path, body, token, expired).Code)
	require.NoError(t, model.UpdateUserAccessToken(user.Id, "root-pat"))
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "PUT", path, body, "root-pat", proof).Code)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "PUT", path, body, token, "").Code)
	assert.Equal(t, 1, writes)
}

func TestAuthorizationRolesAPIAndEffectiveAccess(t *testing.T) {
	root, identity := setupSecurityEnrollmentTest(t)
	t.Setenv("AUTHZ_ROLE_MANAGEMENT_ENABLED", "")
	require.NoError(t, os.Unsetenv("AUTHZ_ROLE_MANAGEMENT_ENABLED"))
	previousMaster := common.IsMasterNode
	common.IsMasterNode = true
	t.Cleanup(func() { common.IsMasterNode = previousMaster })
	db := model.DB
	require.NoError(t, db.Model(root).Update("role", common.RoleRootUser).Error)
	require.NoError(t, db.AutoMigrate(&model.CasbinRule{}, &model.AuthzRole{}, &model.AuthzUserRole{}, &model.AuthzState{}, &model.TopUp{}, &model.OfficialPaymentOrder{}, &model.InvoiceApplication{}))
	require.NoError(t, authz.Init(db))
	rootToken, _, err := service.IssueAccessToken(identity)
	require.NoError(t, err)
	pat := "employee-pat"
	employee := model.User{Username: "employee", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1, AffCode: "employee", AccessToken: &pat}
	require.NoError(t, db.Create(&employee).Error)
	oldSession, err := service.CreateLoginSession(employee.Id, "password", "127.0.0.1", "employee")
	require.NoError(t, err)
	router := gin.New()
	management := router.Group("/api/authz", middleware.RootAuth())
	management.GET("/roles", ListAuthorizationRoles)
	management.GET("/roles/:key/users", GetAuthorizationRoleMembers)
	management.GET("/users/:id/roles", GetUserAuthorizationRoles)
	writes := management.Group("", AuthorizationChangeProof)
	writes.POST("/roles", WriteAuthorizationRole)
	writes.PUT("/roles/:key", WriteAuthorizationRole)
	writes.POST("/roles/:key/clone", CloneAuthorizationRole)
	writes.DELETE("/roles/:key", DeleteAuthorizationRole)
	writes.PUT("/users/:id/roles", SetUserAuthorizationRoles)
	router.GET("/api/user/self", middleware.UserAuth(), GetSelf)
	router.GET("/api/user/topup/details/export", middleware.AdminAuth(), middleware.RequirePermission(authz.OrderExport), ExportTopUpDetails)
	router.GET("/api/user/invoice/admin/export", middleware.AdminAuth(), middleware.RequirePermission(authz.InvoiceExport), AdminExportInvoices)
	router.POST("/api/user/manage", middleware.AdminAuth(), middleware.RequireAnyPermission(authz.UserQuota, authz.UserStatus, authz.UserDelete), ManageUser)
	router.PUT("/api/user/", middleware.AdminAuth(), middleware.RequirePermission(authz.UserWrite), UpdateUser)
	write := func(method, path string, input any) *httptest.ResponseRecorder {
		t.Helper()
		body := ""
		if input != nil {
			encoded, err := common.Marshal(input)
			require.NoError(t, err)
			body = string(encoded)
		}
		context, err := common.Marshal(service.AuthorizationChangeContext{Method: method, Path: path, Body: body})
		require.NoError(t, err)
		proof := issueSecurityEnrollmentProof(t, identity, service.VerificationOperation{Scope: service.VerificationScopeAuthorizationChange, Context: context}, "password")
		return authorizationTestRequest(router, method, path, body, rootToken, proof)
	}
	assignPath := fmt.Sprintf("/api/authz/users/%d/roles", employee.Id)
	response := write("PUT", assignPath, gin.H{"role_keys": []string{authz.RoleFinance}})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, http.StatusUnauthorized, authorizationTestRequest(router, "GET", "/api/user/self", "", oldSession.AccessToken, "").Code)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "GET", "/api/authz/roles", "", pat, "").Code)
	for _, endpoint := range []struct{ method, path, body string }{
		{"POST", "/api/authz/roles", `{"name":"Unauthorized role"}`},
		{"PUT", "/api/authz/roles/finance", `{"name":"Unauthorized edit"}`},
		{"POST", "/api/authz/roles/finance/clone", `{"name":"Unauthorized copy"}`},
		{"DELETE", "/api/authz/roles/finance", ""},
		{"PUT", assignPath, `{"role_keys":["operations"]}`},
	} {
		response := authorizationTestRequest(router, endpoint.method, endpoint.path, endpoint.body, pat, "")
		assert.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
	}
	for _, endpoint := range []string{"/api/user/topup/details/export", "/api/user/invoice/admin/export"} {
		response := authorizationTestRequest(router, "GET", endpoint, "", pat, "")
		assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
		assert.Contains(t, response.Body.String(), `"success":true`)
	}
	for _, body := range []string{`{"id":1,"action":"add_quota","mode":"add","value":100}`, `{"id":1,"action":"disable"}`} {
		assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "POST", "/api/user/manage", body, pat, "").Code)
	}
	response = write("POST", "/api/authz/roles/finance/clone", gin.H{"name": "Finance copy"})
	var created struct{ Data authz.RoleDescriptor }
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &created))
	require.NotEmpty(t, created.Data.Key, response.Body.String())
	assert.True(t, created.Data.Grants["order"]["export"])
	response = write("PUT", assignPath, gin.H{"role_keys": []string{created.Data.Key, authz.RoleOperations}})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, authz.Can(employee.Id, common.RoleAdminUser, authz.UserEmail))
	assert.True(t, authz.Can(employee.Id, common.RoleAdminUser, authz.InvoiceReview))
	assert.False(t, authz.Can(employee.Id, common.RoleAdminUser, authz.UserQuota))
	assert.Equal(t, http.StatusConflict, write("DELETE", "/api/authz/roles/"+created.Data.Key, nil).Code)
	liveSession, err := service.CreateLoginSession(employee.Id, "password", "127.0.0.1", "employee")
	require.NoError(t, err)
	input := authz.RoleInput{Name: "Renamed finance", Enabled: true, Grants: created.Data.Grants}
	require.Equal(t, http.StatusOK, write("PUT", "/api/authz/roles/"+created.Data.Key, input).Code)
	assert.Equal(t, http.StatusOK, authorizationTestRequest(router, "GET", "/api/user/self", "", liveSession.AccessToken, "").Code)
	input.Enabled = false
	require.Equal(t, http.StatusOK, write("PUT", "/api/authz/roles/"+created.Data.Key, input).Code)
	assert.Equal(t, http.StatusUnauthorized, authorizationTestRequest(router, "GET", "/api/user/self", "", liveSession.AccessToken, "").Code)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "GET", "/api/user/topup/details/export", "", pat, "").Code)
	assert.True(t, authz.Can(employee.Id, common.RoleAdminUser, authz.OrderRead), "operations still grants view")
	require.Equal(t, http.StatusOK, write("PUT", assignPath, gin.H{"role_keys": []string{}}).Code)
	require.NoError(t, db.First(&employee, employee.Id).Error)
	assert.Equal(t, common.RoleCommonUser, employee.Role)
	assert.Equal(t, http.StatusOK, authorizationTestRequest(router, "GET", "/api/user/self", "", pat, "").Code)
	require.Equal(t, http.StatusOK, write("DELETE", "/api/authz/roles/"+created.Data.Key, nil).Code)
	assert.Equal(t, http.StatusBadRequest, write("PUT", assignPath, gin.H{"role_keys": []string{authz.BuiltInRoleRoot}}).Code)
	assert.Equal(t, http.StatusForbidden, write("PUT", "/api/authz/roles/admin", input).Code)
	legacy := fmt.Sprintf(`{"id":%d,"username":"employee","admin_permissions":{"order":{"read":true}}}`, employee.Id)
	assert.Equal(t, http.StatusBadRequest, authorizationTestRequest(router, "PUT", "/api/user/", legacy, rootToken, "").Code)
	var audits []model.AuditLog
	require.NoError(t, model.LOG_DB.Where("action LIKE ?", "authorization.%").Find(&audits).Error)
	require.NotEmpty(t, audits)
	encoded, err := common.Marshal(audits)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), "permissions_before")
	assert.Contains(t, string(encoded), "permissions_after")
	assert.NotContains(t, string(encoded), "enrollment-password")
	assert.NotContains(t, string(encoded), rootToken)
}

func TestAuthorizationDatabaseMigration(t *testing.T) {
	dialect := os.Getenv("TEST_MANAGE_USER_DIALECT")
	if dialect == "" {
		dialect = "sqlite"
	}
	for _, upgrade := range []bool{false, true} {
		t.Run(fmt.Sprintf("%s/upgrade=%v", dialect, upgrade), func(t *testing.T) {
			previousDB, previousLogDB := model.DB, model.LOG_DB
			previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
			previousMaster, previousSQLite, previousRedis := common.IsMasterNode, common.SQLitePath, common.RedisEnabled
			common.IsMasterNode, common.RedisEnabled = true, false
			t.Cleanup(func() {
				model.DB, model.LOG_DB = previousDB, previousLogDB
				common.SetDatabaseTypes(previousMain, previousLog)
				common.IsMasterNode, common.SQLitePath, common.RedisEnabled = previousMaster, previousSQLite, previousRedis
			})
			db, dsn := newAuditTestDatabase(t, dialect, os.Getenv("TEST_"+strings.ToUpper(dialect)+"_DSN"))
			t.Setenv("LOG_SQL_DSN", "")
			if dialect == "sqlite" {
				common.SQLitePath = dsn
				t.Setenv("SQL_DSN", "local")
			} else {
				t.Setenv("SQL_DSN", dsn)
			}
			if upgrade {
				if baselineImage := os.Getenv("TEST_AUTHZ_BASELINE_IMAGE"); baselineImage != "" {
					initializeReleasedAuthorizationDatabase(t, baselineImage, dialect, dsn)
					require.True(t, db.Migrator().HasTable(&model.AuthzRole{}))
					require.False(t, db.Migrator().HasTable(&model.AuthzUserRole{}), "the baseline must predate this migration")
				} else {
					// Fast regression path. Release verification sets TEST_AUTHZ_BASELINE_IMAGE
					// to also exercise a database created by the actual deployed binary.
					require.NoError(t, db.AutoMigrate(&model.User{}, &model.AuthzRole{}, &model.CasbinRule{}))
				}
				for _, id := range []int{1, 2, 3} {
					require.NoError(t, db.Create(&model.User{Id: id, Username: fmt.Sprintf("legacy-%d", id), AffCode: fmt.Sprintf("legacy-%d", id), Role: common.RoleAdminUser, AuthVersion: 1, Quota: 1234}).Error)
				}
				require.NoError(t, db.Create(&[]model.CasbinRule{
					{Ptype: "p", V0: authz.UserSubject(2), V1: "channel", V2: "read", V3: "deny"},
					{Ptype: "p", V0: authz.UserSubject(3), V1: "channel", V2: "read", V3: "allow", V4: "own"},
				}).Error)
			}
			var version string
			versionSQL := "SELECT version()"
			if dialect == "sqlite" {
				versionSQL = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(versionSQL).Scan(&version).Error)
			t.Logf("engine=%s version=%s upgrade=%v", dialect, version, upgrade)
			for attempt := range 2 {
				require.NoError(t, model.InitDB())
				opened := model.DB
				t.Cleanup(func() {
					connection, err := opened.DB()
					if err == nil {
						_ = connection.Close()
					}
				})
				require.NoError(t, model.InitLogDB())
				require.NoError(t, authz.Init(model.DB))
				if attempt == 0 {
					finance, err := authz.GetRole(authz.RoleFinance)
					require.NoError(t, err)
					_, _, err = authz.SaveRole(authz.RoleFinance, authz.RoleInput{Name: "Edited finance", Enabled: false, Grants: finance.Grants})
					require.NoError(t, err)
				}
			}
			finance, err := authz.GetRole(authz.RoleFinance)
			require.NoError(t, err)
			assert.Equal(t, "Edited finance", finance.Name)
			assert.False(t, finance.Enabled)
			if upgrade {
				assert.True(t, authz.Can(1, common.RoleAdminUser, authz.ChannelRead))
				assert.False(t, authz.Can(2, common.RoleAdminUser, authz.ChannelRead))
				assert.False(t, authz.Can(3, common.RoleAdminUser, authz.ChannelRead))
				keys, err := authz.AssignedRoleKeys(2)
				require.NoError(t, err)
				assert.Equal(t, []string{"legacy_admin_2"}, keys)
				var count int64
				require.NoError(t, model.DB.Model(&model.AuthzUserRole{}).Count(&count).Error)
				assert.EqualValues(t, 3, count)
				require.NoError(t, model.DB.Model(&model.CasbinRule{}).Where("v0 IN ?", []string{authz.UserSubject(2), authz.UserSubject(3)}).Count(&count).Error)
				assert.EqualValues(t, 2, count)
				var legacy model.User
				require.NoError(t, model.DB.First(&legacy, 2).Error)
				assert.Equal(t, 1234, legacy.Quota)
				require.Error(t, model.DB.Create(&model.AuthzUserRole{UserID: 2, RoleKey: "legacy_admin_2"}).Error, "duplicate assignment must be rejected")
			}
		})
	}
}

func initializeReleasedAuthorizationDatabase(t *testing.T, image, dialect, dsn string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	name := fmt.Sprintf("new-api-authz-baseline-%d", time.Now().UnixNano())
	args := []string{"run", "--detach", "--name", name, "--publish", "127.0.0.1::3000", "--env", "SESSION_SECRET=authorization-migration-test"}
	if dialect == "sqlite" {
		args = append(args, "--mount", "type=bind,source="+filepath.Dir(dsn)+",target=/data", "--env", "SQLITE_PATH=/data/"+filepath.Base(dsn))
	} else {
		args = append(args, "--env", "SQL_DSN="+strings.ReplaceAll(dsn, "127.0.0.1", "host.docker.internal"))
	}
	args = append(args, image)
	output, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	require.NoError(t, err, "start isolated baseline: %s", output)
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		_ = exec.CommandContext(cleanup, "docker", "rm", "--force", name).Run()
	})
	port, err := exec.CommandContext(ctx, "docker", "port", name, "3000/tcp").Output()
	require.NoError(t, err)
	client := &http.Client{Timeout: time.Second}
	var status struct {
		Success bool `json:"success"`
		Data    struct {
			Version string `json:"version"`
		} `json:"data"`
	}
	require.Eventually(t, func() bool {
		response, err := client.Get("http://" + strings.TrimSpace(string(port)) + "/api/status")
		if err != nil {
			return false
		}
		defer response.Body.Close()
		body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return err == nil && common.Unmarshal(body, &status) == nil && status.Success
	}, 60*time.Second, 250*time.Millisecond, "released server must finish initializing the isolated database")
	output, err = exec.CommandContext(ctx, "docker", "stop", "--time", "5", name).CombinedOutput()
	require.NoError(t, err, "stop baseline before upgrade: %s", output)
	t.Logf("released baseline image=%s version=%s", image, status.Data.Version)
}

func TestAuthorizationRollbackDoesNotPublishGrants(t *testing.T) {
	db := setupManageUserTestDB(t)
	user := model.User{Username: "rollback", Role: common.RoleCommonUser, AuthVersion: 1}
	require.NoError(t, db.Create(&user).Error)
	grantControllerRole(t, user.Id, authz.PermissionsMap{"order": {"read": true}})
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register("authorization:fail-user", func(tx *gorm.DB) {
		if tx.Statement.Table == "users" {
			tx.AddError(fmt.Errorf("cannot change employee"))
		}
	}))
	_, err := authz.AssignUserRoles(user.Id, []string{authz.RoleFinance})
	require.Error(t, err)
	assert.True(t, authz.Can(user.Id, common.RoleAdminUser, authz.OrderRead))
	assert.False(t, authz.Can(user.Id, common.RoleAdminUser, authz.OrderExport))
}

func TestAuthorizationRevocationIgnoresAnotherNodesIdentityCache(t *testing.T) {
	user, _ := setupSecurityEnrollmentTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Token{}))
	pat := "cross-node-pat"
	require.NoError(t, model.UpdateUserAccessToken(user.Id, pat))
	previousRedis, previousRDB := common.RedisEnabled, common.RDB
	serverA, serverB := miniredis.RunT(t), miniredis.RunT(t)
	clientA := redis.NewClient(&redis.Options{Addr: serverA.Addr()})
	clientB := redis.NewClient(&redis.Options{Addr: serverB.Addr()})
	common.RedisEnabled, common.RDB = true, clientB
	t.Cleanup(func() {
		common.RedisEnabled, common.RDB = previousRedis, previousRDB
		_ = clientA.Close()
		_ = clientB.Close()
	})
	oldSession, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "node-b")
	require.NoError(t, err)
	require.NoError(t, model.PublishUserAuthCache(user.Id))
	router := gin.New()
	identityResponse := func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"role": c.GetInt("role")}) }
	router.GET("/self", middleware.UserAuth(), identityResponse)
	router.GET("/optional", middleware.TryUserAuth(), identityResponse)
	router.GET("/token-or-user", middleware.TokenOrUserAuth(), identityResponse)
	router.GET("/orders", middleware.AdminAuth(), middleware.RequirePermission(authz.OrderRead), identityResponse)
	for _, path := range []string{"/self", "/optional", "/token-or-user"} {
		assert.Equal(t, http.StatusOK, authorizationTestRequest(router, "GET", path, "", oldSession.AccessToken, "").Code)
	}
	common.RDB = clientA
	apiToken := model.Token{UserId: user.Id, Key: "cross-node-relay-key", Status: common.TokenStatusEnabled}
	require.NoError(t, model.DB.Create(&apiToken).Error)
	cacheKey := "token:" + common.GenerateHMAC(apiToken.Key)
	serverA.HSet(cacheKey, "Id", fmt.Sprint(apiToken.Id), "UserId", fmt.Sprint(user.Id))
	grantControllerRole(t, user.Id, authz.PermissionsMap{"order": {"read": true}})
	assert.False(t, serverA.Exists(cacheKey), "role changes invalidate cached API credentials using the stored token key")
	common.RDB = clientB
	assert.Equal(t, "1", serverB.HGet(fmt.Sprintf("user:%d", user.Id), "Role"), "node B still has the customer identity")
	for _, path := range []string{"/self", "/optional", "/token-or-user", "/orders"} {
		assert.Equal(t, http.StatusUnauthorized, authorizationTestRequest(router, "GET", path, "", oldSession.AccessToken, "").Code, path)
	}
	assert.Equal(t, http.StatusOK, authorizationTestRequest(router, "GET", "/orders", "", pat, "").Code, "PAT uses the authoritative new staff identity")
	common.RDB = clientA
	liveSession, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "node-a")
	require.NoError(t, err)
	common.RDB = clientB
	assert.Equal(t, http.StatusOK, authorizationTestRequest(router, "GET", "/orders", "", liveSession.AccessToken, "").Code)
	require.NoError(t, model.PublishUserAuthCache(user.Id))
	common.RDB = clientA
	_, err = authz.AssignUserRoles(user.Id, []string{})
	require.NoError(t, err)
	common.RDB = clientB
	assert.Equal(t, "10", serverB.HGet(fmt.Sprintf("user:%d", user.Id), "Role"), "node B still has the staff identity")
	assert.Equal(t, http.StatusUnauthorized, authorizationTestRequest(router, "GET", "/orders", "", liveSession.AccessToken, "").Code)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "GET", "/orders", "", pat, "").Code)
	assert.Contains(t, authorizationTestRequest(router, "GET", "/optional", "", pat, "").Body.String(), `"role":1`)
}

func TestAuthorizationSeparatesRedemptionEditingFromIssuingValue(t *testing.T) {
	operator, _ := setupSecurityEnrollmentTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Redemption{}))
	grantControllerRole(t, operator.Id, authz.PermissionsMap{"redemption": {"read": true, "write": true}})
	pat := "redemption-editor-pat"
	require.NoError(t, model.UpdateUserAccessToken(operator.Id, pat))
	code := model.Redemption{Name: "Old label", Key: "redemption-authz-code", Quota: 500000, Status: common.RedemptionCodeStatusEnabled}
	require.NoError(t, model.DB.Create(&code).Error)
	router := gin.New()
	router.PUT("/redemptions", middleware.AdminAuth(), middleware.RequirePermission(authz.RedemptionWrite), UpdateRedemption)
	body := fmt.Sprintf(`{"id":%d,"name":"New label","quota":500000}`, code.Id)
	assert.Equal(t, http.StatusOK, authorizationTestRequest(router, "PUT", "/redemptions", body, pat, "").Code)
	assert.Equal(t, http.StatusOK, authorizationTestRequest(router, "PUT", "/redemptions", body, pat, "").Code, "saving unchanged values is idempotent on every database")
	statusBody := fmt.Sprintf(`{"id":%d,"status":%d}`, code.Id, common.RedemptionCodeStatusEnabled)
	assert.Equal(t, http.StatusOK, authorizationTestRequest(router, "PUT", "/redemptions?status_only=true", statusBody, pat, "").Code, "saving unchanged status is idempotent")
	body = fmt.Sprintf(`{"id":%d,"name":"New label","quota":1000000}`, code.Id)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "PUT", "/redemptions", body, pat, "").Code)
	require.NoError(t, model.DB.Model(&code).Updates(map[string]any{"status": common.RedemptionCodeStatusUsed, "redeemed_time": 100, "used_user_id": 7}).Error)
	for _, status := range []int{common.RedemptionCodeStatusEnabled, common.RedemptionCodeStatusDisabled} {
		body = fmt.Sprintf(`{"id":%d,"status":%d}`, code.Id, status)
		assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "PUT", "/redemptions?status_only=true", body, pat, "").Code)
	}
	require.NoError(t, model.DB.First(&code, code.Id).Error)
	assert.Equal(t, "New label", code.Name)
	assert.Equal(t, 500000, code.Quota)
	assert.Equal(t, common.RedemptionCodeStatusUsed, code.Status)
}

func TestAuthorizationRoleMemberCountsExcludeDeletedAccounts(t *testing.T) {
	for _, hardDelete := range []bool{false, true} {
		t.Run(fmt.Sprintf("hard-delete=%t", hardDelete), func(t *testing.T) {
			user, _ := setupSecurityEnrollmentTest(t)
			grantControllerRole(t, user.Id, authz.PermissionsMap{"order": {"read": true}})
			keys, err := authz.AssignedRoleKeys(user.Id)
			require.NoError(t, err)
			require.Len(t, keys, 1)
			role, err := authz.GetRole(keys[0])
			require.NoError(t, err)
			require.Equal(t, 1, role.MemberCount)
			query := model.DB
			if hardDelete {
				query = query.Unscoped()
			}
			require.NoError(t, query.Delete(user).Error)
			roles, err := authz.ListRoles()
			require.NoError(t, err)
			for _, listed := range roles {
				if listed.Key == keys[0] {
					assert.Zero(t, listed.MemberCount, "the list must immediately allow deleting an unused role")
				}
			}
			role, err = authz.GetRole(keys[0])
			require.NoError(t, err)
			assert.Zero(t, role.MemberCount)
			members, err := authz.RoleMembers(keys[0])
			require.NoError(t, err)
			assert.Empty(t, members)
			_, err = authz.DeleteRole(keys[0])
			require.NoError(t, err)
		})
	}
}

func TestAuthorizationSubscriptionMutationsOnlyManageCustomers(t *testing.T) {
	operator, _ := setupSecurityEnrollmentTest(t)
	confirmPaymentComplianceForTest(t)
	db := model.DB
	require.NoError(t, db.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}))
	grantControllerRole(t, operator.Id, authz.PermissionsMap{"subscription": {"read": true, "grant": true, "reset": true, "revoke": true}})
	pat := "subscription-operator-pat"
	require.NoError(t, model.UpdateUserAccessToken(operator.Id, pat))
	plan := model.SubscriptionPlan{Title: "Authorization test plan", Enabled: true, DurationUnit: "month", DurationValue: 1, TotalAmount: 1000, QuotaResetPeriod: "daily"}
	require.NoError(t, db.Create(&plan).Error)
	t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
	router := gin.New()
	admin := router.Group("/subscriptions", middleware.AdminAuth())
	admin.POST("/bind", middleware.RequirePermission(authz.SubscriptionGrant), AdminBindSubscription)
	admin.POST("/users/:id", middleware.RequirePermission(authz.SubscriptionGrant), AdminCreateUserSubscription)
	admin.POST("/users/:id/reset", middleware.RequirePermission(authz.SubscriptionReset), AdminResetUserSubscriptionsByPlan)
	admin.POST("/plans/:id/reset", middleware.RequirePermission(authz.SubscriptionReset), AdminResetPlanSubscriptions)
	admin.POST("/:id/invalidate", middleware.RequirePermission(authz.SubscriptionRevoke), AdminInvalidateUserSubscription)
	admin.DELETE("/:id", middleware.RequirePermission(authz.SubscriptionRevoke), AdminDeleteUserSubscription)
	var subscriptions []model.UserSubscription
	for _, role := range []int{common.RoleCommonUser, common.RoleAdminUser, common.RoleRootUser} {
		target := model.User{Username: fmt.Sprintf("subscription-target-%d", role), AffCode: fmt.Sprintf("target-%d", role), Role: role, AuthVersion: 1, Status: common.UserStatusEnabled}
		require.NoError(t, db.Create(&target).Error)
		sub := model.UserSubscription{UserId: target.Id, PlanId: plan.Id, AmountTotal: 1000, AmountUsed: 250, Status: "active", EndTime: common.GetTimestamp() + 86400}
		require.NoError(t, db.Create(&sub).Error)
		subscriptions = append(subscriptions, sub)
		if role == common.RoleCommonUser {
			continue
		}
		for _, request := range []struct{ method, path, body string }{
			{"POST", "/subscriptions/bind", fmt.Sprintf(`{"user_id":%d,"plan_id":%d}`, target.Id, plan.Id)},
			{"POST", fmt.Sprintf("/subscriptions/users/%d", target.Id), fmt.Sprintf(`{"plan_id":%d}`, plan.Id)},
			{"POST", fmt.Sprintf("/subscriptions/users/%d/reset", target.Id), fmt.Sprintf(`{"plan_id":%d}`, plan.Id)},
			{"POST", fmt.Sprintf("/subscriptions/%d/invalidate", sub.Id), `{}`},
			{"DELETE", fmt.Sprintf("/subscriptions/%d", sub.Id), `{}`},
		} {
			response := authorizationTestRequest(router, request.method, request.path, request.body, pat, "")
			assert.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
		}
	}
	response := authorizationTestRequest(router, "POST", fmt.Sprintf("/subscriptions/plans/%d/reset", plan.Id), `{}`, pat, "")
	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	for i, sub := range subscriptions {
		require.NoError(t, db.First(&sub, sub.Id).Error)
		if i == 0 {
			assert.Zero(t, sub.AmountUsed, "batch reset includes ordinary customers")
		} else {
			assert.EqualValues(t, 250, sub.AmountUsed, "batch reset excludes staff and root")
		}
		assert.Equal(t, "active", sub.Status)
	}
}

func TestAuthorizationConcurrentSubscriptionResets(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}))
	user := model.User{Username: "reset-customer", Role: common.RoleCommonUser, AffCode: "reset-customer"}
	require.NoError(t, db.Create(&user).Error)
	plan := model.SubscriptionPlan{Title: "Concurrent reset", TotalAmount: 1000, QuotaResetPeriod: "daily"}
	require.NoError(t, db.Create(&plan).Error)
	model.InvalidateSubscriptionPlanCache(plan.Id)
	t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
	now := common.GetTimestamp()
	subscription := model.UserSubscription{UserId: user.Id, PlanId: plan.Id, Status: "active", EndTime: now + 86400, AmountTotal: 1000, AmountUsed: 250, LastResetTime: now - 3600, NextResetTime: now + 3600}
	require.NoError(t, db.Create(&subscription).Error)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	model.DB = db.WithContext(ctx)
	firstLocked := make(chan string, 1)
	var firstTable string
	if db.Dialector.Name() == "sqlite" {
		// SQLite serializes the two write transactions on its single connection.
		sqlDB.SetMaxOpenConns(1)
	} else {
		sqlDB.SetMaxOpenConns(4)
		resumeSingle := make(chan struct{})
		resume := sync.OnceFunc(func() { close(resumeSingle) })
		defer resume()
		var firstRead, secondRead atomic.Bool
		require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:concurrent_reset_before", func(tx *gorm.DB) {
			if _, locking := tx.Statement.Clauses["FOR"]; !locking || !firstRead.Load() || !secondRead.CompareAndSwap(false, true) {
				return
			}
			// With the same first lock, allow the first transaction to finish
			// while the second waits for it. Reversed orders can hold both locks.
			if firstTable == "user_subscriptions" {
				resume()
			}
		}))
		require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:concurrent_reset_after", func(tx *gorm.DB) {
			if _, locking := tx.Statement.Clauses["FOR"]; !locking {
				return
			}
			if tx.Error != nil {
				resume()
				return
			}
			if firstRead.CompareAndSwap(false, true) {
				firstLocked <- tx.Statement.Table
				select {
				case <-resumeSingle:
				case <-ctx.Done():
					_ = tx.AddError(ctx.Err())
				}
				return
			}
			resume()
		}))
		t.Cleanup(func() {
			_ = db.Callback().Query().Remove("test:concurrent_reset_before")
			_ = db.Callback().Query().Remove("test:concurrent_reset_after")
		})
	}
	type outcome struct {
		name   string
		result *model.SubscriptionResetResult
		err    error
	}
	completed := make(chan outcome, 2)
	go func() {
		result, err := model.AdminResetUserSubscriptionsByPlan(user.Id, plan.Id, false, common.RoleAdminUser)
		completed <- outcome{"one customer", result, err}
	}()
	if db.Dialector.Name() != "sqlite" {
		select {
		case firstTable = <-firstLocked:
		case result := <-completed:
			require.NoError(t, result.err)
			t.Fatal("reset completed before the concurrent request could start")
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	go func() {
		result, err := model.AdminResetPlanSubscriptions(plan.Id, false, common.RoleAdminUser)
		completed <- outcome{"whole plan", result, err}
	}()
	for range 2 {
		result := <-completed
		if assert.NoError(t, result.err, result.name) && assert.NotNil(t, result.result) {
			assert.Equal(t, 1, result.result.ResetCount, result.name)
			assert.Equal(t, []int{user.Id}, result.result.AffectedUserIds, result.name)
		}
	}
	var updated model.UserSubscription
	require.NoError(t, db.First(&updated, subscription.Id).Error)
	assert.Zero(t, updated.AmountUsed)
	assert.Equal(t, subscription.AmountTotal, updated.AmountTotal)
	assert.Equal(t, subscription.LastResetTime, updated.LastResetTime)
	assert.Equal(t, subscription.NextResetTime, updated.NextResetTime)
}

func TestAuthorizationInvoiceDownloadAllowsOwnerOrExplicitInvoiceView(t *testing.T) {
	owner, _ := setupSecurityEnrollmentTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.InvoiceApplication{}, &model.InvoiceFile{}))
	ownerPAT := "invoice-owner-pat"
	require.NoError(t, model.UpdateUserAccessToken(owner.Id, ownerPAT))
	employeePAT := "invoice-employee-pat"
	employee := model.User{Username: "invoice-employee", Role: common.RoleCommonUser, AuthVersion: 1, Status: common.UserStatusEnabled, AccessToken: &employeePAT, AffCode: "invoice-employee"}
	require.NoError(t, model.DB.Create(&employee).Error)
	grantControllerRole(t, employee.Id, authz.PermissionsMap{"order": {"read": true}})
	application := model.InvoiceApplication{UserID: owner.Id, Status: model.InvoiceApproved, FileName: "invoice.pdf"}
	require.NoError(t, model.DB.Create(&application).Error)
	file := model.InvoiceFile{ID: application.ID, ContentType: "application/pdf", Data: []byte("%PDF-test-invoice-content")}
	require.NoError(t, model.DB.Create(&file).Error)
	router := gin.New()
	router.GET("/invoices/:id/file", middleware.UserAuth(), GetInvoiceFile)
	path := fmt.Sprintf("/invoices/%d/file", application.ID)
	denied := authorizationTestRequest(router, "GET", path, "", employeePAT, "")
	assert.Empty(t, denied.Header().Get("Content-Disposition"))
	assert.NotContains(t, denied.Body.String(), string(file.Data))
	assert.Contains(t, denied.Body.String(), `"success":false`)
	response := authorizationTestRequest(router, "GET", path, "", ownerPAT, "")
	assert.Equal(t, string(file.Data), response.Body.String())
	assert.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
	_, err := authz.AssignUserRoles(employee.Id, []string{authz.RoleFinance})
	require.NoError(t, err)
	response = authorizationTestRequest(router, "GET", path, "", employeePAT, "")
	assert.Equal(t, string(file.Data), response.Body.String())
}

func TestAuthorizationSpecificChannelRequiresChannelOperation(t *testing.T) {
	user, _ := setupSecurityEnrollmentTest(t)
	grantControllerRole(t, user.Id, authz.PermissionsMap{"order": {"read": true}})
	token := &model.Token{UserId: user.Id, Name: "own API key", Group: "default"}
	for _, permission := range []bool{false, true, false} {
		grants := authz.PermissionsMap{"order": {"read": true}}
		if permission {
			grants["channel"] = map[string]bool{"operate": true}
		}
		grantControllerRole(t, user.Id, grants)
		response := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(response)
		ctx.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
		err := middleware.SetupContextForToken(ctx, token, "own-api-key", "17")
		if !permission {
			assert.Error(t, err)
			assert.Equal(t, http.StatusForbidden, response.Code)
			assert.Empty(t, service.GetChannelConstraints(ctx).Pins)
			continue
		}
		require.NoError(t, err)
		require.Len(t, service.GetChannelConstraints(ctx).Pins, 1)
		assert.Equal(t, 17, service.GetChannelConstraints(ctx).Pins[0].ChannelId)
	}
}

func TestAuthorizationChannelNotificationsRequireCurrentViewPermission(t *testing.T) {
	user, _ := setupSecurityEnrollmentTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Token{}))
	grantControllerRole(t, user.Id, authz.PermissionsMap{"order": {"read": true}})
	var deliveries atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deliveries.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	previousFetch := *system_setting.GetFetchSetting()
	previousWorker := system_setting.WorkerUrl
	previousLimit, previousDuration := constant.NotifyLimitCount, constant.NotificationLimitDurationMinute
	constant.NotifyLimitCount, constant.NotificationLimitDurationMinute = 10, 60
	system_setting.WorkerUrl = ""
	system_setting.GetFetchSetting().EnableSSRFProtection = true
	system_setting.GetFetchSetting().AllowPrivateIp = true
	system_setting.GetFetchSetting().AllowedPorts = []string{"1-65535"}
	service.InitHttpClient()
	previousRedis, previousRDB := common.RedisEnabled, common.RDB
	redisServer := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	common.RedisEnabled, common.RDB = true, client
	t.Cleanup(func() {
		*system_setting.GetFetchSetting() = previousFetch
		system_setting.WorkerUrl = previousWorker
		constant.NotifyLimitCount, constant.NotificationLimitDurationMinute = previousLimit, previousDuration
		common.RedisEnabled, common.RDB = previousRedis, previousRDB
		_ = client.Close()
	})
	settings := user.GetSetting()
	settings.UpstreamModelUpdateNotifyEnabled = true
	settings.NotifyType, settings.WebhookUrl = "webhook", server.URL
	encoded, err := common.Marshal(settings)
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(user).Update("setting", string(encoded)).Error)
	service.NotifyUpstreamModelUpdateWatchers("Models changed", "Channel details")
	assert.Zero(t, deliveries.Load(), "an opted-in finance employee cannot receive channel data")
	grantControllerRole(t, user.Id, authz.PermissionsMap{"channel": {"read": true}})
	service.NotifyUpstreamModelUpdateWatchers("Models changed", "Channel details")
	assert.EqualValues(t, 1, deliveries.Load())
	grantControllerRole(t, user.Id, authz.PermissionsMap{"order": {"read": true}})
	service.NotifyUpstreamModelUpdateWatchers("Models changed", "Channel details")
	assert.EqualValues(t, 1, deliveries.Load(), "removing channel access immediately stops further notifications")
	pat := "notification-settings-pat"
	require.NoError(t, model.UpdateUserAccessToken(user.Id, pat))
	router := gin.New()
	router.PUT("/settings", middleware.UserAuth(), UpdateUserSetting)
	response := authorizationTestRequest(router, "PUT", "/settings", `{"notify_type":"email","quota_warning_threshold":500000,"upstream_model_update_notify_enabled":true}`, pat, "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `"success":true`)
	require.NoError(t, model.DB.First(user, user.Id).Error)
	assert.False(t, user.GetSetting().UpstreamModelUpdateNotifyEnabled, "a forged preference cannot restore channel notifications")
}

func TestAuthorizationUserEditingCannotChangeFundsIdentityOrCredentials(t *testing.T) {
	operator, _ := setupSecurityEnrollmentTest(t)
	grantControllerRole(t, operator.Id, authz.PermissionsMap{"user": {"read": true, "write": true}})
	pat, customerPAT := "profile-editor-pat", "customer-original-pat-1234567890"
	require.NoError(t, model.UpdateUserAccessToken(operator.Id, pat))
	customer := model.User{Username: "customer", DisplayName: "Customer", Group: "default", AffCode: "customer", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1, Quota: 500, Password: "original-hash", Email: "owner@example.com", AccessToken: &customerPAT}
	require.NoError(t, model.DB.Create(&customer).Error)
	router := gin.New()
	router.PUT("/users", middleware.AdminAuth(), middleware.RequirePermission(authz.UserWrite), UpdateUser)
	router.POST("/users", middleware.AdminAuth(), middleware.RequirePermission(authz.UserWrite), CreateUser)
	body := fmt.Sprintf(`{"id":%d,"username":"customer","display_name":"Updated label","group":"default","quota":900000,"status":2,"access_token":"injected-pat","email":"attacker@example.com","auth_version":100}`, customer.Id)
	response := authorizationTestRequest(router, "PUT", "/users", body, pat, "")
	assert.Contains(t, response.Body.String(), `"success":true`)
	for _, forbidden := range []string{`"password":"replacement-password"`, `"role":100`, fmt.Sprintf(`"inviter_id":%d`, operator.Id)} {
		body = fmt.Sprintf(`{"id":%d,"username":"customer","group":"default",%s}`, customer.Id, forbidden)
		response = authorizationTestRequest(router, "PUT", "/users", body, pat, "")
		assert.Contains(t, response.Body.String(), `"success":false`, forbidden)
	}
	for _, method := range []string{"PUT", "POST"} {
		for _, legacy := range []string{"null", "{}"} {
			body = fmt.Sprintf(`{"id":%d,"username":"legacy-attempt","password":"valid-password","group":"default","role":1,"admin_permissions":%s}`, customer.Id, legacy)
			response = authorizationTestRequest(router, method, "/users", body, pat, "")
			assert.Equal(t, http.StatusBadRequest, response.Code, "%s admin_permissions=%s: %s", method, legacy, response.Body.String())
			assert.Contains(t, response.Body.String(), "AUTHZ_INVALID_INPUT")
		}
	}
	require.NoError(t, model.DB.First(&customer, customer.Id).Error)
	assert.Equal(t, "Updated label", customer.DisplayName)
	assert.Equal(t, 500, customer.Quota)
	assert.Equal(t, common.RoleCommonUser, customer.Role)
	assert.Equal(t, common.UserStatusEnabled, customer.Status)
	assert.Equal(t, "original-hash", customer.Password)
	assert.Equal(t, "owner@example.com", customer.Email)
	assert.Equal(t, customerPAT, customer.GetAccessToken())
	assert.EqualValues(t, 1, customer.AuthVersion)
	assert.Zero(t, customer.InviterId)
}

func TestAuthorizationUserListsIncludeAssignedRoles(t *testing.T) {
	root, identity := setupSecurityEnrollmentTest(t)
	previousMaster := common.IsMasterNode
	common.IsMasterNode = true
	t.Cleanup(func() { common.IsMasterNode = previousMaster })
	db := model.DB
	require.NoError(t, db.Model(root).Update("role", common.RoleRootUser).Error)
	require.NoError(t, model.PublishUserAuthCache(root.Id))
	require.NoError(t, db.AutoMigrate(&model.CasbinRule{}, &model.AuthzRole{}, &model.AuthzUserRole{}, &model.AuthzState{}, &model.UserOAuthBinding{}, &model.CustomOAuthProvider{}))
	require.NoError(t, authz.Init(db))
	rootToken, _, err := service.IssueAccessToken(identity)
	require.NoError(t, err)
	pat := "role-list-employee-pat"
	employee := model.User{Username: "role-list-employee", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1, AffCode: "employee", AccessToken: &pat}
	customer := model.User{Username: "role-list-customer", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1, AffCode: "customer"}
	require.NoError(t, db.Create(&employee).Error)
	require.NoError(t, db.Create(&customer).Error)
	router := gin.New()
	router.GET("/api/user/", middleware.AdminAuth(), middleware.RequirePermission(authz.UserRead), GetAllUsers)
	router.GET("/api/user/search", middleware.AdminAuth(), middleware.RequirePermission(authz.UserRead), SearchUsers)
	type listedUser struct {
		ID    int                 `json:"id"`
		Role  int                 `json:"role"`
		Roles []authz.RoleSummary `json:"roles"`
	}
	read := func(path, token string, total int) []listedUser {
		t.Helper()
		response := authorizationTestRequest(router, "GET", path, "", token, "")
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var body struct {
			Success bool
			Data    struct {
				Items []listedUser
				Total int
			}
		}
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
		require.True(t, body.Success, response.Body.String())
		assert.Equal(t, total, body.Data.Total)
		return body.Data.Items
	}
	for _, user := range read("/api/user/?page_size=20", rootToken, 3) {
		if user.ID == root.Id {
			assert.Equal(t, common.RoleRootUser, user.Role)
			assert.Equal(t, []authz.RoleSummary{{Key: authz.BuiltInRoleRoot, Name: "Root", Enabled: true}}, user.Roles)
		} else {
			assert.Equal(t, []authz.RoleSummary{}, user.Roles)
		}
	}
	search := "/api/user/search?keyword=role-list-employee&role=10"
	for _, test := range []struct {
		name  string
		keys  []string
		roles []authz.RoleSummary
	}{
		{"finance", []string{authz.RoleFinance}, []authz.RoleSummary{{Key: authz.RoleFinance, Name: "Finance", Enabled: true}}},
		{"operations", []string{authz.RoleOperations}, []authz.RoleSummary{{Key: authz.RoleOperations, Name: "Operations", Enabled: true}}},
		{"multiple roles", []string{authz.RoleFinance, authz.RoleOperations}, []authz.RoleSummary{{Key: authz.RoleFinance, Name: "Finance", Enabled: true}, {Key: authz.RoleOperations, Name: "Operations", Enabled: true}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := authz.AssignUserRoles(employee.Id, test.keys)
			require.NoError(t, err)
			for _, path := range []string{"/api/user/?page_size=20", search} {
				total := 3
				if path == search {
					total = 1
				}
				users := read(path, rootToken, total)
				found := false
				for _, user := range users {
					if user.ID != employee.Id {
						continue
					}
					found = true
					assert.Equal(t, common.RoleAdminUser, user.Role)
					assert.Equal(t, test.roles, user.Roles)
				}
				assert.True(t, found, "assigned employee must remain visible")
			}
			if test.name == "finance" {
				assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "GET", "/api/user/", "", pat, "").Code)
			} else {
				users := read("/api/user/", pat, 1)
				require.Len(t, users, 1)
				assert.Equal(t, customer.Id, users[0].ID)
				assert.Equal(t, []authz.RoleSummary{}, users[0].Roles)
			}
		})
	}
	key, _, err := authz.SaveRole("", authz.RoleInput{Name: "Custom accounting", Enabled: true, Grants: authz.PermissionsMap{"order": {"read": true}}})
	require.NoError(t, err)
	_, err = authz.AssignUserRoles(employee.Id, []string{key})
	require.NoError(t, err)
	users := read(search, rootToken, 1)
	require.Len(t, users, 1)
	assert.Equal(t, []authz.RoleSummary{{Key: key, Name: "Custom accounting", Enabled: true}}, users[0].Roles)
	_, _, err = authz.SaveRole(key, authz.RoleInput{Name: "Renamed accounting", Enabled: false, Grants: authz.PermissionsMap{"order": {"read": true}}})
	require.NoError(t, err)
	users = read(search, rootToken, 1)
	require.Len(t, users, 1)
	assert.Equal(t, []authz.RoleSummary{{Key: key, Name: "Renamed accounting", Enabled: false}}, users[0].Roles)
	_, err = authz.AssignUserRoles(employee.Id, []string{})
	require.NoError(t, err)
	users = read("/api/user/search?keyword=role-list-employee", rootToken, 1)
	require.Len(t, users, 1)
	assert.Equal(t, common.RoleCommonUser, users[0].Role)
	assert.Equal(t, []authz.RoleSummary{}, users[0].Roles)
}

func TestAgentFinanceProofAndDataIsolation(t *testing.T) {
	user, identity := setupSecurityEnrollmentTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.AgentCommission{}))
	own := model.AgentCommission{TopUpID: 1, UserID: user.Id, AmountCents: 100, Status: "pending"}
	other := model.AgentCommission{TopUpID: 2, UserID: user.Id + 1, AmountCents: 999, Status: "pending"}
	require.NoError(t, model.DB.Create(&own).Error)
	require.NoError(t, model.DB.Create(&other).Error)
	token, _, err := service.IssueAccessToken(identity)
	require.NoError(t, err)
	router := gin.New()
	writes := 0
	router.GET("/api/user/agent/commissions", middleware.UserAuth(), AgentSessionOnly, GetAgentCommissions)
	router.POST("/api/user/agent/withdrawals", middleware.UserAuth(), AgentSessionOnly, func(c *gin.Context) { writes++; c.Status(http.StatusOK) })
	response := authorizationTestRequest(router, "GET", fmt.Sprintf("/api/user/agent/commissions?user_id=%d", other.UserID), "", token, "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var page struct {
		Data struct {
			Items []model.AgentCommission `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &page))
	require.Len(t, page.Data.Items, 1)
	assert.Equal(t, user.Id, page.Data.Items[0].UserID)
	path, body := "/api/user/agent/withdrawals", `{"amount_cents":10000,"request_key":"secure-agent-test"}`
	hash := sha256.Sum256([]byte(body))
	context, err := common.Marshal(service.AgentFinanceContext{Method: "POST", Path: path, BodyHash: hex.EncodeToString(hash[:])})
	require.NoError(t, err)
	operation := service.VerificationOperation{Scope: service.VerificationScopeAgentFinance, Context: context}
	proof := issueSecurityEnrollmentProof(t, identity, operation, "password")
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "POST", path, body, token, "").Code)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "POST", path, body+" ", token, proof).Code)
	for _, test := range []struct{ header, value string }{{"Origin", "https://evil.example"}, {"Content-Type", "text/plain"}, {"Content-Type", "application/json-evil"}, {"Sec-Fetch-Site", "cross-site"}} {
		request := httptest.NewRequest("POST", path, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-Security-Proof", proof)
		request.Header.Set(test.header, test.value)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		assert.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
	}
	assert.Equal(t, http.StatusOK, authorizationTestRequest(router, "POST", path, body, token, proof).Code)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "POST", path, body, token, proof).Code)
	assert.Equal(t, 1, writes)
	expired := issueSecurityEnrollmentProof(t, identity, operation, "password")
	require.NoError(t, model.DB.Model(&model.AuthFlow{}).Where("user_id = ?", user.Id).Update("expires_at", time.Now().Add(-time.Second)).Error)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "POST", path, body, token, expired).Code)
	require.NoError(t, model.UpdateUserAccessToken(user.Id, "agent-pat"))
	assert.NotEqual(t, http.StatusOK, authorizationTestRequest(router, "POST", path, body, "agent-pat", proof).Code)
	requirements, err := service.GetVerificationRequirements(identity, service.VerificationScopeAgentFinance)
	require.NoError(t, err)
	require.NotEmpty(t, requirements.Methods)
	for _, method := range requirements.Methods {
		assert.NotEqual(t, service.VerificationMethodSession, method.Method)
	}
}

func TestAgentFinanceWithdrawalDetailVisibility(t *testing.T) {
	user, identity := setupSecurityEnrollmentTest(t)
	t.Setenv("CRYPTO_SECRET", "agent-detail-test-key")
	require.NoError(t, model.DB.AutoMigrate(&model.AgentMember{}, &model.AgentBankCard{}, &model.AgentWithdrawal{}, &model.AgentOperation{}))
	require.NoError(t, model.DB.Create(&model.AgentMember{UserID: user.Id}).Error)
	bank := model.AgentBankDetails{AccountName: "张三", BankName: "测试银行", CardNumber: "6222000000001234"}
	require.NoError(t, model.SaveAgentBank(user.Id, bank))
	var card model.AgentBankCard
	require.NoError(t, model.DB.First(&card, user.Id).Error)
	withdrawal := model.AgentWithdrawal{UserID: user.Id, RequestKey: "agent-detail-request", AmountCents: 10000, NetCents: 10000, Status: "approved", EncryptedBank: card.EncryptedDetails}
	require.NoError(t, model.DB.Create(&withdrawal).Error)
	require.NoError(t, model.DB.Create(&model.AgentOperation{Kind: "withdrawal_applied", ReferenceID: withdrawal.ID, ActorID: user.Id, Detail: "pending_review"}).Error)
	require.NoError(t, model.DB.Create(&model.AgentOperation{Kind: "withdrawal_approved", ReferenceID: withdrawal.ID, ActorID: user.Id, Detail: "approved"}).Error)
	token, _, err := service.IssueAccessToken(identity)
	require.NoError(t, err)
	for _, permission := range []struct {
		name      string
		read, pay bool
	}{{"read_only", true, false}, {"payer", true, true}, {"unauthorized", false, false}} {
		t.Run(permission.name, func(t *testing.T) {
			router := gin.New()
			router.Use(middleware.UserAuth(), AgentSessionOnly, func(c *gin.Context) {
				c.Set("authorization_subject", &authz.Subject{Permissions: authz.PermissionsMap{"withdrawal": {authz.ActionRead: permission.read, authz.ActionPay: permission.pay}}})
			})
			router.GET("/api/withdrawal/admin/:id", middleware.RequirePermission(authz.WithdrawalRead), AdminGetAgentWithdrawal)
			response := authorizationTestRequest(router, "GET", fmt.Sprintf("/api/withdrawal/admin/%d", withdrawal.ID), "", token, "")
			if !permission.read {
				assert.Equal(t, http.StatusForbidden, response.Code)
				assert.NotContains(t, response.Body.String(), bank.CardNumber)
				return
			}
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var result struct {
				Data struct {
					Withdrawal agentWithdrawalResponse `json:"withdrawal"`
					Operations []model.AgentOperation  `json:"operations"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
			require.Len(t, result.Data.Operations, 2)
			assert.Equal(t, "withdrawal_applied", result.Data.Operations[0].Kind)
			assert.Equal(t, "withdrawal_approved", result.Data.Operations[1].Kind)
			if permission.pay {
				assert.Equal(t, bank, result.Data.Withdrawal.AgentBankDetails)
			} else {
				assert.Equal(t, model.MaskAgentBank(bank), result.Data.Withdrawal.AgentBankDetails)
				assert.NotContains(t, response.Body.String(), bank.CardNumber)
			}
			assert.NotContains(t, response.Body.String(), card.EncryptedDetails)
		})
	}
}

func TestAgentFinanceSettingsRequiresBoundProof(t *testing.T) {
	user, identity := setupSecurityEnrollmentTest(t)
	require.NoError(t, model.DB.Model(user).Update("role", common.RoleRootUser).Error)
	require.NoError(t, model.PublishUserAuthCache(user.Id))
	previous, options := setting.GetAgentSetting(), common.OptionMap
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateAgentSetting(common.GetJsonString(previous)))
		common.OptionMap = options
	})
	common.OptionMap = map[string]string{}
	token, _, err := service.IssueAccessToken(identity)
	require.NoError(t, err)
	router := gin.New()
	router.PUT("/api/option/", middleware.RootAuth(), UpdateOption)
	body := common.GetJsonString(OptionUpdateRequest{Key: setting.AgentSettingKey, Value: `{"enabled":false,"delay_days":4,"minimum_withdrawal_cents":10000,"withdrawal_fee_bps":200}`})
	path := "/api/option/"
	hash := sha256.Sum256([]byte(body))
	context, err := common.Marshal(service.AgentFinanceContext{Method: "PUT", Path: path, BodyHash: hex.EncodeToString(hash[:])})
	require.NoError(t, err)
	proof := issueSecurityEnrollmentProof(t, identity, service.VerificationOperation{Scope: service.VerificationScopeAgentFinance, Context: context}, "password")
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "PUT", path, body, token, "").Code)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "PUT", path, body+" ", token, proof).Code)
	assert.Equal(t, http.StatusOK, authorizationTestRequest(router, "PUT", path, body, token, proof).Code)
	assert.Equal(t, 4, setting.GetAgentSetting().DelayDays)
	assert.Equal(t, 200, setting.GetAgentSetting().WithdrawalFeeBPS)
	assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "PUT", path, body, token, proof).Code)
}

func TestCommissionBackfillRequiresPermissionAndBoundSessionProof(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		t.Run(fmt.Sprintf("permission_%t", allowed), func(t *testing.T) {
			operator, _ := setupSecurityEnrollmentTest(t)
			require.NoError(t, model.DB.AutoMigrate(&model.TopUp{}, &model.SubscriptionOrder{}, &model.ReferralReward{}, &model.AgentLevel{}, &model.AgentMember{}, &model.AgentCommission{}, &model.AgentOrderSnapshot{}, &model.AgentCommissionReversal{}, &model.AgentCommissionBackfill{}, &model.AgentOperation{}))
			permissions := authz.PermissionsMap{"agent": {"read": true, "write": true}, "agent_reversal": {"write": true}}
			if allowed {
				permissions = authz.PermissionsMap{"commission_backfill": {"write": true}}
			}
			grantControllerRole(t, operator.Id, permissions)
			bundle, err := service.CreateLoginSession(operator.Id, "password", "127.0.0.1", "commission-backfill-test")
			require.NoError(t, err)
			identity, err := service.ParseAccessToken(bundle.AccessToken)
			require.NoError(t, err)
			previousReferral, previousAgent := setting.GetReferralSetting(), setting.GetAgentSetting()
			previousPayment := *operation_setting.GetPaymentSetting()
			t.Cleanup(func() {
				require.NoError(t, setting.UpdateReferralSetting(common.GetJsonString(previousReferral)))
				require.NoError(t, setting.UpdateAgentSetting(common.GetJsonString(previousAgent)))
				*operation_setting.GetPaymentSetting() = previousPayment
			})
			operation_setting.GetPaymentSetting().ComplianceConfirmed = true
			operation_setting.GetPaymentSetting().ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
			require.NoError(t, setting.UpdateReferralSetting(`{"enabled":true,"level1_percent":3,"level2_percent":2,"delay_days":3}`))
			require.NoError(t, setting.UpdateAgentSetting(`{"enabled":true,"delay_days":3,"minimum_withdrawal_cents":10000,"withdrawal_fee_bps":0}`))
			buyer := model.User{Username: "backfill-buyer", AffCode: "backfill-buyer", InviterId: operator.Id, Quota: 765432}
			require.NoError(t, model.DB.Create(&buyer).Error)
			level := model.AgentLevel{Name: "backfill-agent", RateBPS: 3000, Enabled: true}
			require.NoError(t, model.DB.Create(&level).Error)
			require.NoError(t, model.DB.Create(&model.AgentMember{UserID: operator.Id, LevelID: level.ID, Enabled: true}).Error)
			base, paid := 100000, int64(10000)
			order := model.TopUp{UserId: buyer.Id, TradeNo: "commission-backfill-authz", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusSuccess, CompleteTime: 100, PaymentCurrency: "CNY", PaidAmountCents: &paid, ReferralBaseQuota: &base}
			require.NoError(t, model.DB.Create(&order).Error)
			const path = "/api/agent/admin/commission-backfills"
			router := gin.New()
			group := router.Group("/api/agent/admin", middleware.AdminAuth(), middleware.DisableCache(), AgentSessionOnly)
			group.GET("/commission-backfills", middleware.RequirePermission(authz.CommissionBackfillWrite), AdminPreviewCommissionBackfill)
			group.GET("/commission-backfills/history", middleware.RequirePermission(authz.CommissionBackfillWrite), AdminGetCommissionBackfills)
			group.POST("/commission-backfills", middleware.RequirePermission(authz.CommissionBackfillWrite), AdminBackfillCommissions)
			response := authorizationTestRequest(router, "GET", path+"?trade_no="+order.TradeNo, "", bundle.AccessToken, "")
			previewHash := strings.Repeat("a", 64)
			if allowed {
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				var result struct {
					Data model.CommissionBackfillPreview `json:"data"`
				}
				require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
				require.True(t, result.Data.Eligible)
				previewHash = result.Data.PreviewHash
			} else {
				assert.Equal(t, http.StatusForbidden, response.Code)
				assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "GET", path+"/history", "", bundle.AccessToken, "").Code)
			}
			body := common.GetJsonString(model.CommissionBackfillRequest{TradeNo: order.TradeNo, PreviewHash: previewHash, Reason: "Missed historical rewards"})
			hash := sha256.Sum256([]byte(body))
			context, err := common.Marshal(service.AgentFinanceContext{Method: "POST", Path: path, BodyHash: hex.EncodeToString(hash[:])})
			require.NoError(t, err)
			operation := service.VerificationOperation{Scope: service.VerificationScopeAgentFinance, Context: context}
			proof := issueSecurityEnrollmentProof(t, identity, operation, "password")
			assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "POST", path, body, bundle.AccessToken, "").Code)
			assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "POST", path, body+" ", bundle.AccessToken, proof).Code)
			response = authorizationTestRequest(router, "POST", path, body, bundle.AccessToken, proof)
			if !allowed {
				assert.Equal(t, http.StatusForbidden, response.Code)
				var count int64
				require.NoError(t, model.DB.Model(&model.AgentCommissionBackfill{}).Count(&count).Error)
				assert.Zero(t, count)
				return
			}
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var audit model.AuditLog
			require.NoError(t, model.LOG_DB.Where("action = ?", "agent.commission_backfill").Order("id DESC").First(&audit).Error)
			assert.Equal(t, order.TradeNo, audit.Content)
			assert.Equal(t, operator.Id, audit.UserId)
			assert.Equal(t, common.RoleAdminUser, audit.ActorRole)
			assert.Equal(t, http.StatusForbidden, authorizationTestRequest(router, "POST", path, body, bundle.AccessToken, proof).Code, "verification proof is single use")
			proof = issueSecurityEnrollmentProof(t, identity, operation, "password")
			assert.Equal(t, http.StatusOK, authorizationTestRequest(router, "POST", path, body, bundle.AccessToken, proof).Code, "a verified retry is idempotent")
			response = authorizationTestRequest(router, "GET", path+"/history", "", bundle.AccessToken, "")
			require.Equal(t, http.StatusOK, response.Code)
			var history struct {
				Data struct {
					Items []model.AgentCommissionBackfill `json:"items"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &history))
			require.Len(t, history.Data.Items, 1)
			assert.NotContains(t, response.Body.String(), "preview_hash")
			assert.NotContains(t, response.Body.String(), "snapshot")
			require.NoError(t, model.DB.First(&buyer, buyer.Id).Error)
			assert.Equal(t, 765432, buyer.Quota, "the paying user must never be credited again")
			require.NoError(t, model.UpdateUserAccessToken(operator.Id, "commission-backfill-pat"))
			assert.Equal(t, http.StatusUnauthorized, authorizationTestRequest(router, "GET", path+"/history", "", "commission-backfill-pat", "").Code)
		})
	}
}
