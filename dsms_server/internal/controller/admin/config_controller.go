package admin

import (
	"github.com/gin-gonic/gin"

	"dsms-server/internal/middleware"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

// ConfigController 管理端系统配置控制器
type ConfigController struct {
	configSvc *service.ConfigService
}

func NewConfigController(svc *service.ConfigService) *ConfigController {
	return &ConfigController{configSvc: svc}
}

// ListConfigs 全部配置列表
// GET /api/v1/admin/configs
func (ctrl *ConfigController) ListConfigs(c *gin.Context) {
	configs, err := ctrl.configSvc.ListConfigs(c.Request.Context())
	if err != nil {
		response.Fail(c, appErr.DBError("查询系统配置失败", err))
		return
	}
	response.Success(c, configs)
}

// UpdateConfig 更新/创建配置
// PUT /api/v1/admin/configs/:key
func (ctrl *ConfigController) UpdateConfig(c *gin.Context) {
	key := c.Param("key")
	var req service.UpdateConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, appErr.InvalidParams("请求参数无效: "+err.Error()))
		return
	}

	operatorID := int64(middleware.GetUserID(c))
	middleware.SetAuditMeta(c, "UPDATE config", "config", key, key)
	cfg, err := ctrl.configSvc.UpdateConfig(c.Request.Context(), key, &req, operatorID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Success(c, cfg)
}

// DeleteConfig 删除配置
// DELETE /api/v1/admin/configs/:key
func (ctrl *ConfigController) DeleteConfig(c *gin.Context) {
	key := c.Param("key")
	middleware.SetAuditMeta(c, "DELETE config", "config", key, key)
	if err := ctrl.configSvc.DeleteConfig(c.Request.Context(), key); err != nil {
		response.Fail(c, err)
		return
	}
	response.SuccessMessage(c, "配置项已删除")
}
