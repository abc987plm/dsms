package client

import (
	"github.com/gin-gonic/gin"

	"dsms-server/internal/middleware"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// StatusController 客户端状态上报控制器
type StatusController struct {
	clientSvc *service.ClientService
}

func NewStatusController(svc *service.ClientService) *StatusController {
	return &StatusController{clientSvc: svc}
}

// ReportStatus 客户端状态/心跳上报
// POST /api/v1/client/status (X-Server-ID: srv-xxx)
func (ctrl *StatusController) ReportStatus(c *gin.Context) {
	serverID := middleware.GetServerID(c)
	if serverID == "" {
		response.FailMessage(c, "UNAUTHORIZED", "缺少已认证的 ServerID", 401)
		return
	}

	var req service.ClientStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	result, err := ctrl.clientSvc.ReportStatus(c.Request.Context(), serverID, &req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, result)
}
