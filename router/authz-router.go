package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

func registerAuthzRoutes(apiRouter *gin.RouterGroup) {
	authzRoute := apiRouter.Group("/authz", middleware.AdminAuth())
	authzRoute.GET("/catalog", controller.GetPermissionCatalog)
	management := authzRoute.Group("", middleware.RootAuth(), middleware.DisableCache())
	management.GET("/roles", controller.ListAuthorizationRoles)
	management.GET("/roles/:key", controller.GetAuthorizationRole)
	management.GET("/roles/:key/users", controller.GetAuthorizationRoleMembers)
	management.GET("/users/:id/roles", controller.GetUserAuthorizationRoles)
	changes := management.Group("", middleware.CriticalRateLimit(), controller.AuthorizationChangeProof)
	changes.POST("/roles", controller.WriteAuthorizationRole)
	changes.PUT("/roles/:key", controller.WriteAuthorizationRole)
	changes.DELETE("/roles/:key", controller.DeleteAuthorizationRole)
	changes.POST("/roles/:key/clone", controller.CloneAuthorizationRole)
	changes.PUT("/users/:id/roles", controller.SetUserAuthorizationRoles)
}
