package mysql

import (
	"context"
	"time"

	"gorm.io/gorm"

	"dsms-server/internal/model"
)

// AuditDAO 审计日志数据访问
type AuditDAO struct {
	db *gorm.DB
}

func NewAuditDAO(db *gorm.DB) *AuditDAO {
	return &AuditDAO{db: db}
}

// Create 写入审计日志
func (d *AuditDAO) Create(ctx context.Context, log *model.AuditLog) error {
	return d.db.WithContext(ctx).Create(log).Error
}

// AuditQuery 审计日志查询条件
type AuditQuery struct {
	Action     string
	TargetType string
	Username   string
	StartTime  *time.Time
	EndTime    *time.Time
}

// List 分页查询审计日志（按时间倒序）
func (d *AuditDAO) List(ctx context.Context, page, size int, q AuditQuery) ([]model.AuditLog, int64, error) {
	var logs []model.AuditLog
	var total int64

	db := d.db.WithContext(ctx).Model(&model.AuditLog{})
	if q.Action != "" {
		db = db.Where("action LIKE ?", "%"+q.Action+"%")
	}
	if q.TargetType != "" {
		db = db.Where("target_type = ?", q.TargetType)
	}
	if q.Username != "" {
		db = db.Where("username LIKE ?", "%"+q.Username+"%")
	}
	if q.StartTime != nil {
		db = db.Where("created_at >= ?", *q.StartTime)
	}
	if q.EndTime != nil {
		db = db.Where("created_at <= ?", *q.EndTime)
	}

	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := db.Scopes(Paginate(page, size)).Order("id DESC").Find(&logs).Error; err != nil {
		return nil, 0, err
	}
	return logs, total, nil
}

// CleanBefore 清理指定时间之前的审计日志（返回删除条数）
func (d *AuditDAO) CleanBefore(ctx context.Context, before time.Time) (int64, error) {
	res := d.db.WithContext(ctx).
		Where("created_at < ?", before).
		Delete(&model.AuditLog{})
	return res.RowsAffected, res.Error
}
