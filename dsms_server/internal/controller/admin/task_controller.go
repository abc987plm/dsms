package admin

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/middleware"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// TaskController 管理端任务控制器
type TaskController struct {
	taskSvc *service.TaskService
}

func NewTaskController(svc *service.TaskService) *TaskController {
	return &TaskController{taskSvc: svc}
}

// ListTasks 任务列表
// @Summary 任务列表
// @Description 分页查询任务（含绑定服务器数量；数据范围按当前用户服务器组过滤）
// @Tags 任务管理
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码" default(1)
// @Param size query int false "每页数量" default(20)
// @Param keyword query string false "关键字（任务名/ID/进程名）"
// @Param status query string false "状态（0禁用/1启用/2暂停）"
// @Success 200 {object} response.PageData
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/tasks [get]
func (ctrl *TaskController) ListTasks(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}

	items, total, err := ctrl.taskSvc.ListTasks(
		c.Request.Context(),
		page, size,
		c.Query("keyword"),
		c.Query("status"),
		middleware.GetGroupIDs(c),
	)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessPage(c, items, total, page, size)
}

// GetTask 任务详情（含绑定服务器列表）
// @Summary 任务详情
// @Description 查询任务详情，含绑定服务器列表（仅返回当前用户数据范围内的服务器）
// @Tags 任务管理
// @Produce json
// @Security BearerAuth
// @Param task_id path string true "任务 ID"
// @Success 200 {object} response.Response{data=service.TaskDetail}
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "任务不存在"
// @Router /admin/tasks/{task_id} [get]
func (ctrl *TaskController) GetTask(c *gin.Context) {
	taskID := c.Param("task_id")
	if taskID == "" {
		response.Fail(c, appErr.InvalidParams("缺少 task_id"))
		return
	}

	detail, err := ctrl.taskSvc.GetTaskDetail(c.Request.Context(), taskID, middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, detail)
}

// CreateTask 创建任务
// @Summary 创建任务
// @Description 创建任务并生成 task_id
// @Tags 任务管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body service.CreateTaskRequest true "任务信息"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 409 {object} response.Response "任务名已存在"
// @Router /admin/tasks [post]
func (ctrl *TaskController) CreateTask(c *gin.Context) {
	var req service.CreateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	task, err := ctrl.taskSvc.CreateTask(c.Request.Context(), &req, operatorID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, task)
}

// UpdateTask 更新任务
// @Summary 更新任务
// @Description 更新任务信息（参数变更后客户端下次拉取即生效，见 F3.5 热下发）
// @Tags 任务管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param task_id path string true "任务 ID"
// @Param body body service.UpdateTaskRequest true "任务更新字段"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "任务不存在"
// @Router /admin/tasks/{task_id} [put]
func (ctrl *TaskController) UpdateTask(c *gin.Context) {
	taskID := c.Param("task_id")
	if taskID == "" {
		response.Fail(c, appErr.InvalidParams("缺少 task_id"))
		return
	}

	var req service.UpdateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	task, err := ctrl.taskSvc.UpdateTask(c.Request.Context(), taskID, &req, operatorID, middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, task)
}

// DeleteTask 删除任务
// @Summary 删除任务
// @Description 删除任务（解绑全部服务器 + 清理 Redis 标记 + 物理删除）
// @Tags 任务管理
// @Produce json
// @Security BearerAuth
// @Param task_id path string true "任务 ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "任务不存在"
// @Router /admin/tasks/{task_id} [delete]
func (ctrl *TaskController) DeleteTask(c *gin.Context) {
	taskID := c.Param("task_id")
	if taskID == "" {
		response.Fail(c, appErr.InvalidParams("缺少 task_id"))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	if err := ctrl.taskSvc.DeleteTask(c.Request.Context(), taskID, operatorID, middleware.GetGroupIDs(c)); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "任务已删除")
}

// BindTask 绑定任务到服务器
// @Summary 绑定任务
// @Description 将任务绑定到服务器（单设备单任务约束；任务与服务器均须在当前用户数据范围内）
// @Tags 任务管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param task_id path string true "任务 ID"
// @Param body body object true "绑定请求" SchemaExample({"server_id":"srv-xxxx"})
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "任务或服务器不存在"
// @Failure 409 {object} response.Response "服务器已绑定任务或已绑定此任务"
// @Router /admin/tasks/{task_id}/bind [post]
func (ctrl *TaskController) BindTask(c *gin.Context) {
	taskID := c.Param("task_id")
	if taskID == "" {
		response.Fail(c, appErr.InvalidParams("缺少 task_id"))
		return
	}

	var req struct {
		ServerID string `json:"server_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	if err := ctrl.taskSvc.BindTask(c.Request.Context(), taskID, req.ServerID, operatorID, middleware.GetGroupIDs(c)); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "任务绑定成功")
}

// UnbindTask 解绑任务
// @Summary 解绑任务
// @Description 解绑任务与服务器的绑定关系（任务与服务器均须在当前用户数据范围内）
// @Tags 任务管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param task_id path string true "任务 ID"
// @Param body body object true "解绑请求" SchemaExample({"server_id":"srv-xxxx"})
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "任务或服务器不存在"
// @Router /admin/tasks/{task_id}/unbind [post]
func (ctrl *TaskController) UnbindTask(c *gin.Context) {
	taskID := c.Param("task_id")
	if taskID == "" {
		response.Fail(c, appErr.InvalidParams("缺少 task_id"))
		return
	}

	var req struct {
		ServerID string `json:"server_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	if err := ctrl.taskSvc.UnbindTask(c.Request.Context(), taskID, req.ServerID, operatorID, middleware.GetGroupIDs(c)); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "任务已解绑")
}

// PauseTask 暂停任务
// @Summary 暂停任务
// @Description 暂停任务（启用→暂停）。客户端跑完当前正在执行的 task 后，将不再接收该任务的新 task（不等同强制停止，禁用才是立即停止）
// @Tags 任务管理
// @Produce json
// @Security BearerAuth
// @Param task_id path string true "任务 ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "任务不存在"
// @Router /admin/tasks/{task_id}/pause [post]
func (ctrl *TaskController) PauseTask(c *gin.Context) {
	taskID := c.Param("task_id")
	if taskID == "" {
		response.Fail(c, appErr.InvalidParams("缺少 task_id"))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	if err := ctrl.taskSvc.PauseTask(c.Request.Context(), taskID, operatorID, middleware.GetGroupIDs(c)); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "任务已暂停（客户端跑完当前 task 后不再接收）")
}

// ResumeTask 恢复任务
// @Summary 恢复任务
// @Description 恢复任务（暂停/禁用→启用），恢复后继续向绑定且未完成的服务器分发任务
// @Tags 任务管理
// @Produce json
// @Security BearerAuth
// @Param task_id path string true "任务 ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "任务不存在"
// @Router /admin/tasks/{task_id}/resume [post]
func (ctrl *TaskController) ResumeTask(c *gin.Context) {
	taskID := c.Param("task_id")
	if taskID == "" {
		response.Fail(c, appErr.InvalidParams("缺少 task_id"))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	if err := ctrl.taskSvc.ResumeTask(c.Request.Context(), taskID, operatorID, middleware.GetGroupIDs(c)); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "任务已恢复启用")
}
