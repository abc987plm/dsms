package router

import (
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"go.uber.org/zap"

	appConfig "dsms-server/internal/config"
	"dsms-server/internal/container"
	appLog "dsms-server/internal/pkg/logger"

	_ "dsms-server/docs" // swag 生成的 OpenAPI 文档
)

func Setup(cfg appConfig.ServerConfig, c *container.Container) *gin.Engine {
	if cfg.Mode == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()

	// Static file serving for branding images
	r.Static("/static", "./static")

	// Client download service (public, no auth)
	RegisterServiceRoutes(r, c)

	// Global health endpoint
	HealthRouter(r)

	// API v1
	v1 := r.Group("/api/v1")
	{
		RegisterClientRoutes(v1, c)
		RegisterAdminRoutes(v1, c)
	}

	// 前端大屏静态托管 + SPA 回退（须在 API 路由之后注册 NoRoute）
	RegisterWebRoutes(r)

	// Swagger OpenAPI 文档（A8；由 server.swagger.enabled 控制，生产默认关闭）
	if cfg.Swagger.Enabled {
		r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
		if appLog.Logger != nil {
			appLog.Logger.Info("Swagger UI enabled", zap.String("url", "/swagger/index.html"))
		}
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("Router initialized",
			zap.String("mode", cfg.Mode),
			zap.Int("port", cfg.Port),
		)
	}

	return r
}
