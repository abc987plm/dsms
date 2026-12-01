package mysql

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"dsms-server/internal/model"
)

// AlertDAO 告警数据访问
type AlertDAO struct {
	db *gorm.DB
}

func NewAlertDAO(db *gorm.DB) *AlertDAO {
	return &AlertDAO{db: db}
}

// Create 创建告警
func (d *AlertDAO) Create(ctx context.Context, a *model.Alert) error {
	return d.db.WithContext(ctx).Create(a).Error
}

// GetByID 根据 ID 查询
func (d *AlertDAO) GetByID(ctx context.Context, id int64) (*model.Alert, error) {
	var a model.Alert
	if err := d.db.WithContext(ctx).First(&a, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &a, nil
}

// AlertQuery 告警查询条件
type AlertQuery struct {
	Severity     string
	Acknowledged string // ""全部 / "0"未确认 / "1"已确认
	ServerID     string
	Scope        []int64 // 数据范围（F6.3/F6.4）；nil 或含 -1 全量
}

// alertScopeQuery 按数据范围过滤告警（server_id 关联服务器组）
func alertScopeQuery(q *gorm.DB, scope []int64) *gorm.DB {
	if scopeIsEmpty(scope) {
		return q.Where("1 = 0")
	}
	if !scopeIsAll(scope) {
		q = q.Where("server_id IN (SELECT server_id FROM servers "+
			"WHERE deleted_at IS NULL AND group_id IN ?)", scope)
	}
	return q
}

// List 分页查询告警
func (d *AlertDAO) List(ctx context.Context, page, size int, q AlertQuery) ([]model.Alert, int64, error) {
	var alerts []model.Alert
	var total int64

	db := d.db.WithContext(ctx).Model(&model.Alert{})
	if q.Severity != "" {
		db = db.Where("severity = ?", q.Severity)
	}
	if q.Acknowledged != "" {
		db = db.Where("acknowledged = ?", q.Acknowledged)
	}
	if q.ServerID != "" {
		db = db.Where("server_id = ?", q.ServerID)
	}
	db = alertScopeQuery(db, q.Scope)

	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := db.Scopes(Paginate(page, size)).Order("id DESC").Find(&alerts).Error; err != nil {
		return nil, 0, err
	}
	return alerts, total, nil
}

// CountUnacknowledged 未确认告警数（scope 数据范围过滤）
func (d *AlertDAO) CountUnacknowledged(ctx context.Context, scope []int64) (int64, error) {
	if scopeIsEmpty(scope) {
		return 0, nil
	}
	q := d.db.WithContext(ctx).Model(&model.Alert{}).Where("acknowledged = 0")
	var count int64
	err := alertScopeQuery(q, scope).Count(&count).Error
	return count, err
}

// CountBySeverity 按级别统计告警数（大屏用；scope 数据范围过滤）
func (d *AlertDAO) CountBySeverity(ctx context.Context, scope []int64) (map[string]int64, error) {
	if scopeIsEmpty(scope) {
		return map[string]int64{}, nil
	}
	type row struct {
		Severity string
		Cnt      int64
	}
	q := d.db.WithContext(ctx).Model(&model.Alert{}).
		Select("severity, COUNT(*) AS cnt")
	q = alertScopeQuery(q, scope)
	var rows []row
	err := q.Group("severity").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	m := map[string]int64{}
	for _, r := range rows {
		m[r.Severity] = r.Cnt
	}
	return m, nil
}

// Ack 确认告警
func (d *AlertDAO) Ack(ctx context.Context, id, ackedBy int64) error {
	return d.db.WithContext(ctx).Model(&model.Alert{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"acknowledged": 1,
			"acked_by":     ackedBy,
			"acked_at":     time.Now(),
		}).Error
}

// CountAfter 统计某时间点之后的告警数
func (d *AlertDAO) CountAfter(ctx context.Context, since time.Time) (int64, error) {
	var count int64
	err := d.db.WithContext(ctx).Model(&model.Alert{}).
		Where("created_at >= ?", since).Count(&count).Error
	return count, err
}
