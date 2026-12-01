package client

import (
	"github.com/gin-gonic/gin"

	"dsms-server/internal/middleware"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// TaskController 客户端任务控制器
type TaskController struct {
	clientSvc *service.ClientService
}

func NewTaskController(svc *service.ClientService) *TaskController {
	return &TaskController{clientSvc: svc}
}

// GetTask 客户端拉取绑定任务
// GET /api/v1/client/task (X-Server-ID: srv-xxx)
func (ctrl *TaskController) GetTask(c *gin.Context) {
	serverID := middleware.GetServerID(c)
	if serverID == "" {
		response.FailMessage(c, "UNAUTHORIZED", "缺少已认证的 ServerID", 401)
		return
	}

	task, err := ctrl.clientSvc.GetClientTask(c.Request.Context(), serverID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, task)
}
