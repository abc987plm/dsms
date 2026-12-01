package mysql

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"dsms-server/internal/model"
)

// ConfigDAO 系统配置数据访问
type ConfigDAO struct {
	db *gorm.DB
}

func NewConfigDAO(db *gorm.DB) *ConfigDAO {
	return &ConfigDAO{db: db}
}

// ListAll 查询全部配置（按 key 排序）
func (d *ConfigDAO) ListAll(ctx context.Context) ([]model.SysConfig, error) {
	var configs []model.SysConfig
	err := d.db.WithContext(ctx).Order("config_key ASC").Find(&configs).Error
	return configs, err
}

// GetByKey 根据 key 查询配置
func (d *ConfigDAO) GetByKey(ctx context.Context, key string) (*model.SysConfig, error) {
	var c model.SysConfig
	if err := d.db.WithContext(ctx).Where("config_key = ?", key).First(&c).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &c, nil
}

// Upsert 插入或更新配置（按 key）
func (d *ConfigDAO) Upsert(ctx context.Context, c *model.SysConfig) error {
	return d.db.WithContext(ctx).Save(c).Error
}

// Delete 根据 key 删除配置
func (d *ConfigDAO) Delete(ctx context.Context, key string) error {
	return d.db.WithContext(ctx).Where("config_key = ?", key).Delete(&model.SysConfig{}).Error
}
