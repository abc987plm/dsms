package mysql

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"dsms-server/internal/model"
)

// ServerDAO 服务器数据访问
type ServerDAO struct {
	db *gorm.DB
}

func NewServerDAO(db *gorm.DB) *ServerDAO {
	return &ServerDAO{db: db}
}

// Create 创建服务器
func (d *ServerDAO) Create(ctx context.Context, s *model.Server) error {
	return d.db.WithContext(ctx).Create(s).Error
}

// GetByServerID 根据 server_id 查询
func (d *ServerDAO) GetByServerID(ctx context.Context, serverID string) (*model.Server, error) {
	var s model.Server
	if err := d.db.WithContext(ctx).Where("server_id = ?", serverID).First(&s).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &s, nil
}

// GetByID 根据 ID 查询
func (d *ServerDAO) GetByID(ctx context.Context, id int64) (*model.Server, error) {
	var s model.Server
	if err := d.db.WithContext(ctx).First(&s, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &s, nil
}

// Update 更新服务器
func (d *ServerDAO) Update(ctx context.Context, s *model.Server) error {
	return d.db.WithContext(ctx).Save(s).Error
}

// UpdateHeartbeat 更新心跳时间
func (d *ServerDAO) UpdateHeartbeat(ctx context.Context, serverID string, clientVersion string) error {
	updates := map[string]interface{}{
		"last_heartbeat_at": gorm.Expr("NOW()"),
	}
	if clientVersion != "" {
		updates["client_version"] = clientVersion
	}
	return d.db.WithContext(ctx).Model(&model.Server{}).
		Where("server_id = ?", serverID).
		Updates(updates).Error
}

// List 分页查询（scope: 数据范围，含 -1 全量；空表示无组数据）
func (d *ServerDAO) List(ctx context.Context, page, size int, keyword, status, groupID string, scope []int64) ([]model.Server, int64, error) {
	if scopeIsEmpty(scope) {
		return []model.Server{}, 0, nil
	}
	var servers []model.Server
	var total int64
	q := d.db.WithContext(ctx).Model(&model.Server{})
	if keyword != "" {
		q = q.Where("hostname LIKE ? OR server_id LIKE ? OR ip LIKE ?", "%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%")
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if groupID != "" {
		q = q.Where("group_id = ?", groupID)
	}
	if !scopeIsAll(scope) {
		q = q.Where("group_id IN ?", scope)
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := q.Scopes(Paginate(page, size)).Order("id DESC").Find(&servers).Error; err != nil {
		return nil, 0, err
	}
	return servers, total, nil
}

// Delete 软删除
func (d *ServerDAO) Delete(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Delete(&model.Server{}, id).Error
}

// CountByGroup 按组统计服务器数量
func (d *ServerDAO) CountByGroup(ctx context.Context, groupID int64) (int64, error) {
	var count int64
	err := d.db.WithContext(ctx).Model(&model.Server{}).
		Where("group_id = ? AND deleted_at IS NULL", groupID).
		Count(&count).Error
	return count, err
}

// ========== ST04: 监控统计 ==========

// CountAll 服务器总数（不含软删除；scope 数据范围过滤）
func (d *ServerDAO) CountAll(ctx context.Context, scope []int64) (int64, error) {
	if scopeIsEmpty(scope) {
		return 0, nil
	}
	q := d.db.WithContext(ctx).Model(&model.Server{})
	if !scopeIsAll(scope) {
		q = q.Where("group_id IN ?", scope)
	}
	var count int64
	err := q.Count(&count).Error
	return count, err
}

// CountByStatus 按启用状态统计（scope 数据范围过滤）
func (d *ServerDAO) CountByStatus(ctx context.Context, status int8, scope []int64) (int64, error) {
	if scopeIsEmpty(scope) {
		return 0, nil
	}
	q := d.db.WithContext(ctx).Model(&model.Server{}).
		Where("status = ?", status)
	if !scopeIsAll(scope) {
		q = q.Where("group_id IN ?", scope)
	}
	var count int64
	err := q.Count(&count).Error
	return count, err
}

// GroupServerCount 组内服务器数量统计
type GroupServerCount struct {
	GroupID int64
	Cnt     int64
}

// CountGrouped 按组统计服务器数量（scope 数据范围过滤）
func (d *ServerDAO) CountGrouped(ctx context.Context, scope []int64) ([]GroupServerCount, error) {
	if scopeIsEmpty(scope) {
		return []GroupServerCount{}, nil
	}
	q := d.db.WithContext(ctx).Model(&model.Server{}).
		Select("COALESCE(group_id, 0) AS group_id, COUNT(*) AS cnt")
	if !scopeIsAll(scope) {
		q = q.Where("group_id IN ?", scope)
	}
	var rows []GroupServerCount
	err := q.Group("group_id").Scan(&rows).Error
	return rows, err
}

// ListServerIDsByGroups 查询指定组内的全部 server_id（数据范围过滤用）
func (d *ServerDAO) ListServerIDsByGroups(ctx context.Context, groupIDs []int64) ([]string, error) {
	if len(groupIDs) == 0 {
		return []string{}, nil
	}
	var ids []string
	err := d.db.WithContext(ctx).Model(&model.Server{}).
		Where("group_id IN ? AND deleted_at IS NULL", groupIDs).
		Pluck("server_id", &ids).Error
	return ids, err
}

// ListServerIDs 查询服务器 server_id 列表（groupIDs 空 → 全部服务器，含未分组）
func (d *ServerDAO) ListServerIDs(ctx context.Context, groupIDs []int64) ([]string, error) {
	q := d.db.WithContext(ctx).Model(&model.Server{}).
		Where("deleted_at IS NULL")
	if len(groupIDs) > 0 {
		q = q.Where("group_id IN ?", groupIDs)
	}
	var ids []string
	err := q.Pluck("server_id", &ids).Error
	return ids, err
}

// ========== 服务器组 ==========

// ListGroups 查询服务器组（scope: 受限用户仅返回其数据范围内的组；空 scope 返回空列表）
func (d *ServerDAO) ListGroups(ctx context.Context, scope []int64) ([]model.ServerGroup, error) {
	if scopeIsEmpty(scope) {
		return []model.ServerGroup{}, nil
	}
	q := d.db.WithContext(ctx).Model(&model.ServerGroup{})
	if !scopeIsAll(scope) {
		q = q.Where("id IN ?", scope)
	}
	var groups []model.ServerGroup
	err := q.Order("id ASC").Find(&groups).Error
	return groups, err
}

// CreateGroup 创建服务器组
func (d *ServerDAO) CreateGroup(ctx context.Context, g *model.ServerGroup) error {
	return d.db.WithContext(ctx).Create(g).Error
}

// UpdateGroup 更新服务器组
func (d *ServerDAO) UpdateGroup(ctx context.Context, g *model.ServerGroup) error {
	return d.db.WithContext(ctx).Save(g).Error
}

// DeleteGroup 删除服务器组
func (d *ServerDAO) DeleteGroup(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Delete(&model.ServerGroup{}, id).Error
}

// GetGroupByID 根据 ID 查询服务器组
func (d *ServerDAO) GetGroupByID(ctx context.Context, id int64) (*model.ServerGroup, error) {
	var g model.ServerGroup
	if err := d.db.WithContext(ctx).First(&g, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &g, nil
}
