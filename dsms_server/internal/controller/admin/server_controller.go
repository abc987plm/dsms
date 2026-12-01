package admin

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/middleware"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// ServerController 管理端服务器设备控制器
type ServerController struct {
	serverSvc *service.ServerService
}

func NewServerController(svc *service.ServerService) *ServerController {
	return &ServerController{serverSvc: svc}
}

// ListServers 服务器列表
// @Summary 服务器列表
// @Description 分页查询服务器（含在线状态与绑定任务；数据范围按当前用户服务器组过滤）
// @Tags 服务器管理
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码" default(1)
// @Param size query int false "每页数量" default(20)
// @Param keyword query string false "关键字（主机名/ID/IP）"
// @Param status query string false "状态（0/1）"
// @Param group_id query int false "按组过滤"
// @Success 200 {object} response.PageData
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/servers [get]
func (ctrl *ServerController) ListServers(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}

	items, total, err := ctrl.serverSvc.ListServers(
		c.Request.Context(),
		page, size,
		c.Query("keyword"),
		c.Query("status"),
		c.Query("group_id"),
		middleware.GetGroupIDs(c),
	)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessPage(c, items, total, page, size)
}

// GetServer 服务器详情
// @Summary 服务器详情
// @Description 查询服务器详情（含实时状态与绑定任务；须在数据范围内）
// @Tags 服务器管理
// @Produce json
// @Security BearerAuth
// @Param server_id path string true "服务器 ID"
// @Success 200 {object} response.Response{data=service.ServerDetail}
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "服务器不存在"
// @Router /admin/servers/{server_id} [get]
func (ctrl *ServerController) GetServer(c *gin.Context) {
	serverID := c.Param("server_id")
	if serverID == "" {
		response.Fail(c, appErr.InvalidParams("缺少 server_id"))
		return
	}

	detail, err := ctrl.serverSvc.GetServerDetail(c.Request.Context(), serverID, middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, detail)
}

// CreateServer 手动添加服务器
// @Summary 创建服务器
// @Description 手动添加服务器（受限用户只能将服务器加入其数据范围内的组）
// @Tags 服务器管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body service.CreateServerRequest true "服务器信息"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限/无权操作该组"
// @Failure 409 {object} response.Response "MAC 已被使用"
// @Router /admin/servers [post]
func (ctrl *ServerController) CreateServer(c *gin.Context) {
	var req service.CreateServerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	srv, err := ctrl.serverSvc.CreateServer(c.Request.Context(), &req, operatorID, middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, srv)
}

// UpdateServer 编辑服务器
// @Summary 更新服务器
// @Description 编辑服务器信息（禁用时吊销认证并解绑任务；须在数据范围内）
// @Tags 服务器管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param server_id path string true "服务器 ID"
// @Param body body service.UpdateServerRequest true "服务器更新字段"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "服务器不存在"
// @Router /admin/servers/{server_id} [put]
func (ctrl *ServerController) UpdateServer(c *gin.Context) {
	serverID := c.Param("server_id")
	if serverID == "" {
		response.Fail(c, appErr.InvalidParams("缺少 server_id"))
		return
	}

	var req service.UpdateServerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	srv, err := ctrl.serverSvc.UpdateServer(c.Request.Context(), serverID, &req, operatorID, middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, srv)
}

// BatchSetGroup 批量移动服务器到分组
// @Summary 批量移动服务器到分组
// @Description 批量将多台服务器移动到指定分组（group_id=0 表示移出分组；须在数据范围内；需 server:edit 权限）。单台失败不影响其余，返回成功/失败明细
// @Tags 服务器管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body object true "批量分组请求" SchemaExample({"server_ids":["srv-a","srv-b"],"group_id":3})
// @Success 200 {object} response.Response{data=service.BatchSetGroupResult}
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/servers/group-batch [post]
func (ctrl *ServerController) BatchSetGroup(c *gin.Context) {
	var req struct {
		ServerIDs []string `json:"server_ids" binding:"required,min=1,max=500,dive"`
		GroupID   int64    `json:"group_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	result, err := ctrl.serverSvc.BatchSetGroup(c.Request.Context(), req.ServerIDs, req.GroupID, operatorID, middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, result)
}

// DeleteServer 删除服务器
// @Summary 删除服务器
// @Description 删除服务器（解绑任务 + 清理 Redis + 软删除；须在数据范围内）
// @Tags 服务器管理
// @Produce json
// @Security BearerAuth
// @Param server_id path string true "服务器 ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "服务器不存在"
// @Router /admin/servers/{server_id} [delete]
func (ctrl *ServerController) DeleteServer(c *gin.Context) {
	serverID := c.Param("server_id")
	if serverID == "" {
		response.Fail(c, appErr.InvalidParams("缺少 server_id"))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	if err := ctrl.serverSvc.DeleteServer(c.Request.Context(), serverID, operatorID, middleware.GetGroupIDs(c)); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "服务器已删除")
}

// ListGroups 服务器组列表
// @Summary 服务器组列表
// @Description 查询服务器组（受限用户仅返回其数据范围内的组）
// @Tags 服务器组管理
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/servers/groups/list [get]
func (ctrl *ServerController) ListGroups(c *gin.Context) {
	groups, err := ctrl.serverSvc.ListGroups(c.Request.Context(), middleware.GetGroupIDs(c))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, groups)
}

// CreateGroup 创建服务器组
// @Summary 创建服务器组
// @Description 创建服务器组（管理操作，需 server:edit 权限）
// @Tags 服务器组管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body object true "组信息" SchemaExample({"group_name":"生产环境","description":"生产集群"})
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 409 {object} response.Response "组名已存在"
// @Router /admin/servers/groups/create [post]
func (ctrl *ServerController) CreateGroup(c *gin.Context) {
	var req struct {
		GroupName   string `json:"group_name" binding:"required,min=1,max=64"`
		Description string `json:"description"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	g, err := ctrl.serverSvc.CreateGroup(c.Request.Context(), req.GroupName, req.Description)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, g)
}

// UpdateGroup 更新服务器组
// @Summary 更新服务器组
// @Description 更新服务器组名称与描述（管理操作，需 server:edit 权限）
// @Tags 服务器组管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "组 ID"
// @Param body body object true "组更新字段" SchemaExample({"group_name":"生产环境"})
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "组不存在"
// @Router /admin/servers/groups/{id} [put]
func (ctrl *ServerController) UpdateGroup(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("组 ID 无效"))
		return
	}

	var req struct {
		GroupName   string `json:"group_name"`
		Description string `json:"description"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	g, err := ctrl.serverSvc.UpdateGroup(c.Request.Context(), id, req.GroupName, req.Description)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, g)
}

// DeleteGroup 删除服务器组
// @Summary 删除服务器组
// @Description 删除服务器组（组内仍有服务器时禁止删除；管理操作，需 server:delete 权限）
// @Tags 服务器组管理
// @Produce json
// @Security BearerAuth
// @Param id path int true "组 ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "组不存在"
// @Failure 409 {object} response.Response "组内仍有服务器"
// @Router /admin/servers/groups/{id} [delete]
func (ctrl *ServerController) DeleteGroup(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("组 ID 无效"))
		return
	}

	if err := ctrl.serverSvc.DeleteGroup(c.Request.Context(), id); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "服务器组已删除")
}
