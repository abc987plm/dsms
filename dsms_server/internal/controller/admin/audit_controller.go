package admin

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// AuditController 管理端审计日志控制器
type AuditController struct {
	auditSvc *service.AuditService
}

func NewAuditController(svc *service.AuditService) *AuditController {
	return &AuditController{auditSvc: svc}
}

// ListLogs 审计日志分页查询
// @Summary 审计日志
// @Description 分页查询审计日志（支持按操作/对象/用户/时间范围过滤；需 audit:view 权限）
// @Tags 审计日志
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码" default(1)
// @Param size query int false "每页数量" default(20)
// @Param action query string false "操作（如 CREATE user）"
// @Param target_type query string false "对象类型（user/role/server/task/package/config）"
// @Param username query string false "操作人用户名"
// @Param start_time query string false "起始时间（2006-01-02 15:04:05）"
// @Param end_time query string false "结束时间（2006-01-02 15:04:05）"
// @Success 200 {object} response.PageData
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/audit/logs [get]
func (ctrl *AuditController) ListLogs(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}

	q := service.AuditLogQuery{
		Action:     c.Query("action"),
		TargetType: c.Query("target_type"),
		Username:   c.Query("username"),
	}

	// 时间范围解析（支持 2006-01-02 15:04:05 或 RFC3339）
	if s := c.Query("start_time"); s != "" {
		if t, err := parseTimeFlexible(s); err == nil {
			q.StartTime = &t
		} else {
			response.Fail(c, appErr.InvalidParams("start_time 格式无效（需 2006-01-02 15:04:05）"))
			return
		}
	}
	if e := c.Query("end_time"); e != "" {
		if t, err := parseTimeFlexible(e); err == nil {
			q.EndTime = &t
		} else {
			response.Fail(c, appErr.InvalidParams("end_time 格式无效（需 2006-01-02 15:04:05）"))
			return
		}
	}

	items, total, err := ctrl.auditSvc.ListLogs(c.Request.Context(), page, size, q)
	if err != nil {
		response.Fail(c, appErr.DBError("查询审计日志失败", err))
		return
	}
	response.SuccessPage(c, items, total, page, size)
}

// parseTimeFlexible 兼容 "2006-01-02 15:04:05" / "2006-01-02T15:04:05Z07:00" / "2006-01-02"
func parseTimeFlexible(s string) (time.Time, error) {
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, appErr.InvalidParams("时间格式无效")
}
