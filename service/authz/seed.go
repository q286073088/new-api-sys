package authz

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/casbin/casbin/v2"
	casbinmodel "github.com/casbin/casbin/v2/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const authorizationMigrationVersion = 3

// initializeRoles migrates the old effective permissions exactly once. Legacy
// user policies stay in the database for review, but no longer authorize users.
func initializeRoles(db *gorm.DB) error {
	var existing model.AuthzState
	if err := db.First(&existing, 1).Error; err == nil && existing.MigrationVersion == authorizationMigrationVersion {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := model.InitializeAuthorizationState(tx); err != nil {
			return err
		}
		if err := model.BeginAuthorizationChange(tx); err != nil {
			return err
		}
		var state model.AuthzState
		if err := tx.First(&state, 1).Error; err != nil {
			return err
		}
		if state.MigrationVersion == authorizationMigrationVersion {
			return nil
		}
		if state.MigrationVersion == 1 {
			if err := migrateAgentPermissions(tx); err != nil {
				return err
			}
		}
		if state.MigrationVersion == 1 || state.MigrationVersion == 2 {
			if err := addMissingRoleGrants(tx, map[string][]Permission{
				BuiltInRoleAdmin: {CommissionBackfillWrite},
				RoleFinance:      {CommissionBackfillWrite},
			}); err != nil {
				return err
			}
			return tx.Model(&model.AuthzState{}).Where("id = ?", 1).Update("migration_version", authorizationMigrationVersion).Error
		}
		if state.MigrationVersion != 0 {
			return ErrUnavailable
		}
		roles := []model.AuthzRole{
			{Key: BuiltInRoleRoot, Name: "Root", Description: "Built-in root authorization role", BuiltIn: true, Enabled: true},
			{Key: BuiltInRoleAdmin, Name: "Legacy administrator", Description: "Preserves existing administrator permissions", BuiltIn: true, Enabled: true, Sort: 10},
			{Key: RoleFinance, Name: "Finance", Enabled: true, Sort: 20},
			{Key: RoleOperations, Name: "Operations", Enabled: true, Sort: 30},
		}
		for _, role := range roles {
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&role).Error; err != nil {
				return err
			}
		}
		templates := map[string][]Permission{
			BuiltInRoleAdmin: PermissionsForRole(BuiltInRoleAdmin),
			RoleFinance:      {OrderRead, OrderExport, InvoiceRead, InvoiceReview, InvoiceExport, BusinessReportRead, BusinessReportExport, WithdrawalRead, WithdrawalReview, WithdrawalPay, AgentReversalWrite, CommissionBackfillWrite},
			RoleOperations:   {UserRead, OrderRead, StatisticsRead, UserEmail},
		}
		for key, permissions := range templates {
			for _, permission := range permissions {
				rule := newRule("p", []string{RoleSubject(key), permission.Resource, permission.Action, EffectAllow})
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rule).Error; err != nil {
					return err
				}
			}
		}
		m, err := casbinmodel.NewModelFromString(modelText)
		if err != nil {
			return err
		}
		legacy, err := casbin.NewSyncedEnforcer(m, newGormAdapter(tx))
		if err != nil {
			return err
		}
		var users []model.User
		if err := tx.Select("id").Where("role = ?", common.RoleAdminUser).Find(&users).Error; err != nil {
			return err
		}
		for _, user := range users {
			key := BuiltInRoleAdmin
			policies, err := legacy.GetFilteredPolicy(0, UserSubject(user.Id))
			if err != nil {
				return err
			}
			if len(policies) > 0 {
				key = "legacy_admin_" + strconv.Itoa(user.Id)
				role := model.AuthzRole{Key: key, Name: "Legacy permissions #" + strconv.Itoa(user.Id), Enabled: true, Sort: 40}
				if err := tx.Create(&role).Error; err != nil {
					return err
				}
				grants := permissionMatrix(func(permission Permission) bool {
					if !IsAssignable(permission) {
						return false
					}
					if effect, ok := explicitSubjectEffect(legacy, UserSubject(user.Id), permission); ok {
						return effect == EffectAllow
					}
					return roleBaselineAllows(legacy, BuiltInRoleAdmin, permission)
				})
				if err := storeRoleGrants(tx, key, grants); err != nil {
					return err
				}
			}
			if err := tx.Create(&model.AuthzUserRole{UserID: user.Id, RoleKey: key}).Error; err != nil {
				return err
			}
		}
		return tx.Model(&model.AuthzState{}).Where("id = ?", 1).Update("migration_version", authorizationMigrationVersion).Error
	})
}

// Add only missing grants once; retain all existing roles and explicit denials.
func migrateAgentPermissions(tx *gorm.DB) error {
	return addMissingRoleGrants(tx, map[string][]Permission{
		BuiltInRoleAdmin: {AgentRead, AgentWrite, WithdrawalRead, WithdrawalReview, WithdrawalPay, AgentReversalWrite},
		RoleFinance:      {WithdrawalRead, WithdrawalReview, WithdrawalPay, AgentReversalWrite},
	})
}

func addMissingRoleGrants(tx *gorm.DB, grants map[string][]Permission) error {
	for role, permissions := range grants {
		var count int64
		if err := tx.Model(&model.AuthzRole{}).Where(map[string]any{"key": role}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			continue
		}
		for _, permission := range permissions {
			if err := tx.Model(&model.CasbinRule{}).Where("ptype = ? AND v0 = ? AND v1 = ? AND v2 = ?", "p", RoleSubject(role), permission.Resource, permission.Action).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				continue
			}
			rule := newRule("p", []string{RoleSubject(role), permission.Resource, permission.Action, EffectAllow})
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rule).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
