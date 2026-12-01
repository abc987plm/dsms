package admin

import (
	"github.com/gin-gonic/gin"

	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// BrandingController 品牌图片上传控制器
type BrandingController struct {
	brandingSvc *service.BrandingService
}

// NewBrandingController 创建品牌控制器实例
func NewBrandingController(svc *service.BrandingService) *BrandingController {
	return &BrandingController{brandingSvc: svc}
}

// UploadImage 上传品牌图片（Logo 或 Favicon）
// POST /api/v1/admin/configs/branding/upload
// Content-Type: multipart/form-data
// 字段：file（图片文件），type（"logo" 或 "favicon"）
func (ctrl *BrandingController) UploadImage(c *gin.Context) {
	imageType := c.PostForm("type")
	if imageType == "" {
		response.Fail(c, appErr.InvalidParams("缺少必填字段: type (logo 或 favicon)"))
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, appErr.InvalidParams("缺少上传文件 (字段名 file)"))
		return
	}

	result, err := ctrl.brandingSvc.SaveImage(fileHeader, imageType)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.Success(c, result)
}
