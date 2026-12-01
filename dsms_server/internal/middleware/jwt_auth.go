package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/dao/cache"
	appErr "dsms-server/internal/pkg/errors"
	appJWT "dsms-server/internal/pkg/jwt"
	"dsms-server/internal/pkg/response"
)

// JWTAuth JWT 认证中间件
// 从 Authorization: Bearer <token> 头中解析 JWT，验证有效性
// 将 user_id, username, roles 注入 gin.Context
func JWTAuth(jwtMgr *appJWT.Manager, rc *cache.RedisCache) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 1. 提取 token
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			response.Fail(c, appErr.Unauthorized("缺少认证令牌"))
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			response.Fail(c, appErr.Unauthorized("认证令牌格式错误"))
			return
		}

		tokenStr := strings.TrimSpace(parts[1])
		if tokenStr == "" {
			response.Fail(c, appErr.Unauthorized("认证令牌为空"))
			return
		}

		// 2. 解析 token
		claims, err := jwtMgr.ParseAccessToken(tokenStr)
		if err != nil {
			response.Fail(c, appErr.Unauthorized("认证令牌无效或已过期"))
			return
		}

		// 3. 检查 JWT 黑名单（登出后 token 失效）
		if claims.ID != "" {
			blacklisted, err := rc.IsJWTBlacklisted(c.Request.Context(), claims.ID)
			if err == nil && blacklisted {
				response.Fail(c, appErr.Unauthorized("认证令牌已被撤销"))
				return
			}
		}

		// 4. 注入用户信息到 context
		c.Set("user_id", claims.UserID)
		c.Set("username", claims.Username)
		c.Set("roles", claims.Roles)
		c.Set("permissions", claims.Permissions)
		c.Set("group_ids", claims.GroupIDs)
		c.Set("jti", claims.ID)
		c.Set("token_exp", claims.ExpiresAt.Time.Unix())

		c.Next()
	}
}

// GetUserID 从 context 中获取当前登录用户 ID
func GetUserID(c *gin.Context) uint64 {
	if v, exists := c.Get("user_id"); exists {
		if id, ok := v.(uint64); ok {
			return id
		}
	}
	return 0
}

// GetUsername 从 context 中获取当前登录用户名
func GetUsername(c *gin.Context) string {
	if v, exists := c.Get("username"); exists {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// GetRoles 从 context 中获取当前用户角色列表
func GetRoles(c *gin.Context) []string {
	if v, exists := c.Get("roles"); exists {
		if roles, ok := v.([]string); ok {
			return roles
		}
	}
	return nil
}

// GetPermissions 从 context 中获取当前用户权限列表
func GetPermissions(c *gin.Context) []string {
	if v, exists := c.Get("permissions"); exists {
		if perms, ok := v.([]string); ok {
			return perms
		}
	}
	return nil
}

// GetGroupIDs 从 context 中获取当前用户数据范围（group_ids）
// 含 appJWT.ScopeAll(-1) 表示全量；空表示无任何组数据
func GetGroupIDs(c *gin.Context) []int64 {
	if v, exists := c.Get("group_ids"); exists {
		if ids, ok := v.([]int64); ok {
			return ids
		}
	}
	return nil
}

// IsScopeAll 判断数据范围是否全量（内置角色）
func IsScopeAll(ids []int64) bool {
	for _, id := range ids {
		if id == appJWT.ScopeAll {
			return true
		}
	}
	return false
}

// TokenExpiry 返回 token 过期时间戳（用于响应头）
func TokenExpiry(c *gin.Context) int64 {
	if v, exists := c.Get("token_exp"); exists {
		if ts, ok := v.(int64); ok {
			return ts
		}
	}
	return 0
}
