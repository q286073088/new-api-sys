package controller

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func GetPermissionCatalog(c *gin.Context) {
	// Catalog metadata is safe for staff; role membership and role administration
	// are available only through the root-protected management routes.
	common.ApiSuccess(c, gin.H{"resources": authz.Catalog(), "roles": []authz.RoleDescriptor{}, "role_management_enabled": common.GetEnvOrDefaultBool("AUTHZ_ROLE_MANAGEMENT_ENABLED", false)})
}

func ListAuthorizationRoles(c *gin.Context) {
	roles, err := authz.ListRoles()
	if err != nil {
		authorizationError(c, err)
		return
	}
	common.ApiSuccess(c, roles)
}

func GetAuthorizationRole(c *gin.Context) {
	role, err := authz.GetRole(c.Param("key"))
	if err != nil {
		authorizationError(c, err)
		return
	}
	common.ApiSuccess(c, role)
}

func WriteAuthorizationRole(c *gin.Context) {
	var input authz.RoleInput
	if err := common.DecodeJson(c.Request.Body, &input); err != nil {
		authorizationError(c, authz.ErrInvalidRole)
		return
	}
	key, change, err := authz.SaveRole(c.Param("key"), input)
	if err != nil {
		authorizationError(c, err)
		return
	}
	recordManageAuditFor(c, 0, "authorization.role.save", map[string]any{"role_key": key, "change": change})
	common.ApiSuccess(c, change.After)
}

func CloneAuthorizationRole(c *gin.Context) {
	var input struct {
		Name string `json:"name"`
	}
	if err := common.DecodeJson(c.Request.Body, &input); err != nil {
		authorizationError(c, authz.ErrInvalidRole)
		return
	}
	source, err := authz.GetRole(c.Param("key"))
	if err != nil {
		authorizationError(c, err)
		return
	}
	if source.Superuser {
		authorizationError(c, authz.ErrReadOnlyRole)
		return
	}
	key, change, err := authz.SaveRole("", authz.RoleInput{Name: input.Name, Description: source.Description, Enabled: true, Grants: source.Grants})
	if err != nil {
		authorizationError(c, err)
		return
	}
	recordManageAuditFor(c, 0, "authorization.role.clone", map[string]any{"source_role": source.Key, "role_key": key, "change": change})
	common.ApiSuccess(c, change.After)
}

func DeleteAuthorizationRole(c *gin.Context) {
	change, err := authz.DeleteRole(c.Param("key"))
	if err != nil {
		authorizationError(c, err)
		return
	}
	recordManageAuditFor(c, 0, "authorization.role.delete", map[string]any{"role_key": c.Param("key"), "change": change})
	common.ApiSuccess(c, nil)
}

func GetAuthorizationRoleMembers(c *gin.Context) {
	members, err := authz.RoleMembers(c.Param("key"))
	if err != nil {
		authorizationError(c, err)
		return
	}
	common.ApiSuccess(c, members)
}

func GetUserAuthorizationRoles(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		authorizationError(c, authz.ErrInvalidRole)
		return
	}
	user, err := model.GetUserById(id, false)
	if err != nil {
		authorizationError(c, err)
		return
	}
	keys, err := authz.AssignedRoleKeys(id)
	if err != nil {
		authorizationError(c, err)
		return
	}
	subject, err := authz.Resolve(id, user.Role)
	if err != nil {
		authorizationError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"role_keys": keys, "roles": subject.Roles, "permissions": subject.Permissions, "permissions_version": subject.Version})
}

func SetUserAuthorizationRoles(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		authorizationError(c, authz.ErrInvalidRole)
		return
	}
	var input struct {
		RoleKeys *[]string `json:"role_keys"`
	}
	if err := common.DecodeJson(c.Request.Body, &input); err != nil || input.RoleKeys == nil {
		authorizationError(c, authz.ErrInvalidRole)
		return
	}
	change, err := authz.AssignUserRoles(id, *input.RoleKeys)
	if err != nil {
		authorizationError(c, err)
		return
	}
	recordManageAuditFor(c, id, "authorization.user.assign", map[string]any{"change": change})
	common.ApiSuccess(c, gin.H{"role_keys": change.After})
}

// AuthorizationChangeProof uses the existing session-bound, single-use proof
// service. The exact body is restored for the typed handler after verification.
func AuthorizationChangeProof(c *gin.Context) {
	if !common.GetEnvOrDefaultBool("AUTHZ_ROLE_MANAGEMENT_ENABLED", false) {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"success": false, "code": "AUTHZ_ROLLOUT_DISABLED", "message": "Role management is disabled until every server is upgraded."})
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 65537))
	if err != nil || len(body) > 65536 {
		authorizationError(c, authz.ErrInvalidRole)
		return
	}
	context, err := common.Marshal(service.AuthorizationChangeContext{Method: c.Request.Method, Path: c.Request.URL.Path, Body: string(body)})
	if err != nil {
		authorizationError(c, err)
		return
	}
	if middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeAuthorizationChange, Context: context}) == nil {
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	c.Next()
}

func authorizationError(c *gin.Context, err error) {
	status, code, message := http.StatusInternalServerError, "AUTHZ_INTERNAL_ERROR", "Please try again later."
	switch {
	case errors.Is(err, authz.ErrRoleNotFound), errors.Is(err, gorm.ErrRecordNotFound):
		status, code, message = http.StatusNotFound, "AUTHZ_NOT_FOUND", authz.ErrRoleNotFound.Error()
	case errors.Is(err, authz.ErrReadOnlyRole):
		status, code, message = http.StatusForbidden, "AUTHZ_ROLE_PROTECTED", err.Error()
	case errors.Is(err, authz.ErrRoleInUse):
		status, code, message = http.StatusConflict, "AUTHZ_ROLE_IN_USE", err.Error()
	case errors.Is(err, authz.ErrInvalidRole), errors.Is(err, authz.ErrInvalidGrants), errors.Is(err, authz.ErrPersonalPermissions):
		status, code, message = http.StatusBadRequest, "AUTHZ_INVALID_INPUT", err.Error()
	case errors.Is(err, authz.ErrUnavailable):
		status, code, message = http.StatusServiceUnavailable, "AUTHZ_UNAVAILABLE", authz.ErrUnavailable.Error()
	default:
		_ = c.Error(err)
	}
	c.AbortWithStatusJSON(status, gin.H{"success": false, "code": code, "message": message})
}
