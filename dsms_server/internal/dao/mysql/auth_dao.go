package mysql

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"dsms-server/internal/model"
)

// AuthDAO 认证审批数据访问
type AuthDAO struct {
	db *gorm.DB
}

func NewAuthDAO(db *gorm.DB) *AuthDAO {
	return &AuthDAO{db: db}
}

// Create 创建认证请求
func (d *AuthDAO) Create(ctx context.Context, req *model.AuthRequest) error {
	return d.db.WithContext(ctx).Create(req).Error
}

// GetByRegisterID 根据注册 ID 查询
func (d *AuthDAO) GetByRegisterID(ctx context.Context, registerID string) (*model.AuthRequest, error) {
	var req model.AuthRequest
	if err := d.db.WithContext(ctx).Where("register_id = ?", registerID).First(&req).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &req, nil
}

// GetByID 根据 ID 查询
func (d *AuthDAO) GetByID(ctx context.Context, id int64) (*model.AuthRequest, error) {
	var req model.AuthRequest
	if err := d.db.WithContext(ctx).First(&req, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &req, nil
}

// ListPending 查询待审批请求
func (d *AuthDAO) ListPending(ctx context.Context, page, size int) ([]model.AuthRequest, int64, error) {
	var reqs []model.AuthRequest
	var total int64
	q := d.db.WithContext(ctx).Model(&model.AuthRequest{}).Where("status = ?", "pending")
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := q.Scopes(Paginate(page, size)).Order("created_at DESC").Find(&reqs).Error; err != nil {
		return nil, 0, err
	}
	return reqs, total, nil
}

// ListAll 查询所有请求（可按状态过滤）
func (d *AuthDAO) ListAll(ctx context.Context, page, size int, status string) ([]model.AuthRequest, int64, error) {
	var reqs []model.AuthRequest
	var total int64
	q := d.db.WithContext(ctx).Model(&model.AuthRequest{})
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := q.Scopes(Paginate(page, size)).Order("created_at DESC").Find(&reqs).Error; err != nil {
		return nil, 0, err
	}
	return reqs, total, nil
}

// UpdateStatus 更新审批状态
func (d *AuthDAO) UpdateStatus(ctx context.Context, id int64, status string, serverID *string, approvedBy int64) error {
	updates := map[string]interface{}{
		"status":      status,
		"approved_by": approvedBy,
		"approved_at": gorm.Expr("NOW()"),
	}
	if serverID != nil {
		updates["server_id"] = *serverID
	}
	return d.db.WithContext(ctx).Model(&model.AuthRequest{}).
		Where("id = ? AND status = ?", id, "pending").
		Updates(updates).Error
}

// Reject 更新为拒绝状态
func (d *AuthDAO) Reject(ctx context.Context, id int64, reason string, approvedBy int64) error {
	return d.db.WithContext(ctx).Model(&model.AuthRequest{}).
		Where("id = ? AND status = ?", id, "pending").
		Updates(map[string]interface{}{
			"status":        "rejected",
			"reject_reason": reason,
			"approved_by":   approvedBy,
			"approved_at":   gorm.Expr("NOW()"),
		}).Error
}

// GetByMAC 根据MAC地址查询pending请求
func (d *AuthDAO) GetByMAC(ctx context.Context, mac string) (*model.AuthRequest, error) {
	var req model.AuthRequest
	if err := d.db.WithContext(ctx).
		Where("mac = ? AND status = ?", mac, "pending").
		First(&req).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &req, nil
}
