package router

import (
	"github.com/gin-gonic/gin"

	"dsms-server/internal/container"
)

// RegisterServiceRoutes 注册客户端安装服务路由（公开，无需认证）
//
//	GET /service/download/install.sh          → 一键安装脚本（自动检测架构）
//	GET /service/download/packages/:filename  → 预编译客户端二进制包
func RegisterServiceRoutes(r *gin.Engine, c *container.Container) {
	svc := r.Group("/service/download")
	{
		svc.GET("/install.sh", c.AdminInstallCtrl.DownloadInstallScript)
		svc.GET("/packages/:filename", c.AdminInstallCtrl.DownloadPackage)
	}
}
