package authz

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newAuthzTestDB(t *testing.T, dialects ...string) *gorm.DB {
	t.Helper()
	oldDB, oldMaster, oldRedis := model.DB, common.IsMasterNode, common.RedisEnabled
	dialect := "sqlite"
	if len(dialects) > 0 {
		dialect = dialects[0]
	}
	var driver gorm.Dialector = sqlite.Open(":memory:")
	if dialect != "sqlite" {
		dsn := os.Getenv("TEST_" + strings.ToUpper(dialect) + "_DSN")
		if dsn == "" {
			t.Skip("set TEST_" + strings.ToUpper(dialect) + "_DSN for disposable database verification")
		}
		switch dialect {
		case "mysql":
			driver = mysql.Open(dsn)
		case "postgres":
			driver = postgres.Open(dsn)
		default:
			t.Fatalf("unsupported test dialect: %s", dialect)
		}
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	tables, err := db.Migrator().GetTables()
	require.NoError(t, err)
	require.Empty(t, tables, "authorization tests require an empty disposable database")
	sqlDB.SetMaxOpenConns(1)
	oldMainType := common.MainDatabaseType()
	common.SetMainDatabaseType(common.DatabaseType(dialect))
	model.DB, common.IsMasterNode, common.RedisEnabled = db, true, false
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserSession{}, &model.CasbinRule{}, &model.AuthzRole{}, &model.AuthzUserRole{}, &model.AuthzState{}))
	t.Cleanup(func() {
		for _, table := range []string{"authz_user_roles", "authz_roles", "authz_states", "casbin_rule", "user_sessions", "users"} {
			assert.NoError(t, db.Migrator().DropTable(table))
		}
		common.SetMainDatabaseType(oldMainType)
		model.DB, common.IsMasterNode, common.RedisEnabled = oldDB, oldMaster, oldRedis
		enforcerMu.Lock()
		authorizationDB, policySnapshot = nil, nil
		enforcerMu.Unlock()
		_ = sqlDB.Close()
	})
	return db
}

func createAuthzUser(t *testing.T, db *gorm.DB, id, role int) {
	t.Helper()
	require.NoError(t, db.Create(&model.User{Id: id, Username: fmt.Sprintf("user%d", id), AffCode: fmt.Sprintf("aff%d", id), Role: role, Status: common.UserStatusEnabled, AuthVersion: 1}).Error)
}

func TestRolesMigrationPreservesLegacyPermissions(t *testing.T) {
	db := newAuthzTestDB(t)
	for _, id := range []int{2, 3, 4, 5} {
		createAuthzUser(t, db, id, common.RoleAdminUser)
	}
	rules := []model.CasbinRule{
		{Ptype: "p", V0: UserSubject(3), V1: "channel", V2: "read", V3: "deny"},
		{Ptype: "p", V0: UserSubject(3), V1: "channel", V2: "sensitive_write", V3: "allow"},
		{Ptype: "p", V0: UserSubject(4), V1: "channel", V2: "read", V3: "allow", V4: "own"},
		{Ptype: "p", V0: UserSubject(4), V1: "channel", V2: "read", V3: "allow", V4: "all"},
		{Ptype: "p", V0: UserSubject(5), V1: "channel", V2: "read", V3: "allow", V5: "other"},
	}
	require.NoError(t, db.Create(&rules).Error)
	for range 2 {
		require.NoError(t, Init(db))
		assert.True(t, Can(2, 10, ChannelRead))
		assert.True(t, Can(2, 10, OrderExport), "formerly AdminAuth-only endpoints remain available")
		assert.False(t, Can(3, 10, ChannelRead))
		assert.True(t, Can(3, 10, ChannelSensitiveWrite))
		assert.False(t, Can(4, 10, ChannelRead))
		assert.False(t, Can(5, 10, ChannelRead))
		keys, err := AssignedRoleKeys(3)
		require.NoError(t, err)
		assert.Equal(t, []string{"legacy_admin_3"}, keys, "must not also bind the full admin role")
	}
	var stored []model.CasbinRule
	require.NoError(t, db.Where("v0 IN ?", []string{UserSubject(3), UserSubject(4), UserSubject(5)}).Order("id").Find(&stored).Error)
	assert.Equal(t, rules, stored)
}

func TestRoleUnionAndNoAdministratorFallback(t *testing.T) {
	db := newAuthzTestDB(t)
	require.NoError(t, Init(db))
	createAuthzUser(t, db, 2, common.RoleAdminUser)
	assert.False(t, Can(2, 10, ChannelRead))
	_, err := AssignUserRoles(2, []string{RoleFinance, RoleOperations})
	require.NoError(t, err)
	for _, permission := range []Permission{OrderRead, OrderExport, InvoiceReview, InvoiceExport, BusinessReportRead, UserRead, UserEmail, StatisticsRead} {
		assert.True(t, Can(2, 10, permission), "%v", permission)
	}
	for _, permission := range []Permission{UserQuota, OrderComplete, SubscriptionGrant, RedemptionGenerate, ChannelRead, ChannelSecretView} {
		assert.False(t, Can(2, 10, permission), "%v", permission)
	}
	assert.ErrorIs(t, SetUserPermissions(2, PermissionsMap{"user": {"quota": true}}), ErrPersonalPermissions)
	_, err = AssignUserRoles(2, nil)
	require.NoError(t, err)
	assert.False(t, Can(2, 10, OrderRead))
	var user model.User
	require.NoError(t, db.First(&user, 2).Error)
	assert.Equal(t, common.RoleCommonUser, user.Role)
	assert.True(t, Can(1, common.RoleRootUser, ChannelSecretView))
}

func TestRoleChangesOnlyRevokeSessionsWhenEffectivePermissionsChange(t *testing.T) {
	db := newAuthzTestDB(t)
	require.NoError(t, Init(db))
	createAuthzUser(t, db, 2, common.RoleCommonUser)
	_, err := AssignUserRoles(2, []string{RoleFinance})
	require.NoError(t, err)
	var user model.User
	require.NoError(t, db.First(&user, 2).Error)
	before := user.AuthVersion
	role, err := GetRole(RoleFinance)
	require.NoError(t, err)
	input := RoleInput{Name: "Finance renamed", Enabled: true, Grants: role.Grants}
	_, change, err := SaveRole(RoleFinance, input)
	require.NoError(t, err)
	assert.Empty(t, change.AffectedUserIDs)
	input.Enabled = false
	_, change, err = SaveRole(RoleFinance, input)
	require.NoError(t, err)
	assert.Equal(t, []int{2}, change.AffectedUserIDs)
	require.NoError(t, db.First(&user, 2).Error)
	assert.Greater(t, user.AuthVersion, before)
	assert.False(t, Can(2, 10, InvoiceRead))
	require.NoError(t, Init(db))
	role, err = GetRole(RoleFinance)
	require.NoError(t, err)
	assert.Equal(t, "Finance renamed", role.Name)
	assert.False(t, role.Enabled, "startup must not overwrite editable templates")
	_, err = DeleteRole(RoleFinance)
	assert.ErrorIs(t, err, ErrRoleInUse)
}

func TestRoleValidationAndProtection(t *testing.T) {
	db := newAuthzTestDB(t)
	require.NoError(t, Init(db))
	for _, grants := range []PermissionsMap{
		{"unknown": {"read": true}},
		{"channel": {"unknown": false}},
		{"channel": {"secret_view": true}},
		{"order": {"export": true}},
		{"invoice": {"review": true}},
	} {
		_, _, err := SaveRole("", RoleInput{Name: "invalid", Enabled: true, Grants: grants})
		assert.ErrorIs(t, err, ErrInvalidGrants)
	}
	_, _, err := SaveRole(BuiltInRoleAdmin, RoleInput{Name: "changed", Enabled: true, Grants: PermissionsMap{}})
	assert.ErrorIs(t, err, ErrReadOnlyRole)
	_, err = DeleteRole(BuiltInRoleRoot)
	assert.ErrorIs(t, err, ErrReadOnlyRole)
	createAuthzUser(t, db, 2, common.RoleCommonUser)
	_, err = AssignUserRoles(2, []string{BuiltInRoleRoot})
	assert.ErrorIs(t, err, ErrInvalidRole)
	key, _, err := SaveRole("", RoleInput{Name: "Empty", Enabled: true, Grants: PermissionsMap{}})
	require.NoError(t, err)
	_, err = DeleteRole(key)
	require.NoError(t, err)
	_, err = GetRole(key)
	assert.ErrorIs(t, err, ErrRoleNotFound)
}

func TestPermissionsRefreshFromPrimaryVersionAndFailClosed(t *testing.T) {
	db := newAuthzTestDB(t)
	require.NoError(t, Init(db))
	createAuthzUser(t, db, 2, common.RoleCommonUser)
	_, err := AssignUserRoles(2, []string{RoleFinance})
	require.NoError(t, err)
	assert.True(t, Can(2, 10, OrderRead))
	// Simulate a second server committing a revocation without notifying this one.
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := model.BeginAuthorizationChange(tx); err != nil {
			return err
		}
		return tx.Model(&model.AuthzRole{}).Where("key = ?", RoleFinance).Update("enabled", false).Error
	}))
	assert.False(t, Can(2, 10, OrderRead))
	require.NoError(t, db.Migrator().DropTable(&model.AuthzState{}))
	assert.False(t, Can(2, 10, OrderRead))
	_, err = Resolve(2, 10)
	assert.ErrorIs(t, err, ErrUnavailable)
}

func TestRoleMutationRollbackPreservesAssignments(t *testing.T) {
	db := newAuthzTestDB(t)
	require.NoError(t, Init(db))
	createAuthzUser(t, db, 2, common.RoleCommonUser)
	_, err := AssignUserRoles(2, []string{RoleFinance})
	require.NoError(t, err)
	rollback := errors.New("rollback")
	_, err = applyChange(func(tx *gorm.DB, _ *authorizationSnapshot, _ *Change) error {
		require.NoError(t, tx.Where("user_id = ?", 2).Delete(&model.AuthzUserRole{}).Error)
		return rollback
	})
	assert.ErrorIs(t, err, rollback)
	assert.True(t, Can(2, 10, OrderRead))
}

func TestAdapterAddPolicyIsIdempotent(t *testing.T) {
	db := newAuthzTestDB(t)
	adapter := newGormAdapter(db)
	rule := []string{UserSubject(55), "channel", "read", EffectAllow}
	require.NoError(t, adapter.AddPolicy("p", "p", rule))
	require.NoError(t, adapter.AddPolicy("p", "p", rule))
	var count int64
	require.NoError(t, db.Model(&model.CasbinRule{}).Count(&count).Error)
	assert.Equal(t, int64(1), count)
}

func TestAgentFinancePermissionMigrationPreservesCustomRules(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := newAuthzTestDB(t, dialect)
			require.NoError(t, Init(db))
			require.NoError(t, db.Model(&model.AuthzState{}).Where("id = ?", 1).Update("migration_version", 1).Error)
			require.NoError(t, db.Where("v1 IN ?", []string{"agent", "withdrawal", "agent_reversal"}).Delete(&model.CasbinRule{}).Error)
			deny := newRule("p", []string{RoleSubject(RoleFinance), WithdrawalPay.Resource, WithdrawalPay.Action, EffectDeny})
			require.NoError(t, db.Create(&deny).Error)
			custom := model.AuthzRole{Key: "custom-finance", Name: "Custom finance", Enabled: true}
			require.NoError(t, db.Create(&custom).Error)
			for range 2 {
				require.NoError(t, Init(db))
			}
			var rules []model.CasbinRule
			require.NoError(t, db.Where("v0 = ? AND v1 = ? AND v2 = ?", RoleSubject(RoleFinance), WithdrawalPay.Resource, WithdrawalPay.Action).Find(&rules).Error)
			require.Len(t, rules, 1)
			assert.Equal(t, EffectDeny, rules[0].V3)
			var state model.AuthzState
			require.NoError(t, db.First(&state, 1).Error)
			assert.Equal(t, authorizationMigrationVersion, state.MigrationVersion)
			var count int64
			require.NoError(t, db.Model(&model.CasbinRule{}).Where("v0 = ?", RoleSubject(custom.Key)).Count(&count).Error)
			assert.Zero(t, count)
			createAuthzUser(t, db, 2, common.RoleCommonUser)
			_, err := AssignUserRoles(2, []string{RoleFinance})
			require.NoError(t, err)
			assert.True(t, Can(2, common.RoleAdminUser, WithdrawalRead))
			assert.True(t, Can(2, common.RoleAdminUser, WithdrawalReview))
			assert.False(t, Can(2, common.RoleAdminUser, WithdrawalPay))
			assert.True(t, Can(2, common.RoleAdminUser, AgentReversalWrite))
			assert.False(t, Can(2, common.RoleAdminUser, AgentWrite))
		})
	}
}

func TestCommissionBackfillPermissionMigrationPreservesCustomizedRoles(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := newAuthzTestDB(t, dialect)
			require.NoError(t, Init(db))
			require.NoError(t, db.Model(&model.AuthzState{}).Where("id = ?", 1).Update("migration_version", 2).Error)
			require.NoError(t, db.Where("v1 = ?", CommissionBackfillWrite.Resource).Delete(&model.CasbinRule{}).Error)
			deny := newRule("p", []string{RoleSubject(RoleFinance), CommissionBackfillWrite.Resource, CommissionBackfillWrite.Action, EffectDeny})
			require.NoError(t, db.Create(&deny).Error)
			// Do not restore an existing finance permission deliberately removed in v2.
			require.NoError(t, db.Where("v0 = ? AND v1 = ? AND v2 = ?", RoleSubject(RoleFinance), WithdrawalReview.Resource, WithdrawalReview.Action).Delete(&model.CasbinRule{}).Error)
			custom := model.AuthzRole{Key: "backfill-custom", Name: "Custom finance", Enabled: true}
			require.NoError(t, db.Create(&custom).Error)
			for range 2 {
				require.NoError(t, Init(db))
			}
			var rules []model.CasbinRule
			require.NoError(t, db.Where("v0 = ? AND v1 = ?", RoleSubject(RoleFinance), CommissionBackfillWrite.Resource).Find(&rules).Error)
			require.Len(t, rules, 1)
			assert.Equal(t, EffectDeny, rules[0].V3)
			var count int64
			require.NoError(t, db.Model(&model.CasbinRule{}).Where("v0 = ? AND v1 = ?", RoleSubject(BuiltInRoleAdmin), CommissionBackfillWrite.Resource).Count(&count).Error)
			assert.EqualValues(t, 1, count)
			require.NoError(t, db.Model(&model.CasbinRule{}).Where("v0 = ? AND v1 = ? AND v2 = ?", RoleSubject(RoleFinance), WithdrawalReview.Resource, WithdrawalReview.Action).Count(&count).Error)
			assert.Zero(t, count)
			require.NoError(t, db.Model(&model.CasbinRule{}).Where("v0 = ?", RoleSubject(custom.Key)).Count(&count).Error)
			assert.Zero(t, count)
		})
	}
}
