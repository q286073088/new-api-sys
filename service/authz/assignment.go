package authz

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

type RoleSummary struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// Subject is immutable for one request; mixed operations use the same snapshot.
type Subject struct {
	Version     int64          `json:"permissions_version"`
	AuthVersion int64          `json:"-"`
	Roles       []RoleSummary  `json:"roles"`
	Permissions PermissionsMap `json:"admin_permissions"`
	root        bool
}

func (subject *Subject) Can(permission Permission) bool {
	if subject == nil {
		return false
	}
	if subject.root {
		return true
	}
	if !subject.Permissions[permission.Resource][permission.Action] {
		return false
	}
	for _, action := range catalogActions(permission.Resource) {
		if action.Action != permission.Action {
			continue
		}
		for _, dependency := range action.Requires {
			if !subject.Permissions[dependency.Resource][dependency.Action] {
				return false
			}
		}
		return !action.RootOnly
	}
	return false
}

func Resolve(userID, systemRole int) (*Subject, error) {
	if systemRole == common.RoleRootUser {
		return &Subject{root: true, Roles: []RoleSummary{{BuiltInRoleRoot, "Root", true}},
			Permissions: permissionMatrix(func(Permission) bool { return true })}, nil
	}
	if systemRole < common.RoleAdminUser {
		return &Subject{Roles: []RoleSummary{}, Permissions: permissionMatrix(func(Permission) bool { return false })}, nil
	}
	snapshot, err := currentSnapshot()
	if err != nil {
		return nil, err
	}
	return snapshot.subject(userID), nil
}

func (snapshot *authorizationSnapshot) subject(userID int) *Subject {
	subject := &Subject{Version: snapshot.version, Roles: []RoleSummary{}}
	user := snapshot.users[userID]
	subject.AuthVersion = user.AuthVersion
	if user.Role == common.RoleAdminUser {
		for _, key := range snapshot.assignments[userID] {
			if role, ok := snapshot.roles[key]; ok {
				subject.Roles = append(subject.Roles, RoleSummary{role.Key, role.Name, role.Enabled})
			}
		}
	}
	subject.Permissions = permissionMatrix(func(permission Permission) bool {
		if !IsAssignable(permission) {
			return false
		}
		for _, role := range subject.Roles {
			if role.Enabled && snapshot.roles[role.Key].Grants[permission.Resource][permission.Action] {
				return true
			}
		}
		return false
	})
	for _, permission := range AllPermissions() {
		subject.Permissions[permission.Resource][permission.Action] = subject.Can(permission)
	}
	return subject
}

// RoleSummariesForUsers reads one authoritative snapshot for a page of users.
// Disabled assignments remain visible, but never contribute permissions.
func RoleSummariesForUsers(users []*model.User) (map[int][]RoleSummary, error) {
	result := make(map[int][]RoleSummary, len(users))
	var snapshot *authorizationSnapshot
	for _, user := range users {
		roles := []RoleSummary{}
		switch user.Role {
		case common.RoleRootUser:
			roles = append(roles, RoleSummary{BuiltInRoleRoot, "Root", true})
		case common.RoleAdminUser:
			if snapshot == nil {
				var err error
				snapshot, err = currentSnapshot()
				if err != nil {
					return nil, err
				}
			}
			for _, key := range snapshot.assignments[user.Id] {
				if role, ok := snapshot.roles[key]; ok {
					roles = append(roles, RoleSummary{role.Key, role.Name, role.Enabled})
				}
			}
		}
		result[user.Id] = roles
	}
	return result, nil
}
