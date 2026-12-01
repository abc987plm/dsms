package admin

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/middleware"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// MonitorController 管理端监控控制器（ECharts 大屏数据源）
type MonitorController struct {
	monitorSvc *service.MonitorService
}

func NewMonitorController(svc *service.MonitorService) *MonitorController {
	return &MonitorController{monitorSvc: svc}
}

// Overview 监控总览
// @Summary 监控总览
// @Description 监控大屏总览统计（服务器/任务/告警/按组统计；数据范围按当前用户服务器组过滤）
// @Tags 监控
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response{data=service.MonitorOverview}
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/monitor/overview [get]
func (ctrl *MonitorController) Overview(c *gin.Context) {
	o, err := ctrl.monitorSvc.Overview(c.Request.Context(), middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, appErr.DBError("查询监控总览失败", err))
		return
	}
	response.Success(c, o)
}

// ServerTrend 单台服务器指标趋势
// @Summary 服务器指标趋势
// @Description 查询单台服务器指定时间窗口的指标趋势（TDengine 降采样；须在数据范围内）
// @Tags 监控
// @Produce json
// @Security BearerAuth
// @Param server_id path string true "服务器 ID"
// @Param minutes query int false "回溯窗口（分钟）" default(60)
// @Param interval query string false "降采样粒度（1m/5m/1h/1d）" default(5m)
// @Success 200 {object} response.Response{data=service.ServerTrend}
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "服务器不存在"
// @Router /admin/monitor/servers/{server_id}/trend [get]
func (ctrl *MonitorController) ServerTrend(c *gin.Context) {
	serverID := c.Param("server_id")
	if serverID == "" {
		response.Fail(c, appErr.InvalidParams("缺少 server_id"))
		return
	}
	minutes, _ := strconv.Atoi(c.DefaultQuery("minutes", "60"))
	interval := c.DefaultQuery("interval", "5m")

	trend, err := ctrl.monitorSvc.ServerTrend(c.Request.Context(), serverID, minutes, interval, middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, trend)
}

// GroupTrend 服务器组聚合指标趋势
// @Summary 服务器组指标趋势
// @Description 查询服务器组（group_id=0 为全部服务器）指定时间窗口的聚合指标趋势（TDengine 降采样；数据范围按当前用户服务器组过滤）
// @Tags 监控
// @Produce json
// @Security BearerAuth
// @Param group_id path int true "服务器组 ID（0=全部服务器）"
// @Param minutes query int false "回溯窗口（分钟）" default(60)
// @Param interval query string false "降采样粒度（1m/5m/15m/1h/1d）" default(5m)
// @Success 200 {object} response.Response{data=service.GroupTrend}
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "服务器组不存在"
// @Router /admin/monitor/groups/{group_id}/trend [get]
func (ctrl *MonitorController) GroupTrend(c *gin.Context) {
	groupID, err := strconv.ParseInt(c.Param("group_id"), 10, 64)
	if err != nil || groupID < 0 {
		response.Fail(c, appErr.InvalidParams("group_id 无效"))
		return
	}
	minutes, _ := strconv.Atoi(c.DefaultQuery("minutes", "60"))
	interval := c.DefaultQuery("interval", "5m")

	trend, err := ctrl.monitorSvc.GroupTrend(c.Request.Context(), groupID, minutes, interval, middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, trend)
}

// RealtimeList 所有在线服务器实时状态
// @Summary 实时状态列表
// @Description 在线服务器实时状态（CPU/内存/磁盘/负载/心跳；数据范围按当前用户服务器组过滤）
// @Tags 监控
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response{data=[]service.ServerRealtime}
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/monitor/realtime [get]
func (ctrl *MonitorController) RealtimeList(c *gin.Context) {
	list, err := ctrl.monitorSvc.RealtimeList(c.Request.Context(), middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, appErr.DBError("查询实时状态失败", err))
		return
	}
	response.Success(c, list)
}

// LoadEvents 负载事件列表
// @Summary 负载事件列表
// @Description 查询服务器负载超阈值事件（数据范围按当前用户服务器组过滤）
// @Tags 监控
// @Produce json
// @Security BearerAuth
// @Param server_id query string false "按服务器过滤（空则查询范围内全部）"
// @Param minutes query int false "回溯窗口（分钟）" default(60)
// @Param limit query int false "返回条数" default(100)
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/monitor/load-events [get]
func (ctrl *MonitorController) LoadEvents(c *gin.Context) {
	minutes, _ := strconv.Atoi(c.DefaultQuery("minutes", "60"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	events, err := ctrl.monitorSvc.LoadEvents(c.Request.Context(), c.Query("server_id"), minutes, limit, middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, events)
}

// ListAlerts 告警列表
// @Summary 告警列表
// @Description 分页查询告警（数据范围按当前用户服务器组过滤）
// @Tags 监控
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码" default(1)
// @Param size query int false "每页数量" default(20)
// @Param severity query string false "级别（critical/warning）"
// @Param acknowledged query string false "确认状态（0/1）"
// @Param server_id query string false "按服务器过滤"
// @Success 200 {object} response.PageData
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/monitor/alerts [get]
func (ctrl *MonitorController) ListAlerts(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}

	items, total, err := ctrl.monitorSvc.ListAlerts(c.Request.Context(), page, size, service.AlertListQuery{
		Severity:     c.Query("severity"),
		Acknowledged: c.Query("acknowledged"),
		ServerID:     c.Query("server_id"),
	}, middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, appErr.DBError("查询告警列表失败", err))
		return
	}
	response.SuccessPage(c, items, total, page, size)
}

// AckAlert 确认告警
// @Summary 确认告警
// @Description 确认告警（须在数据范围内）
// @Tags 监控
// @Produce json
// @Security BearerAuth
// @Param id path int true "告警 ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "告警不存在"
// @Failure 409 {object} response.Response "告警已确认"
// @Router /admin/monitor/alerts/{id}/ack [post]
func (ctrl *MonitorController) AckAlert(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("告警 ID 无效"))
		return
	}
	operatorID := int64(middleware.GetUserID(c))
	middleware.SetAuditMeta(c, "ACK alert", "monitor", strconv.FormatInt(id, 10), "")
	if err := ctrl.monitorSvc.AckAlert(c.Request.Context(), id, operatorID, middleware.GetGroupIDs(c)); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "告警已确认")
}

// TaskExecutions 任务执行监控列表
// @Summary 任务执行监控
// @Description 查询任务在各设备上的执行状态（TDengine st_task_exec_status；数据范围按当前用户服务器组过滤）
// @Tags 监控
// @Produce json
// @Security BearerAuth
// @Param server_id query string false "按服务器过滤"
// @Param task_id query string false "按任务过滤"
// @Param status query string false "按状态过滤（running/stopped/error/finished）"
// @Param minutes query int false "回溯窗口（分钟）" default(60)
// @Param page query int false "页码" default(1)
// @Param size query int false "每页数量" default(20)
// @Success 200 {object} response.PageData
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/monitor/task-executions [get]
func (ctrl *MonitorController) TaskExecutions(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	minutes, _ := strconv.Atoi(c.DefaultQuery("minutes", "60"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}

	items, total, err := ctrl.monitorSvc.TaskExecutions(c.Request.Context(), service.TaskExecutionQuery{
		ServerID: c.Query("server_id"),
		TaskID:   c.Query("task_id"),
		Status:   c.Query("status"),
		Minutes:  minutes,
		Page:     page,
		Size:     size,
	}, middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessPage(c, items, total, page, size)
}
