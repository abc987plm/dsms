package middleware

import (
	"github.com/gin-gonic/gin"

	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
)

// RequirePermissions 返回一个中间件，检查当前用户是否拥有指定权限之一
// 传入的权限 key 列表为 OR 关系：拥有其中任意一个即通过
// 如果传入空列表，则仅检查用户已登录（即 JWTAuth 已通过）
//
// 权限来源：JWT Claims 中的 permissions 字段（由 JWTAuth 中间件注入到 context）
func RequirePermissions(perms ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if len(perms) == 0 {
			c.Next()
			return
		}

		// super_admin 角色直接放行
		roles := GetRoles(c)
		for _, role := range roles {
			if role == "super_admin" {
				c.Next()
				return
			}
		}

		// 检查权限点
		userPerms := GetPermissions(c)
		if len(userPerms) == 0 {
			response.Fail(c, appErr.Forbidden("无访问权限"))
			return
		}

		permSet := make(map[string]bool, len(userPerms))
		for _, p := range userPerms {
			permSet[p] = true
		}

		for _, required := range perms {
			if permSet[required] {
				c.Next()
				return
			}
		}

		response.Fail(c, appErr.Forbidden("缺少权限: "+perms[0]))
	}
}

// RequireRole 检查用户是否拥有指定角色之一
func RequireRole(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		userRoles := GetRoles(c)
		if len(userRoles) == 0 {
			response.Fail(c, appErr.Forbidden("无访问权限"))
			return
		}

		roleSet := make(map[string]bool, len(userRoles))
		for _, r := range userRoles {
			roleSet[r] = true
		}

		for _, required := range roles {
			if roleSet[required] {
				c.Next()
				return
			}
		}

		response.Fail(c, appErr.Forbidden("需要角色: "+roles[0]))
	}
}
