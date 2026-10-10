package authz

import (
	"crypto/rand"
	"errors"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
)

var (
	ErrRoleNotFound  = errors.New("Role not found.")
	ErrReadOnlyRole  = errors.New("This role cannot be changed or assigned.")
	ErrRoleInUse     = errors.New("Remove all members before deleting this role.")
	ErrInvalidGrants = errors.New("Invalid permissions or missing required view permission.")
	ErrInvalidRole   = errors.New("Select valid enabled roles and enter a role name.")
)

type RoleInput struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Enabled     bool           `json:"enabled"`
	Sort        int            `json:"sort"`
	Grants      PermissionsMap `json:"grants"`
}

type Change struct {
	Before            any                    `json:"before"`
	After             any                    `json:"after"`
	AffectedUserIDs   []int                  `json:"affected_user_ids"`
	PermissionsBefore map[int]PermissionsMap `json:"permissions_before,omitempty"`
	PermissionsAfter  map[int]PermissionsMap `json:"permissions_after,omitempty"`
}

func NormalizeGrants(input PermissionsMap) (PermissionsMap, error) {
	if input == nil {
		return nil, ErrInvalidGrants
	}
	for resource, actions := range input {
		if !isKnownResource(resource) {
			return nil, ErrInvalidGrants
		}
		for action, allowed := range actions {
			permission := Permission{resource, action}
			if !isKnownPermission(permission) || (allowed && !IsAssignable(permission)) {
				return nil, ErrInvalidGrants
			}
		}
	}
	result := permissionMatrix(func(permission Permission) bool { return input[permission.Resource][permission.Action] })
	for _, resource := range registry {
		for _, action := range resource.Actions {
			if !result[resource.Resource][action.Action] {
				continue
			}
			for _, dependency := range action.Requires {
				if !result[dependency.Resource][dependency.Action] {
					return nil, ErrInvalidGrants
				}
			}
		}
	}
	return result, nil
}

func storeRoleGrants(tx *gorm.DB, key string, grants PermissionsMap) error {
	if err := tx.Where("ptype = ? AND v0 = ?", "p", RoleSubject(key)).Delete(&model.CasbinRule{}).Error; err != nil {
		return err
	}
	var rules []model.CasbinRule
	for _, permission := range AllPermissions() {
		if grants[permission.Resource][permission.Action] {
			rules = append(rules, newRule("p", []string{RoleSubject(key), permission.Resource, permission.Action, EffectAllow}))
		}
	}
	if len(rules) == 0 {
		return nil
	}
	return tx.Create(&rules).Error
}

// applyChange serializes the entire authorization mutation and invalidates only
// accounts whose effective grants or staff identity actually changed.
func applyChange(mutate func(*gorm.DB, *authorizationSnapshot, *Change) error) (Change, error) {
	change := Change{AffectedUserIDs: []int{}, PermissionsBefore: map[int]PermissionsMap{}, PermissionsAfter: map[int]PermissionsMap{}}
	db := database()
	if db == nil {
		return change, ErrUnavailable
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := model.BeginAuthorizationChange(tx); err != nil {
			return err
		}
		before, err := loadSnapshot(tx)
		if err != nil {
			return err
		}
		if err := mutate(tx, before, &change); err != nil {
			return err
		}
		after, err := loadSnapshot(tx)
		if err != nil {
			return err
		}
		ids := map[int]bool{}
		for id := range before.assignments {
			ids[id] = true
		}
		for id := range after.assignments {
			ids[id] = true
		}
		ordered := make([]int, 0, len(ids))
		for id := range ids {
			ordered = append(ordered, id)
		}
		slices.Sort(ordered)
		for _, id := range ordered {
			if before.users[id].Role == after.users[id].Role &&
				reflect.DeepEqual(before.subject(id).Permissions, after.subject(id).Permissions) {
				continue
			}
			if _, err := model.IncrementUserAuthVersionWithTx(tx, id); err != nil {
				return err
			}
			change.AffectedUserIDs = append(change.AffectedUserIDs, id)
			change.PermissionsBefore[id] = before.subject(id).Permissions
			change.PermissionsAfter[id] = after.subject(id).Permissions
		}
		return nil
	})
	if err != nil {
		return change, err
	}
	if err := ReloadPolicy(); err != nil {
		common.SysError("authorization committed; snapshot reload failed: " + err.Error())
	}
	for _, id := range change.AffectedUserIDs {
		if _, err := model.RevokeAllUserSessions(id, "authorization_changed"); err != nil {
			common.SysError("authorization committed; session invalidation failed: " + err.Error())
		}
		if err := model.PublishUserAuthCache(id); err != nil {
			common.SysError("authorization committed; user cache publication failed: " + err.Error())
		}
		if err := model.InvalidateUserTokensCache(id); err != nil {
			common.SysError("authorization committed; token cache invalidation failed: " + err.Error())
		}
	}
	return change, nil
}

func SaveRole(key string, input RoleInput) (string, Change, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 100 || utf8.RuneCountInString(input.Description) > 2000 {
		return "", Change{}, ErrInvalidRole
	}
	grants, err := NormalizeGrants(input.Grants)
	if err != nil {
		return "", Change{}, err
	}
	creating := key == ""
	if creating {
		key = "role_" + strings.ToLower(rand.Text())
	}
	change, err := applyChange(func(tx *gorm.DB, before *authorizationSnapshot, change *Change) error {
		existing, ok := before.roles[key]
		if !creating && !ok {
			return ErrRoleNotFound
		}
		if ok && existing.BuiltIn {
			return ErrReadOnlyRole
		}
		role := model.AuthzRole{Key: key, Name: input.Name, Description: input.Description, Enabled: input.Enabled, Sort: input.Sort}
		if ok {
			change.Before = existing
			role.Id, role.CreatedAt = existing.Id, existing.CreatedAt
			if err := tx.Model(&model.AuthzRole{}).Where("id = ?", role.Id).
				Updates(map[string]any{"name": role.Name, "description": role.Description, "enabled": role.Enabled, "sort": role.Sort, "updated_at": common.GetTimestamp()}).Error; err != nil {
				return err
			}
		} else if err := tx.Create(&role).Error; err != nil {
			return err
		}
		if err := storeRoleGrants(tx, key, grants); err != nil {
			return err
		}
		change.After = RoleDescriptor{AuthzRole: role, Grants: grants}
		return nil
	})
	return key, change, err
}

func DeleteRole(key string) (Change, error) {
	return applyChange(func(tx *gorm.DB, before *authorizationSnapshot, change *Change) error {
		role, ok := before.roles[key]
		if !ok {
			return ErrRoleNotFound
		}
		if role.BuiltIn {
			return ErrReadOnlyRole
		}
		if role.MemberCount != 0 {
			return ErrRoleInUse
		}
		change.Before = role
		if err := tx.Where("role_key = ?", key).Delete(&model.AuthzUserRole{}).Error; err != nil {
			return err
		}
		if err := tx.Where("ptype = ? AND v0 = ?", "p", RoleSubject(key)).Delete(&model.CasbinRule{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", role.Id).Delete(&model.AuthzRole{}).Error
	})
}

func AssignUserRoles(userID int, keys []string) (Change, error) {
	keys = append([]string{}, keys...)
	slices.Sort(keys)
	keys = slices.Compact(keys)
	return applyChange(func(tx *gorm.DB, before *authorizationSnapshot, change *Change) error {
		var user model.User
		if err := tx.Select("id", "role").First(&user, userID).Error; err != nil {
			return err
		}
		if user.Role == common.RoleRootUser {
			return ErrReadOnlyRole
		}
		for _, key := range keys {
			role, ok := before.roles[key]
			if key == BuiltInRoleRoot || !ok || (!role.Enabled && !slices.Contains(before.assignments[userID], key)) {
				return ErrInvalidRole
			}
		}
		change.Before = append([]string{}, before.assignments[userID]...)
		change.After = keys
		if err := tx.Where("user_id = ?", userID).Delete(&model.AuthzUserRole{}).Error; err != nil {
			return err
		}
		for _, key := range keys {
			if err := tx.Create(&model.AuthzUserRole{UserID: userID, RoleKey: key}).Error; err != nil {
				return err
			}
		}
		role := common.RoleCommonUser
		if len(keys) > 0 {
			role = common.RoleAdminUser
		}
		return tx.Model(&model.User{}).Where("id = ?", userID).Update("role", role).Error
	})
}

type RoleMember struct {
	ID          int    `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        int    `json:"role"`
	Status      int    `json:"status"`
}

func RoleMembers(key string) ([]RoleMember, error) {
	if _, err := GetRole(key); err != nil {
		return nil, err
	}
	members := []RoleMember{}
	db := database()
	err := roleMembersQuery(db).Select("users.id, users.username, users.display_name, users.role, users.status").
		Where("authz_user_roles.role_key = ?", key).Order("users.id").Scan(&members).Error
	return members, err
}
