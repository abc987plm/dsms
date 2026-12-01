package admin

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/middleware"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// RoleController 管理端角色控制器
type RoleController struct {
	userSvc *service.UserService
}

func NewRoleController(svc *service.UserService) *RoleController {
	return &RoleController{userSvc: svc}
}

// ListRoles 角色列表
// @Summary 角色列表
// @Description 查询全部角色（含内置角色标记；需 role:view 权限）
// @Tags 角色与权限
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/roles [get]
func (ctrl *RoleController) ListRoles(c *gin.Context) {
	roles, err := ctrl.userSvc.ListRoles(c.Request.Context())
	if err != nil {
		response.Fail(c, appErr.DBError("查询角色列表失败", err))
		return
	}
	response.Success(c, roles)
}

// GetRole 角色详情（含权限 ID 与组范围）
// @Summary 角色详情
// @Description 查询角色详情（含权限与服务器组范围；需 role:view 权限）
// @Tags 角色与权限
// @Produce json
// @Security BearerAuth
// @Param id path int true "角色 ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "角色不存在"
// @Router /admin/roles/{id} [get]
func (ctrl *RoleController) GetRole(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("角色 ID 无效"))
		return
	}
	detail, err := ctrl.userSvc.GetRoleDetail(c.Request.Context(), id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, detail)
}

// CreateRole 创建角色
// @Summary 创建角色
// @Description 创建自定义角色并绑定权限（需 role:manage 权限）
// @Tags 角色与权限
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body service.CreateRoleRequest true "角色信息"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 409 {object} response.Response "角色名已存在"
// @Router /admin/roles [post]
func (ctrl *RoleController) CreateRole(c *gin.Context) {
	var req service.CreateRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}
	middleware.SetAuditMeta(c, "CREATE role", "role", "", req.RoleName)
	r, err := ctrl.userSvc.CreateRole(c.Request.Context(), &req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, r)
}

// UpdateRole 更新角色
// @Summary 更新角色
// @Description 更新角色名称/描述/权限（需 role:manage 权限）
// @Tags 角色与权限
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "角色 ID"
// @Param body body service.UpdateRoleRequest true "角色更新字段"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "角色不存在"
// @Router /admin/roles/{id} [put]
func (ctrl *RoleController) UpdateRole(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("角色 ID 无效"))
		return
	}
	var req service.UpdateRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}
	middleware.SetAuditMeta(c, "UPDATE role", "role", strconv.FormatInt(id, 10), "")
	r, err := ctrl.userSvc.UpdateRole(c.Request.Context(), id, &req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, r)
}

// DeleteRole 删除角色
// @Summary 删除角色
// @Description 删除自定义角色（内置角色不可删除；需 role:manage 权限）
// @Tags 角色与权限
// @Produce json
// @Security BearerAuth
// @Param id path int true "角色 ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限/内置角色不可删除"
// @Failure 404 {object} response.Response "角色不存在"
// @Router /admin/roles/{id} [delete]
func (ctrl *RoleController) DeleteRole(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("角色 ID 无效"))
		return
	}
	middleware.SetAuditMeta(c, "DELETE role", "role", strconv.FormatInt(id, 10), "")
	if err := ctrl.userSvc.DeleteRole(c.Request.Context(), id); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "角色已删除")
}

// ListPermissions 权限点列表
// @Summary 权限点列表
// @Description 查询全部权限点（需 role:view 权限）
// @Tags 角色与权限
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/roles/permissions [get]
func (ctrl *RoleController) ListPermissions(c *gin.Context) {
	perms, err := ctrl.userSvc.ListPermissions(c.Request.Context())
	if err != nil {
		response.Fail(c, appErr.DBError("查询权限列表失败", err))
		return
	}
	response.Success(c, perms)
}
