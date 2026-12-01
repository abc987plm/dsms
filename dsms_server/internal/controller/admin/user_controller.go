package admin

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/middleware"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// UserController 管理端用户控制器
type UserController struct {
	userSvc *service.UserService
}

func NewUserController(svc *service.UserService) *UserController {
	return &UserController{userSvc: svc}
}

// ListUsers 用户分页列表
// @Summary 用户列表
// @Description 分页查询用户（需 user:view 权限）
// @Tags 用户管理
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码" default(1)
// @Param size query int false "每页数量" default(20)
// @Param keyword query string false "关键字（用户名/邮箱）"
// @Success 200 {object} response.PageData
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/users [get]
func (ctrl *UserController) ListUsers(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}

	items, total, err := ctrl.userSvc.ListUsers(c.Request.Context(), page, size, c.Query("keyword"))
	if err != nil {
		response.Fail(c, appErr.DBError("查询用户列表失败", err))
		return
	}
	response.SuccessPage(c, items, total, page, size)
}

// CreateUser 创建用户
// @Summary 创建用户
// @Description 创建用户并分配角色与服务器组数据范围（需 user:create 权限）
// @Tags 用户管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body service.CreateUserRequest true "用户信息"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 409 {object} response.Response "用户名已存在"
// @Router /admin/users [post]
func (ctrl *UserController) CreateUser(c *gin.Context) {
	var req service.CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	middleware.SetAuditMeta(c, "CREATE user", "user", "", req.Username)
	u, err := ctrl.userSvc.CreateUser(c.Request.Context(), &req, operatorID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, u)
}

// UpdateUser 更新用户
// @Summary 更新用户
// @Description 更新用户资料、角色与数据范围（需 user:edit 权限）
// @Tags 用户管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "用户 ID"
// @Param body body service.UpdateUserRequest true "用户更新字段"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "用户不存在"
// @Router /admin/users/{id} [put]
func (ctrl *UserController) UpdateUser(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("用户 ID 无效"))
		return
	}

	var req service.UpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	u, err := ctrl.userSvc.UpdateUser(c.Request.Context(), id, &req, operatorID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, u)
}

// ResetPassword 重置用户密码
// @Summary 重置用户密码
// @Description 管理员重置指定用户密码（需 user:edit 权限）
// @Tags 用户管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "用户 ID"
// @Param body body object true "新密码" SchemaExample({"password":"NewPass123"})
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "用户不存在"
// @Router /admin/users/{id}/reset-password [post]
func (ctrl *UserController) ResetPassword(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("用户 ID 无效"))
		return
	}

	var req struct {
		Password string `json:"password" binding:"required,min=6,max=64"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	middleware.SetAuditMeta(c, "RESET_PASSWORD user", "user", strconv.FormatInt(id, 10), "")
	if err := ctrl.userSvc.ResetPassword(c.Request.Context(), id, req.Password); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "密码已重置")
}

// DeleteUser 删除用户
// @Summary 删除用户
// @Description 物理删除用户（需 user:delete 权限；不可删除自己）
// @Tags 用户管理
// @Produce json
// @Security BearerAuth
// @Param id path int true "用户 ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限/不可删除自己"
// @Failure 404 {object} response.Response "用户不存在"
// @Router /admin/users/{id} [delete]
func (ctrl *UserController) DeleteUser(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, appErr.InvalidParams("用户 ID 无效"))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	middleware.SetAuditMeta(c, "DELETE user", "user", strconv.FormatInt(id, 10), "")
	if err := ctrl.userSvc.DeleteUser(c.Request.Context(), id, operatorID); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "用户已删除")
}
