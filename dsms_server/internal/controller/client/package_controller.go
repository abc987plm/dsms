package client

import (
	"os"
	"strconv"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/middleware"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// PackageController 客户端包下载控制器
type PackageController struct {
	clientSvc *service.ClientService
}

func NewPackageController(svc *service.ClientService) *PackageController {
	return &PackageController{clientSvc: svc}
}

// Download 客户端下载任务二进制包
// GET /api/v1/client/package/download?package_id=123 (X-Server-ID: srv-xxx)
func (ctrl *PackageController) Download(c *gin.Context) {
	serverID := middleware.GetServerID(c)
	if serverID == "" {
		response.FailMessage(c, "UNAUTHORIZED", "缺少已认证的 ServerID", 401)
		return
	}

	packageID, err := strconv.ParseInt(c.Query("package_id"), 10, 64)
	if err != nil || packageID <= 0 {
		response.Fail(c, appErr.InvalidParams("package_id 参数无效"))
		return
	}

	pkg, err := ctrl.clientSvc.DownloadPackage(c.Request.Context(), serverID, packageID)
	if err != nil {
		response.Fail(c, err)
		return
	}

	// 发送文件
	fi, err := os.Stat(pkg.FilePath)
	if err != nil {
		response.Fail(c, appErr.NotFound("包文件不存在"))
		return
	}

	fileName := pkg.PackageName + "-" + pkg.Version + "-" + pkg.OSArch
	c.Header("X-Checksum-SHA256", pkg.SHA256)
	c.Header("X-Package-Version", pkg.Version)
	c.FileAttachment(pkg.FilePath, fileName)
	_ = fi
}
