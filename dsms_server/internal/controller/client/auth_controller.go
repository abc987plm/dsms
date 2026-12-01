package client

import (
	"github.com/gin-gonic/gin"

	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// AuthController 客户端认证控制器
type AuthController struct {
	authSvc *service.AuthService
}

// NewAuthController 创建客户端认证控制器
func NewAuthController(authSvc *service.AuthService) *AuthController {
	return &AuthController{authSvc: authSvc}
}

// Register 客户端提交注册申请
// POST /api/v1/client/register
func (ctrl *AuthController) Register(c *gin.Context) {
	var req service.RegisterServerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	result, err := ctrl.authSvc.RegisterServer(c.Request.Context(), &req)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.Success(c, result)
}

// AuthStatus 客户端查询注册状态
// GET /api/v1/client/auth/status?register_id=reg-xxx
func (ctrl *AuthController) AuthStatus(c *gin.Context) {
	registerID := c.Query("register_id")
	if registerID == "" {
		response.Fail(c, appErr.InvalidParams("缺少 register_id 参数"))
		return
	}

	result, err := ctrl.authSvc.GetRegisterStatus(c.Request.Context(), registerID)
	if err != nil {
		response.Fail(c, err)
		return
	}

	response.Success(c, result)
}
