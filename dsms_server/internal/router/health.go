package router

import (
	"github.com/gin-gonic/gin"

	appLog "dsms-server/internal/pkg/logger"
)

func HealthRouter(r *gin.Engine) {
	r.GET("/health", func(c *gin.Context) {
		if appLog.Logger != nil {
			appLog.Logger.Debug("health check")
		}
		c.JSON(200, gin.H{"status": "ok", "service": "dsms-server"})
	})
}
