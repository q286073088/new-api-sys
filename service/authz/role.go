package authz

import (
	"cmp"
	"slices"

	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
)

const (
	BuiltInRoleRoot  = "root"
	BuiltInRoleAdmin = "admin"
	RoleFinance      = "finance"
	RoleOperations   = "operations"
)

type RoleDescriptor struct {
	model.AuthzRole
	Superuser   bool           `json:"superuser"`
	ReadOnly    bool           `json:"read_only"`
	MemberCount int            `json:"member_count"`
	Grants      PermissionsMap `json:"grants"`
}

func ListRoles() ([]RoleDescriptor, error) {
	snapshot, err := currentSnapshot()
	if err != nil {
		return nil, err
	}
	// Account deletion does not change role policies. Membership totals must not
	// wait for a policy-cache refresh before the UI allows deleting an empty role.
	var counts []struct {
		RoleKey     string
		MemberCount int
	}
	if err := roleMembersQuery(database()).
		Select("authz_user_roles.role_key, COUNT(*) AS member_count").
		Group("authz_user_roles.role_key").Scan(&counts).Error; err != nil {
		return nil, err
	}
	memberCounts := make(map[string]int, len(counts))
	for _, count := range counts {
		memberCounts[count.RoleKey] = count.MemberCount
	}
	roles := make([]RoleDescriptor, 0, len(snapshot.roles))
	for _, role := range snapshot.roles {
		role.MemberCount = memberCounts[role.Key]
		roles = append(roles, role)
	}
	slices.SortFunc(roles, func(a, b RoleDescriptor) int {
		if order := cmp.Compare(a.Sort, b.Sort); order != 0 {
			return order
		}
		return cmp.Compare(a.Id, b.Id)
	})
	return roles, nil
}

func GetRole(key string) (RoleDescriptor, error) {
	snapshot, err := currentSnapshot()
	if err != nil {
		return RoleDescriptor{}, err
	}
	role, ok := snapshot.roles[key]
	if !ok {
		return RoleDescriptor{}, ErrRoleNotFound
	}
	var count int64
	if err := roleMembersQuery(database()).Where("authz_user_roles.role_key = ?", key).Count(&count).Error; err != nil {
		return RoleDescriptor{}, err
	}
	role.MemberCount = int(count)
	return role, nil
}

func roleMembersQuery(db *gorm.DB) *gorm.DB {
	return db.Model(&model.User{}).Joins("JOIN authz_user_roles ON authz_user_roles.user_id = users.id")
}

func AssignedRoleKeys(userID int) ([]string, error) {
	snapshot, err := currentSnapshot()
	if err != nil {
		return nil, err
	}
	return append([]string{}, snapshot.assignments[userID]...), nil
}
