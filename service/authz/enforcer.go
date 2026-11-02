package authz

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/casbin/casbin/v2"
	casbinmodel "github.com/casbin/casbin/v2/model"
	"gorm.io/gorm"
)

var ErrUnavailable = errors.New("Authorization is temporarily unavailable.")
var (
	enforcerMu      sync.RWMutex
	authorizationDB *gorm.DB
	policySnapshot  *authorizationSnapshot
)

const modelText = `
[request_definition]
r = sub, obj, act
[policy_definition]
p = sub, obj, act, eft
[policy_effect]
e = some(where (p.eft == allow))
[matchers]
m = r.sub == p.sub && r.obj == p.obj && r.act == p.act && p.eft == "allow"
`

type authorizationSnapshot struct {
	version     int64
	enforcer    *casbin.SyncedEnforcer
	roles       map[string]RoleDescriptor
	assignments map[int][]string
	users       map[int]model.User
}

func Init(db *gorm.DB) error {
	if common.IsMasterNode {
		if err := initializeRoles(db); err != nil {
			return err
		}
	}
	enforcerMu.Lock()
	authorizationDB, policySnapshot = db, nil
	enforcerMu.Unlock()
	return ReloadPolicy()
}

func currentEnforcer() *casbin.SyncedEnforcer {
	enforcerMu.RLock()
	defer enforcerMu.RUnlock()
	if policySnapshot == nil {
		return nil
	}
	return policySnapshot.enforcer
}

func database() *gorm.DB {
	enforcerMu.RLock()
	defer enforcerMu.RUnlock()
	return authorizationDB
}

// currentSnapshot checks the primary DB on every request. Periodic sync only
// warms the cache; neither a stale cache nor a failed reload can grant access.
func currentSnapshot() (*authorizationSnapshot, error) {
	db := database()
	if db == nil {
		return nil, ErrUnavailable
	}
	var state model.AuthzState
	if err := db.First(&state, 1).Error; err != nil || state.MigrationVersion != authorizationMigrationVersion {
		return nil, ErrUnavailable
	}
	enforcerMu.RLock()
	snapshot := policySnapshot
	enforcerMu.RUnlock()
	if snapshot != nil && snapshot.version == state.Version {
		return snapshot, nil
	}
	if err := ReloadPolicy(); err != nil {
		return nil, err
	}
	enforcerMu.RLock()
	defer enforcerMu.RUnlock()
	return policySnapshot, nil
}

func ReloadPolicy() error {
	enforcerMu.Lock()
	defer enforcerMu.Unlock()
	if authorizationDB == nil {
		return ErrUnavailable
	}
	var snapshot *authorizationSnapshot
	err := authorizationDB.Transaction(func(tx *gorm.DB) error {
		var err error
		snapshot, err = loadSnapshot(tx)
		return err
	})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	policySnapshot = snapshot
	return nil
}

func loadSnapshot(db *gorm.DB) (*authorizationSnapshot, error) {
	var state model.AuthzState
	if err := db.First(&state, 1).Error; err != nil {
		return nil, err
	}
	if state.MigrationVersion != authorizationMigrationVersion {
		return nil, ErrUnavailable
	}
	m, err := casbinmodel.NewModelFromString(modelText)
	if err != nil {
		return nil, err
	}
	e, err := casbin.NewSyncedEnforcer(m, newGormAdapter(db))
	if err != nil {
		return nil, err
	}
	e.EnableAutoSave(false)
	snapshot := &authorizationSnapshot{version: state.Version, enforcer: e,
		roles: map[string]RoleDescriptor{}, assignments: map[int][]string{}, users: map[int]model.User{}}
	var roles []model.AuthzRole
	if err := db.Order("sort, id").Find(&roles).Error; err != nil {
		return nil, err
	}
	for _, role := range roles {
		descriptor := RoleDescriptor{AuthzRole: role, Superuser: role.Key == BuiltInRoleRoot, ReadOnly: role.BuiltIn}
		descriptor.Grants = permissionMatrix(func(permission Permission) bool {
			return descriptor.Superuser || roleBaselineAllows(e, role.Key, permission)
		})
		snapshot.roles[role.Key] = descriptor
	}
	var assignments []model.AuthzUserRole
	if err := db.Model(&model.AuthzUserRole{}).Select("authz_user_roles.*").
		Joins("JOIN users ON users.id = authz_user_roles.user_id AND users.deleted_at IS NULL").
		Order("role_key").Find(&assignments).Error; err != nil {
		return nil, err
	}
	for _, assignment := range assignments {
		if assignment.RoleKey == BuiltInRoleRoot {
			continue
		}
		snapshot.assignments[assignment.UserID] = append(snapshot.assignments[assignment.UserID], assignment.RoleKey)
		if role, ok := snapshot.roles[assignment.RoleKey]; ok {
			role.MemberCount++
			snapshot.roles[assignment.RoleKey] = role
		}
	}
	var users []model.User
	if err := db.Select("id", "role", "status", "auth_version").Where("role >= ?", common.RoleAdminUser).Find(&users).Error; err != nil {
		return nil, err
	}
	for _, user := range users {
		snapshot.users[user.Id] = user
	}
	var after model.AuthzState
	if err := db.First(&after, 1).Error; err != nil {
		return nil, err
	}
	if after.Version != state.Version {
		return nil, ErrUnavailable
	}
	return snapshot, nil
}

func StartPolicySync(frequency int) {
	if frequency <= 0 {
		return
	}
	for {
		time.Sleep(time.Duration(frequency) * time.Second)
		if _, err := currentSnapshot(); err != nil {
			common.SysError("failed to refresh authorization: " + err.Error())
		}
	}
}
