package admin

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/service"
)

// InstallController 客户端安装服务控制器
type InstallController struct {
	svc             *service.InstallService
	installServerURL string // 目标机访问服务端用的地址（install.server_url，为空时按请求 Host 推断）
}

// NewInstallController 创建安装控制器
// installServerURL 取 install.server_url：install.sh 中嵌入的服务端下载地址必须目标机可达
func NewInstallController(svc *service.InstallService, installServerURL string) *InstallController {
	return &InstallController{svc: svc, installServerURL: installServerURL}
}

// DownloadInstallScript 返回一键安装脚本（纯文本）
// GET /service/download/install.sh
func (ctrl *InstallController) DownloadInstallScript(c *gin.Context) {
	// 优先使用配置的目标机可达地址，未配置时从请求中推断
	serverURL := resolveServerURL(c, ctrl.installServerURL)

	c.Header("Content-Type", "text/plain; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.String(http.StatusOK, ctrl.svc.InstallScript(serverURL))
}

// DownloadPackage 服务端预编译客户端二进制包
// GET /service/download/packages/:filename
func (ctrl *InstallController) DownloadPackage(c *gin.Context) {
	filename := c.Param("filename")

	// 安全检查：防止路径穿越
	if filename == "" || contains(filename, "..") || contains(filename, "/") || contains(filename, "\\") {
		c.JSON(http.StatusBadRequest, gin.H{"code": http.StatusBadRequest, "message": "非法文件名"})
		return
	}

	// 二进制包存放路径：static/client/packages/
	filePath := filepath.Join("static", "client", "packages", filename)

	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{
			"code":    http.StatusNotFound,
			"message": fmt.Sprintf("安装包 %s 不存在，请联系管理员上传", filename),
		})
		return
	}

	// 支持部分下载（断点续传）
	c.FileAttachment(filePath, filename)
}

// resolveServerURL 确定下发给目标机的服务端地址：
// 优先使用配置项 install.server_url（目标机可达地址，NAT/代理部署下与管理端浏览器访问地址不同）；
// 未配置时回退为按当前请求 Host 推断（保持向后兼容）
func resolveServerURL(c *gin.Context, configured string) string {
	if s := strings.TrimSpace(configured); s != "" {
		return strings.TrimRight(s, "/")
	}
	return inferServerURL(c)
}

// inferServerURL 从请求中推断服务端完整 URL（scheme://host:port）
func inferServerURL(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}

	host := c.Request.Host
	if host == "" {
		host = c.GetHeader("Host")
	}
	if host == "" {
		host = "localhost:8080"
	}

	return fmt.Sprintf("%s://%s", scheme, host)
}

func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
