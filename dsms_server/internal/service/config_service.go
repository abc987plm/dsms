package service

import (
	"context"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/model"
	appErr "dsms-server/internal/pkg/errors"
)

// ConfigService 系统配置服务
type ConfigService struct {
	configDAO *mysql.ConfigDAO
	db        *gorm.DB
}

func NewConfigService(configDAO *mysql.ConfigDAO, db *gorm.DB) *ConfigService {
	return &ConfigService{configDAO: configDAO, db: db}
}

// UpdateConfigRequest 更新配置
type UpdateConfigRequest struct {
	ConfigValue *string `json:"config_value"`
	Description *string `json:"description"`
}

// ListConfigs 全部配置
func (s *ConfigService) ListConfigs(ctx context.Context) ([]model.SysConfig, error) {
	return s.configDAO.ListAll(ctx)
}

// UpdateConfig 更新或创建配置项
func (s *ConfigService) UpdateConfig(ctx context.Context, key string, req *UpdateConfigRequest, operatorID int64) (*model.SysConfig, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, appErr.InvalidParams("config_key 不能为空")
	}
	if len(key) > 64 {
		return nil, appErr.InvalidParams("config_key 长度不能超过 64")
	}
	if req.ConfigValue == nil && req.Description == nil {
		return nil, appErr.InvalidParams("config_value 或 description 至少提供一个")
	}
	if req.ConfigValue != nil {
		if err := validateConfigValue(key, *req.ConfigValue); err != nil {
			return nil, err
		}
	}

	existing, err := s.configDAO.GetByKey(ctx, key)
	if err != nil {
		return nil, appErr.DBError("查询配置失败", err)
	}

	if existing != nil {
		updates := map[string]interface{}{"updated_by": operatorID}
		if req.ConfigValue != nil {
			updates["config_value"] = *req.ConfigValue
		}
		if req.Description != nil {
			updates["description"] = *req.Description
		}
		if err := s.db.WithContext(ctx).Model(&model.SysConfig{}).
			Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
			return nil, appErr.DBError("更新配置失败", err)
		}
		return s.configDAO.GetByKey(ctx, key)
	}

	// 不存在则创建
	c := &model.SysConfig{
		ConfigKey:   key,
		ConfigValue: req.ConfigValue,
		Description: req.Description,
		UpdatedBy:   &operatorID,
	}
	if err := s.configDAO.Upsert(ctx, c); err != nil {
		return nil, appErr.DBError("创建配置失败", err)
	}
	return c, nil
}

// DeleteConfig 删除配置项
func (s *ConfigService) DeleteConfig(ctx context.Context, key string) error {
	c, err := s.configDAO.GetByKey(ctx, key)
	if err != nil {
		return appErr.DBError("查询配置失败", err)
	}
	if c == nil {
		return appErr.NotFound("配置项不存在")
	}
	if err := s.configDAO.Delete(ctx, key); err != nil {
		return appErr.DBError("删除配置失败", err)
	}
	return nil
}

// GetConfigValue 读取配置值（供其他服务复用）
func (s *ConfigService) GetConfigValue(ctx context.Context, key string) (string, bool, error) {
	c, err := s.configDAO.GetByKey(ctx, key)
	if err != nil {
		return "", false, err
	}
	if c == nil || c.ConfigValue == nil {
		return "", false, nil
	}
	return *c.ConfigValue, true, nil
}

// validateConfigValue 已知配置键的取值校验（防误配导致功能异常）
func validateConfigValue(key, value string) error {
	v := strings.TrimSpace(value)
	switch key {
	case "auth.session_timeout_minutes":
		mins, err := strconv.Atoi(v)
		if err != nil || mins < 1 || mins > 10080 {
			return appErr.InvalidParams("auth.session_timeout_minutes 必须为 1-10080 的整数（分钟）")
		}
	}
	return nil
}
