package mysql

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"dsms-server/internal/model"
)

// PackageDAO 任务二进制包数据访问
type PackageDAO struct {
	db *gorm.DB
}

func NewPackageDAO(db *gorm.DB) *PackageDAO {
	return &PackageDAO{db: db}
}

// ========== 包 CRUD ==========

// Create 创建包记录
func (d *PackageDAO) Create(ctx context.Context, p *model.TaskPackage) error {
	return d.db.WithContext(ctx).Create(p).Error
}

// GetByID 根据 ID 查询
func (d *PackageDAO) GetByID(ctx context.Context, id int64) (*model.TaskPackage, error) {
	var p model.TaskPackage
	if err := d.db.WithContext(ctx).First(&p, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &p, nil
}

// GetByNameVersionArch 根据名称+版本+架构查询（避免重复上传）
func (d *PackageDAO) GetByNameVersionArch(ctx context.Context, name, version, osArch string) (*model.TaskPackage, error) {
	var p model.TaskPackage
	if err := d.db.WithContext(ctx).
		Where("package_name = ? AND version = ? AND os_arch = ?", name, version, osArch).
		First(&p).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &p, nil
}

// Update 更新包记录
func (d *PackageDAO) Update(ctx context.Context, p *model.TaskPackage) error {
	return d.db.WithContext(ctx).Save(p).Error
}

// Delete 删除包记录（物理删除，因为关联文件需要清理）
func (d *PackageDAO) Delete(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Unscoped().Delete(&model.TaskPackage{}, id).Error
}

// List 分页查询包
func (d *PackageDAO) List(ctx context.Context, page, size int, keyword, source string) ([]model.TaskPackage, int64, error) {
	var items []model.TaskPackage
	var total int64
	q := d.db.WithContext(ctx).Model(&model.TaskPackage{})
	if keyword != "" {
		q = q.Where("package_name LIKE ? OR version LIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}
	if source != "" {
		q = q.Where("source = ?", source)
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := q.Scopes(Paginate(page, size)).Order("id DESC").Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// ========== 版本标记 ==========

// GetLatestByOSArch 获取指定架构的最新可用包
func (d *PackageDAO) GetLatestByOSArch(ctx context.Context, osArch string) (*model.TaskPackage, error) {
	var p model.TaskPackage
	err := d.db.WithContext(ctx).
		Where("os_arch = ? AND is_latest = 1", osArch).
		Order("id DESC").
		First(&p).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &p, nil
}

// SetLatest 将指定包的 is_latest 置为 1，同组其他包置 0
// groupKey = package_name + os_arch
func (d *PackageDAO) SetLatest(ctx context.Context, id int64, groupKey string) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 清除同组其他包的最新标记
		if err := tx.Model(&model.TaskPackage{}).
			Where("package_name = ? AND os_arch = ? AND id != ?",
				groupName(groupKey), groupArch(groupKey), id).
			Update("is_latest", 0).Error; err != nil {
			return err
		}
		// 设置当前包为最新
		return tx.Model(&model.TaskPackage{}).
			Where("id = ?", id).
			Update("is_latest", 1).Error
	})
}

// ========== 任务引用 ==========

// CountTaskRefs 统计引用该包的启用的任务数量
func (d *PackageDAO) CountTaskRefs(ctx context.Context, packageID int64) (int64, error) {
	var count int64
	err := d.db.WithContext(ctx).Model(&model.Task{}).
		Where("package_id = ? AND status = 1 AND deleted_at IS NULL", packageID).
		Count(&count).Error
	return count, err
}

// groupName/groupArch 从 "name|arch" 组合键中拆分（内部使用）
func groupName(key string) string {
	for i := 0; i < len(key); i++ {
		if key[i] == '|' {
			return key[:i]
		}
	}
	return key
}

func groupArch(key string) string {
	for i := 0; i < len(key); i++ {
		if key[i] == '|' {
			return key[i+1:]
		}
	}
	return ""
}
