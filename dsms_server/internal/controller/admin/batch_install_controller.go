package admin

import (
	"io"
	"strconv"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/middleware"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// parseFileMaxBytes 导入文件大小上限（10MB）
const parseFileMaxBytes = 10 << 20

// BatchInstallController 批量安装客户端控制器
type BatchInstallController struct {
	svc              *service.BatchInstallService
	maxUploadBytes   int64
	installServerURL string // 目标机访问服务端用的地址（install.server_url，为空时按请求 Host 推断）
}

// NewBatchInstallController 创建批量安装控制器
// maxUploadBytes 为导入文件大小上限（取 storage.max_upload_size_mb，超过 10MB 时按 10MB）
// installServerURL 取 install.server_url：下发给目标机的安装命令中服务端地址必须目标机可达，
// 不能依赖管理端浏览器访问地址（NAT/代理场景二者不同）
func NewBatchInstallController(svc *service.BatchInstallService, maxUploadMB int, installServerURL string) *BatchInstallController {
	limit := int64(maxUploadMB) << 20
	if limit <= 0 || limit > parseFileMaxBytes {
		limit = parseFileMaxBytes
	}
	return &BatchInstallController{svc: svc, maxUploadBytes: limit, installServerURL: installServerURL}
}

// ParseImportFile 解析导入文件，返回预览（不含密码明文）
// @Summary 解析导入文件
// @Description 上传 CSV/XLSX 服务器清单，返回逐行校验预览（密码不回传，仅 has_password 标志）
// @Tags 批量安装
// @Accept multipart/form-data
// @Produce json
// @Security BearerAuth
// @Param file formData file true "CSV/XLSX 文件（字段：主机名、操作系统、IP地址、远程端口、远程用户、用户密码、sudo密码）"
// @Success 200 {object} response.Response{data=service.ImportPreview}
// @Failure 400 {object} response.Response "文件格式/内容错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/installs/parse [post]
func (ctrl *BatchInstallController) ParseImportFile(c *gin.Context) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, appErr.InvalidParams("缺少上传文件（字段名 file）"))
		return
	}
	if fileHeader.Size > ctrl.maxUploadBytes {
		response.Fail(c, appErr.InvalidParams("文件超过大小限制"))
		return
	}

	f, err := fileHeader.Open()
	if err != nil {
		response.Fail(c, appErr.InvalidParams("读取上传文件失败"))
		return
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, ctrl.maxUploadBytes+1))
	if err != nil {
		response.Fail(c, appErr.InvalidParams("读取上传文件失败"))
		return
	}
	if int64(len(data)) > ctrl.maxUploadBytes {
		response.Fail(c, appErr.InvalidParams("文件超过大小限制"))
		return
	}

	preview, err := ctrl.svc.ParseImportFile(fileHeader.Filename, data)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, preview)
}

// CreateJob 创建并启动批量安装任务
// @Summary 创建批量安装任务
// @Description 创建批量安装任务并异步执行（rows 来自导入预览数据回传，含密码；服务端 AES-256-GCM 加密落库，全终态后自动清除）
// @Tags 批量安装
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body service.CreateBatchInstallRequest true "任务信息"
// @Success 200 {object} response.Response{data=object} "data.job_id"
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/installs [post]
func (ctrl *BatchInstallController) CreateJob(c *gin.Context) {
	var req service.CreateBatchInstallRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	serverURL := resolveServerURL(c, ctrl.installServerURL)

	jobID, err := ctrl.svc.CreateJob(c.Request.Context(), &req, operatorID, serverURL)
	if err != nil {
		response.Fail(c, err)
		return
	}

	middleware.SetAuditMeta(c, "POST installs/create", "install_job", strconv.FormatInt(jobID, 10), req.JobName)
	response.Success(c, gin.H{"job_id": jobID})
}

// ListJobs 任务列表
// @Summary 批量安装任务列表
// @Description 分页查询批量安装任务（可按状态过滤）
// @Tags 批量安装
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码" default(1)
// @Param size query int false "每页数量" default(20)
// @Param status query string false "状态（pending/running/completed/partial/failed）"
// @Success 200 {object} response.PageData
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/installs [get]
func (ctrl *BatchInstallController) ListJobs(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}

	items, total, err := ctrl.svc.ListJobs(c.Request.Context(), page, size, c.Query("status"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessPage(c, items, total, page, size)
}

// GetJob 任务详情 + 目标分页
// @Summary 批量安装任务详情
// @Description 查询任务详情及目标明细分页（?page&size&status）
// @Tags 批量安装
// @Produce json
// @Security BearerAuth
// @Param id path int true "任务 ID"
// @Param page query int false "页码" default(1)
// @Param size query int false "每页数量" default(20)
// @Param status query string false "目标状态（pending/running/success/failed）"
// @Success 200 {object} response.Response
// @Failure 404 {object} response.Response "任务不存在"
// @Router /admin/installs/{id} [get]
func (ctrl *BatchInstallController) GetJob(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("任务 ID 无效"))
		return
	}

	job, err := ctrl.svc.GetJob(c.Request.Context(), id)
	if err != nil {
		response.Fail(c, err)
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}

	targets, total, err := ctrl.svc.GetTargets(c.Request.Context(), id, page, size, c.Query("status"))
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.Success(c, gin.H{
		"job":     job,
		"targets": gin.H{"items": targets, "total": total, "page": page, "page_size": size},
	})
}

// GetTargetLog 安装日志
// @Summary 安装目标日志
// @Description 查询单个目标的安装执行日志
// @Tags 批量安装
// @Produce json
// @Security BearerAuth
// @Param id path int true "任务 ID"
// @Param tid path int true "目标 ID"
// @Success 200 {object} response.Response{data=service.TargetLog}
// @Failure 404 {object} response.Response "目标不存在"
// @Router /admin/installs/{id}/targets/{tid}/log [get]
func (ctrl *BatchInstallController) GetTargetLog(c *gin.Context) {
	jobID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("任务 ID 无效"))
		return
	}
	targetID, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("目标 ID 无效"))
		return
	}

	log, err := ctrl.svc.GetTargetLog(c.Request.Context(), jobID, targetID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, log)
}

// RetryTarget 重试失败目标
// @Summary 重试安装目标
// @Description 重试指定失败目标（仅 failed 可重试；任务密码已清除时提示重新导入）
// @Tags 批量安装
// @Produce json
// @Security BearerAuth
// @Param id path int true "任务 ID"
// @Param tid path int true "目标 ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 404 {object} response.Response "任务/目标不存在"
// @Failure 409 {object} response.Response "状态不允许重试/密码已清除"
// @Router /admin/installs/{id}/targets/{tid}/retry [post]
func (ctrl *BatchInstallController) RetryTarget(c *gin.Context) {
	jobID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("任务 ID 无效"))
		return
	}
	targetID, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("目标 ID 无效"))
		return
	}

	if err := ctrl.svc.RetryTarget(c.Request.Context(), jobID, targetID, resolveServerURL(c, ctrl.installServerURL)); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "重试已开始")
}

// DeleteJob 删除任务
// @Summary 删除批量安装任务
// @Description 删除任务及其目标明细（仅终态任务可删，物理删除）
// @Tags 批量安装
// @Produce json
// @Security BearerAuth
// @Param id path int true "任务 ID"
// @Success 200 {object} response.Response
// @Failure 404 {object} response.Response "任务不存在"
// @Failure 409 {object} response.Response "任务仍在运行"
// @Router /admin/installs/{id} [delete]
func (ctrl *BatchInstallController) DeleteJob(c *gin.Context) {
	jobID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("任务 ID 无效"))
		return
	}

	if err := ctrl.svc.DeleteJob(c.Request.Context(), jobID); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "安装任务已删除")
}

// batchInstallTemplateCSV 批量安装 CSV 模板（UTF-8 BOM + 示例行）
const batchInstallTemplateCSV = "\xef\xbb\xbf" + // UTF-8 BOM
	"主机名,操作系统,IP地址,远程端口,远程用户,用户密码,sudo密码\n" +
	"web-server-01,linux,10.0.0.1,22,root,YourPassword123,\n" +
	"app-server-02,linux,10.0.0.2,,admin,YourPassword123,YourSudoPass456\n" +
	"win-server-03,windows,10.0.0.3,5985,administrator,YourPassword123,\n"

// DownloadTemplate 下载 CSV 导入模板
// @Summary 下载批量安装 CSV 模板
// @Description 返回带 BOM 的 UTF-8 CSV 模板文件，含表头和示例行
// @Tags 批量安装
// @Produce text/csv
// @Security BearerAuth
// @Success 200 {file} binary "CSV 文件"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/installs/template [get]
func (ctrl *BatchInstallController) DownloadTemplate(c *gin.Context) {
	c.Header("Content-Disposition", `attachment; filename="batch_install_template.csv"`)
	c.Data(200, "text/csv; charset=utf-8", []byte(batchInstallTemplateCSV))
}
