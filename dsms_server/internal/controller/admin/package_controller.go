package admin

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/middleware"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// PackageController 管理端二进制包控制器
type PackageController struct {
	packageSvc *service.PackageService
}

func NewPackageController(svc *service.PackageService) *PackageController {
	return &PackageController{packageSvc: svc}
}

// ListPackages 包列表
// @Summary 包列表
// @Description 分页查询任务二进制包（全局资源，不按组隔离；需 package:view 权限）
// @Tags 二进制包管理
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码" default(1)
// @Param size query int false "每页数量" default(20)
// @Param keyword query string false "关键字（包名/版本）"
// @Param source query string false "来源（external）"
// @Success 200 {object} response.PageData
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/packages [get]
func (ctrl *PackageController) ListPackages(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}

	items, total, err := ctrl.packageSvc.ListPackages(
		c.Request.Context(),
		page, size,
		c.Query("keyword"),
		c.Query("source"),
	)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessPage(c, items, total, page, size)
}

// GetPackage 包详情
// @Summary 包详情
// @Description 查询二进制包详情（全局资源，不按组隔离）
// @Tags 二进制包管理
// @Produce json
// @Security BearerAuth
// @Param id path int true "包 ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "包不存在"
// @Router /admin/packages/{id} [get]
func (ctrl *PackageController) GetPackage(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("包 ID 无效"))
		return
	}

	pkg, err := ctrl.packageSvc.GetPackage(c.Request.Context(), id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, pkg)
}

// UploadPackage 上传二进制包
// @Summary 上传二进制包
// @Description 上传任务二进制包（multipart/form-data；计算 SHA-256 校验和；需 package:upload 权限）
// @Tags 二进制包管理
// @Accept multipart/form-data
// @Produce json
// @Security BearerAuth
// @Param package_name formData string true "包名"
// @Param version formData string true "版本号"
// @Param os_arch formData string true "架构（linux-amd64/linux-arm64/windows-amd64）"
// @Param description formData string false "描述"
// @Param file formData file true "二进制文件"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 409 {object} response.Response "包已存在"
// @Router /admin/packages/upload [post]
func (ctrl *PackageController) UploadPackage(c *gin.Context) {
	// 1. 解析表单字段
	req := &service.UploadPackageRequest{
		PackageName: c.PostForm("package_name"),
		Version:     c.PostForm("version"),
		OSArch:      c.PostForm("os_arch"),
		Description: c.PostForm("description"),
	}
	if req.PackageName == "" || req.Version == "" || req.OSArch == "" {
		response.Fail(c, appErr.InvalidParams("缺少必填字段: package_name/version/os_arch"))
		return
	}
	if !service.ValidateOSArch(req.OSArch) {
		response.Fail(c, appErr.InvalidParams("os_arch 仅支持 linux-amd64/linux-arm64/windows-amd64"))
		return
	}

	// 2. 获取文件
	fileHeader, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, appErr.InvalidParams("缺少上传文件 (字段名 file)"))
		return
	}

	// 3. 打开文件流
	file, err := fileHeader.Open()
	if err != nil {
		response.Fail(c, appErr.ServerError("读取上传文件失败"))
		return
	}
	defer file.Close()

	// 4. 服务层保存
	operatorID := int64(middleware.GetUserID(c))
	pkg, err := ctrl.packageSvc.UploadPackage(
		c.Request.Context(),
		req,
		fileHeader.Size,
		file,
		operatorID,
	)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, pkg)
}

// DeletePackage 删除包
// @Summary 删除二进制包
// @Description 删除二进制包（有启用的任务引用时禁止删除；需 package:delete 权限）
// @Tags 二进制包管理
// @Produce json
// @Security BearerAuth
// @Param id path int true "包 ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "包不存在"
// @Failure 409 {object} response.Response "被任务引用无法删除"
// @Router /admin/packages/{id} [delete]
func (ctrl *PackageController) DeletePackage(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("包 ID 无效"))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	if err := ctrl.packageSvc.DeletePackage(c.Request.Context(), id, operatorID); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "二进制包已删除")
}
