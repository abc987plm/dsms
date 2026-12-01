package middleware

import (
	"github.com/gin-gonic/gin"

	"dsms-server/internal/pkg/idgen"
)

func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		rid := c.GetHeader("X-Request-Id")
		if rid == "" {
			rid = idgen.RandomID("req")
		}
		c.Set("RequestID", rid)
		c.Header("X-Request-Id", rid)
		c.Next()
	}
}
