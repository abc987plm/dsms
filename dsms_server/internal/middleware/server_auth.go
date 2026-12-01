package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"

	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// ServerAuth ServerID 认证中间件
// 从 X-Server-ID 请求头中提取 ServerID，验证其在 Redis 缓存或数据库中的有效性
// 将 server_id 注入 gin.Context 供后续 handler 使用
func ServerAuth(authSvc *service.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		serverID := c.GetHeader("X-Server-ID")
		if serverID == "" {
			response.Fail(c, appErr.Unauthorized("缺少 X-Server-ID 请求头"))
			return
		}

		serverID = strings.TrimSpace(serverID)
		if !strings.HasPrefix(serverID, "srv-") {
			response.Fail(c, appErr.InvalidParams("ServerID 格式无效"))
			return
		}

		valid, err := authSvc.ValidateServerID(c.Request.Context(), serverID)
		if err != nil {
			response.FailMessage(c, appErr.CodeServerError, "服务器认证失败", 500)
			return
		}
		if !valid {
			response.Fail(c, appErr.Unauthorized("ServerID 未认证或已被吊销"))
			return
		}

		c.Set("server_id", serverID)
		c.Next()
	}
}

// GetServerID 从 context 中提取已认证的 ServerID
func GetServerID(c *gin.Context) string {
	if v, exists := c.Get("server_id"); exists {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}
