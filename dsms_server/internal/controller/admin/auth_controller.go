package admin

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/middleware"
	"dsms-server/internal/model"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// AuthController 管理端认证控制器
type AuthController struct {
	authSvc *service.AuthService
}

// NewAuthController 创建认证控制器
func NewAuthController(authSvc *service.AuthService) *AuthController {
	return &AuthController{authSvc: authSvc}
}

// Login 管理员登录
// @Summary 管理员登录
// @Description 用户名密码登录，返回 access_token（含数据范围 group_ids）与 refresh_token
// @Tags 认证
// @Accept json
// @Produce json
// @Param body body service.LoginRequest true "登录凭据"
// @Success 200 {object} response.Response{data=service.LoginResult}
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "用户名或密码错误"
// @Failure 423 {object} response.Response "账号锁定"
// @Router /admin/auth/login [post]
func (ctrl *AuthController) Login(c *gin.Context) {
	var req service.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	result, err := ctrl.authSvc.Login(c.Request.Context(), &req)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.Success(c, result)
}

// RefreshToken 刷新访问令牌
// @Summary 刷新访问令牌
// @Description 使用 refresh_token 换取新的 access_token（重新计算数据范围）
// @Tags 认证
// @Accept json
// @Produce json
// @Param body body object true "刷新请求" SchemaExample({"refresh_token":"xxxx"})
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "refresh_token 无效或已过期"
// @Router /admin/auth/refresh [post]
func (ctrl *AuthController) RefreshToken(c *gin.Context) {
	var req struct {
		RefreshToken string `json:"refresh_token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	accessToken, err := ctrl.authSvc.RefreshToken(c.Request.Context(), req.RefreshToken)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.Success(c, gin.H{
		"access_token": accessToken,
		"token_type":   "Bearer",
		"expires_in":   7200,
	})
}

// Logout 登出
// @Summary 登出
// @Description 将当前 access_token 加入黑名单
// @Tags 认证
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response
// @Failure 401 {object} response.Response "未认证"
// @Router /admin/auth/logout [post]
func (ctrl *AuthController) Logout(c *gin.Context) {
	authHeader := c.GetHeader("Authorization")
	if authHeader == "" {
		response.Fail(c, appErr.Unauthorized("缺少认证令牌"))
		return
	}

	// 提取 Bearer token
	if len(authHeader) > 7 && authHeader[:7] == "Bearer " {
		tokenStr := authHeader[7:]
		if err := ctrl.authSvc.Logout(c.Request.Context(), tokenStr); err != nil {
			response.Fail(c, appErr.ServerError("登出失败"))
			return
		}
	}

	response.SuccessMessage(c, "已登出")
}

// ChangePassword 修改自己的密码（JWT 保护）
// @Summary 修改密码
// @Description 校验旧密码并设置新密码（满足密码策略；清除 must_change_pwd 标记）
// @Tags 认证
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body object true "改密请求" SchemaExample({"old_password":"OldPass123","new_password":"NewPass123"})
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误/新密码不满足策略"
// @Failure 401 {object} response.Response "未认证或旧密码错误"
// @Router /admin/auth/change-password [post]
func (ctrl *AuthController) ChangePassword(c *gin.Context) {
	var req struct {
		OldPassword string `json:"old_password" binding:"required"`
		NewPassword string `json:"new_password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	userID := int64(middleware.GetUserID(c))
	if err := ctrl.authSvc.ChangePassword(c.Request.Context(), userID, req.OldPassword, req.NewPassword); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "密码修改成功")
}

// ListApprovals 查询认证审批列表
// @Summary 认证审批列表
// @Description 查询客户端注册审批记录（需 auth:view 权限）
// @Tags 认证
// @Produce json
// @Security BearerAuth
// @Param status query string false "状态（pending/approved/rejected，空为全部）"
// @Param page query int false "页码" default(1)
// @Param size query int false "每页数量" default(20)
// @Success 200 {object} response.PageData
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/auth/approvals [get]
func (ctrl *AuthController) ListApprovals(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 20
	}

	status := c.Query("status") // 空=全部, pending, approved, rejected

	var items []model.AuthRequest
	var total int64
	var err error

	if status == "pending" {
		items, total, err = ctrl.authSvc.ListPendingApprovals(c.Request.Context(), page, size)
	} else {
		items, total, err = ctrl.authSvc.ListAllApprovals(c.Request.Context(), page, size, status)
	}

	if err != nil {
		response.Fail(c, appErr.DBError("查询审批列表失败", err))
		return
	}

	response.SuccessPage(c, items, total, page, size)
}

// Approve 审批通过
// @Summary 审批通过
// @Description 审批通过客户端注册请求，生成 ServerID（需 auth:approve 权限）
// @Tags 认证
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body object true "审批请求" SchemaExample({"id":123})
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "审批记录不存在"
// @Router /admin/auth/approve [post]
func (ctrl *AuthController) Approve(c *gin.Context) {
	var req struct {
		ID int64 `json:"id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	adminUserID := int64(middleware.GetUserID(c))
	srv, err := ctrl.authSvc.ApproveServer(c.Request.Context(), req.ID, adminUserID)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.Success(c, gin.H{
		"server_id": srv.ServerID,
		"hostname":  srv.Hostname,
		"message":   "审批通过，ServerID 已生成",
	})
}

// Reject 驳回注册
// @Summary 驳回注册
// @Description 驳回客户端注册请求（需 auth:approve 权限）
// @Tags 认证
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body object true "驳回请求" SchemaExample({"id":123,"reason":"非内部设备"})
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "审批记录不存在"
// @Router /admin/auth/reject [post]
func (ctrl *AuthController) Reject(c *gin.Context) {
	var req struct {
		ID     int64  `json:"id" binding:"required"`
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	adminUserID := int64(middleware.GetUserID(c))
	if err := ctrl.authSvc.RejectServer(c.Request.Context(), req.ID, req.Reason, adminUserID); err != nil {
		response.Fail(c, err)
		return
	}

	response.SuccessMessage(c, "已拒绝注册请求")
}

// ApproveBatch 批量审批通过
// @Summary 批量审批通过
// @Description 批量审批通过客户端注册请求，逐条生成 ServerID（需 auth:approve 权限）。单条失败不影响其余，返回成功/失败明细
// @Tags 认证
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body object true "批量审批请求" SchemaExample({"ids":[101,102,103]})
// @Success 200 {object} response.Response{data=service.BatchOperationResult}
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/auth/approve-batch [post]
func (ctrl *AuthController) ApproveBatch(c *gin.Context) {
	var req struct {
		IDs []int64 `json:"ids" binding:"required,min=1,max=500"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	adminUserID := int64(middleware.GetUserID(c))
	result, err := ctrl.authSvc.ApproveBatch(c.Request.Context(), req.IDs, adminUserID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, result)
}

// RejectBatch 批量驳回注册
// @Summary 批量驳回注册
// @Description 批量驳回客户端注册请求（需 auth:approve 权限）。单条失败不影响其余，返回成功/失败明细
// @Tags 认证
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body object true "批量驳回请求" SchemaExample({"ids":[101,102],"reason":"非内部设备"})
// @Success 200 {object} response.Response{data=service.BatchOperationResult}
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Router /admin/auth/reject-batch [post]
func (ctrl *AuthController) RejectBatch(c *gin.Context) {
	var req struct {
		IDs    []int64 `json:"ids" binding:"required,min=1,max=500"`
		Reason string  `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	adminUserID := int64(middleware.GetUserID(c))
	result, err := ctrl.authSvc.RejectBatch(c.Request.Context(), req.IDs, req.Reason, adminUserID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, result)
}

// Revoke 吊销服务器认证
// @Summary 吊销服务器认证
// @Description 吊销服务器 ServerID，客户端将无法再拉取任务（需 auth:approve 权限）
// @Tags 认证
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body object true "吊销请求" SchemaExample({"server_id":"srv-xxxx"})
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response "参数错误"
// @Failure 401 {object} response.Response "未认证"
// @Failure 403 {object} response.Response "无权限"
// @Failure 404 {object} response.Response "服务器不存在"
// @Router /admin/auth/revoke [post]
func (ctrl *AuthController) Revoke(c *gin.Context) {
	var req struct {
		ServerID string `json:"server_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	adminUserID := int64(middleware.GetUserID(c))
	if err := ctrl.authSvc.RevokeServer(c.Request.Context(), req.ServerID, adminUserID); err != nil {
		response.Fail(c, err)
		return
	}

	response.SuccessMessage(c, "服务器认证已吊销")
}
