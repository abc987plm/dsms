package middleware

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/dao/cache"
)

// AdminRateLimit 管理 API 限流（按客户端 IP 计数）
// 仅对写操作（POST/PUT/DELETE/PATCH）计数，GET 请求放行
// limitPerMin <= 0 时跳过限流
func AdminRateLimit(rc *cache.RedisCache, limitPerMin int) gin.HandlerFunc {
	return func(c *gin.Context) {
		if rc == nil || limitPerMin <= 0 || c.Request.Method == http.MethodGet {
			c.Next()
			return
		}
		ip := c.ClientIP()
		allowed, err := rc.CheckRateLimit(c.Request.Context(), "admin:write:ip:"+ip, limitPerMin, time.Minute)
		if err != nil {
			// 限流组件故障时放行，避免级联故障
			c.Next()
			return
		}
		if !allowed {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"code":    http.StatusTooManyRequests,
				"message": "请求过于频繁，请稍后再试",
			})
			return
		}
		c.Next()
	}
}

// LoginRateLimit 登录/刷新令牌接口限流（按 IP，阈值更严格）
// 仅对 POST 生效；非 POST 放行
func LoginRateLimit(rc *cache.RedisCache, limitPerMin int) gin.HandlerFunc {
	return func(c *gin.Context) {
		if rc == nil || limitPerMin <= 0 || c.Request.Method != http.MethodPost {
			c.Next()
			return
		}
		ip := c.ClientIP()
		allowed, err := rc.CheckRateLimit(c.Request.Context(), "login:ip:"+ip, limitPerMin, time.Minute)
		if err != nil {
			c.Next()
			return
		}
		if !allowed {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"code":    http.StatusTooManyRequests,
				"message": "登录尝试过于频繁，请稍后再试",
			})
			return
		}
		c.Next()
	}
}
