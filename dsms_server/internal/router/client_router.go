package router

import (
	"github.com/gin-gonic/gin"

	"dsms-server/internal/container"
	clientCtrl "dsms-server/internal/controller/client"
	"dsms-server/internal/middleware"
)

func RegisterClientRoutes(r *gin.RouterGroup, c *container.Container) {
	client := r.Group("/client")
	client.Use(middleware.RequestID())
	client.Use(middleware.Recovery())

	// Health (public)
	client.GET("/health", clientCtrl.ClientHealth)

	// Auth: public routes (no ServerID required)
	client.POST("/register", c.ClientAuthCtrl.Register)
	client.GET("/auth/status", c.ClientAuthCtrl.AuthStatus)

	// Protected routes (ServerID required)
	protected := client.Group("")
	protected.Use(middleware.ServerAuth(c.AuthSvc))
	{
		// ===== ST03: 任务拉取 =====
		protected.GET("/task", c.ClientTaskCtrl.GetTask)

		// ===== ST03: 状态/心跳上报 =====
		protected.POST("/status", c.ClientStatusCtrl.ReportStatus)

		// ===== ST03: 二进制包下载 =====
		protected.GET("/package/download", c.ClientPackageCtrl.Download)
	}
}
