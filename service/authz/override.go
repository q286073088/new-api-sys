package authz

import (
	"errors"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
)

var ErrPersonalPermissions = errors.New("Personal permission overrides are no longer supported. Assign roles instead.")

func ExplicitUserPermissions(userID int) PermissionsMap {
	return Capabilities(userID, common.RoleAdminUser)
}

// Kept as explicit rejections so integrations cannot silently restore the old
// per-user override model.
func SetUserPermissions(int, PermissionsMap) error               { return ErrPersonalPermissions }
func SetUserPermissionsInTx(*gorm.DB, int, PermissionsMap) error { return ErrPersonalPermissions }

func ClearUserAuthorizationInTx(tx *gorm.DB, userID int) error {
	if err := model.BeginAuthorizationChange(tx); err != nil {
		return err
	}
	return tx.Where("user_id = ?", userID).Delete(&model.AuthzUserRole{}).Error
}

func ClearUserAuthorization(userID int) error {
	_, err := AssignUserRoles(userID, nil)
	return err
}

func ExplicitUserOverrides(userID int) PermissionsMap {
	e := currentEnforcer()
	result := PermissionsMap{}
	if e == nil {
		return result
	}
	for _, permission := range AllPermissions() {
		if effect, ok := explicitSubjectEffect(e, UserSubject(userID), permission); ok {
			if result[permission.Resource] == nil {
				result[permission.Resource] = map[string]bool{}
			}
			result[permission.Resource][permission.Action] = effect == EffectAllow
		}
	}
	return result
}
