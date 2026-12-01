package mysql

import (
	"context"

	"gorm.io/gorm"

	"dsms-server/internal/pkg/scope"
)

// BaseDAO 提供通用 CRUD 操作
type BaseDAO struct {
	DB *gorm.DB
}

func NewBaseDAO(db *gorm.DB) *BaseDAO {
	return &BaseDAO{DB: db}
}

// Paginate 分页查询辅助
func Paginate(page, size int) func(db *gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if page < 1 {
			page = 1
		}
		if size < 1 || size > 200 {
			size = 20
		}
		offset := (page - 1) * size
		return db.Offset(offset).Limit(size)
	}
}

// WithCtx 带上下文查询
func WithCtx(ctx context.Context, db *gorm.DB) *gorm.DB {
	return db.WithContext(ctx)
}

// scopeIsAll 数据范围是否全量（内置角色）
func scopeIsAll(ids []int64) bool {
	return scope.IsAll(ids)
}

// scopeIsEmpty 数据范围是否为空（受限且未绑定任何组 → 无数据可见）
func scopeIsEmpty(ids []int64) bool {
	return scope.IsEmpty(ids)
}
