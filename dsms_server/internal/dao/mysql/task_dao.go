package mysql

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"dsms-server/internal/model"
)

// TaskDAO 任务数据访问
type TaskDAO struct {
	db *gorm.DB
}

func NewTaskDAO(db *gorm.DB) *TaskDAO {
	return &TaskDAO{db: db}
}

// ========== 任务 CRUD ==========

// Create 创建任务
func (d *TaskDAO) Create(ctx context.Context, t *model.Task) error {
	return d.db.WithContext(ctx).Create(t).Error
}

// GetByTaskID 根据 task_id 查询
func (d *TaskDAO) GetByTaskID(ctx context.Context, taskID string) (*model.Task, error) {
	var t model.Task
	if err := d.db.WithContext(ctx).Where("task_id = ?", taskID).First(&t).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &t, nil
}

// GetByID 根据 ID 查询
func (d *TaskDAO) GetByID(ctx context.Context, id int64) (*model.Task, error) {
	var t model.Task
	if err := d.db.WithContext(ctx).First(&t, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &t, nil
}

// Update 更新任务
func (d *TaskDAO) Update(ctx context.Context, t *model.Task) error {
	return d.db.WithContext(ctx).Save(t).Error
}

// Delete 物理删除任务（同时删除绑定）
// 注意：不能软删除——软删除行仍占用 uk_task_name/uk_task_id 唯一索引，
// 导致同名任务无法重建（MySQL 1062 Duplicate entry）
func (d *TaskDAO) Delete(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 先删除绑定关系
		var task model.Task
		if err := tx.First(&task, id).Error; err != nil {
			return err
		}
		if err := tx.Where("task_id = ?", task.TaskID).Delete(&model.TaskBinding{}).Error; err != nil {
			return err
		}
		// 物理删除任务
		return tx.Unscoped().Delete(&model.Task{}, id).Error
	})
}

// List 分页查询任务（scope: 受限用户仅可见绑定了其组内服务器的任务）
func (d *TaskDAO) List(ctx context.Context, page, size int, keyword, status string, scope []int64) ([]model.Task, int64, error) {
	if scopeIsEmpty(scope) {
		return []model.Task{}, 0, nil
	}
	var tasks []model.Task
	var total int64
	q := d.db.WithContext(ctx).Model(&model.Task{})
	if keyword != "" {
		q = q.Where("task_name LIKE ? OR task_id LIKE ? OR process_name LIKE ?",
			"%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%")
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if !scopeIsAll(scope) {
		q = q.Where("id IN (SELECT DISTINCT tb.task_id FROM task_bindings tb "+
			"JOIN servers s ON tb.server_id = s.server_id AND s.deleted_at IS NULL "+
			"WHERE s.group_id IN ?)", scope)
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := q.Scopes(Paginate(page, size)).Order("id DESC").Find(&tasks).Error; err != nil {
		return nil, 0, err
	}
	return tasks, total, nil
}

// ========== 任务-服务器绑定 ==========

// BindTask 绑定任务到服务器（事务内校验单设备单任务约束）
// 返回 (绑定记录, 错误)
func (d *TaskDAO) BindTask(ctx context.Context, taskID, serverID string, boundBy int64) (*model.TaskBinding, error) {
	var binding model.TaskBinding
	err := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. 校验任务存在且启用
		var task model.Task
		if err := tx.Where("task_id = ?", taskID).First(&task).Error; err != nil {
			return ErrTaskNotFound
		}
		if task.Status != 1 {
			return ErrTaskDisabled
		}

		// 2. 校验服务器存在且启用
		var srv model.Server
		if err := tx.Where("server_id = ?", serverID).First(&srv).Error; err != nil {
			return ErrServerNotFound
		}
		if srv.Status != 1 {
			return ErrServerDisabled
		}

		// 3. 校验服务器未绑定其他任务（单设备单任务）
		var existing model.TaskBinding
		if err := tx.Where("server_id = ?", serverID).First(&existing).Error; err == nil {
			return &ServerHasTaskError{TaskID: existing.TaskID}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		// 4. 校验任务未重复绑定同一服务器
		var dup model.TaskBinding
		if err := tx.Where("task_id = ? AND server_id = ?", taskID, serverID).First(&dup).Error; err == nil {
			return ErrAlreadyBound
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		// 5. 创建绑定
		binding = model.TaskBinding{
			TaskID:   taskID,
			ServerID: serverID,
			BoundBy:  &boundBy,
		}
		return tx.Create(&binding).Error
	})
	if err != nil {
		return nil, err
	}
	return &binding, nil
}

// UnbindTask 解绑任务
func (d *TaskDAO) UnbindTask(ctx context.Context, taskID, serverID string) error {
	return d.db.WithContext(ctx).
		Where("task_id = ? AND server_id = ?", taskID, serverID).
		Delete(&model.TaskBinding{}).Error
}

// GetBindingByServerID 查询服务器当前绑定的任务
func (d *TaskDAO) GetBindingByServerID(ctx context.Context, serverID string) (*model.TaskBinding, error) {
	var b model.TaskBinding
	if err := d.db.WithContext(ctx).Where("server_id = ?", serverID).First(&b).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &b, nil
}

// GetBindingsByTaskID 查询任务绑定的所有服务器
func (d *TaskDAO) GetBindingsByTaskID(ctx context.Context, taskID string) ([]model.TaskBinding, error) {
	var bindings []model.TaskBinding
	err := d.db.WithContext(ctx).Where("task_id = ?", taskID).Find(&bindings).Error
	return bindings, err
}

// GetServerIDsByTaskID 查询任务绑定的服务器 ID 列表
func (d *TaskDAO) GetServerIDsByTaskID(ctx context.Context, taskID string) ([]string, error) {
	var ids []string
	err := d.db.WithContext(ctx).Model(&model.TaskBinding{}).
		Where("task_id = ?", taskID).
		Pluck("server_id", &ids).Error
	return ids, err
}

// CountBindingsByTaskID 统计任务绑定服务器数量（scope 数据范围过滤）
func (d *TaskDAO) CountBindingsByTaskID(ctx context.Context, taskID string, scope []int64) (int64, error) {
	if scopeIsEmpty(scope) {
		return 0, nil
	}
	var count int64
	q := d.db.WithContext(ctx).Model(&model.TaskBinding{}).Where("task_id = ?", taskID)
	if !scopeIsAll(scope) {
		q = q.Joins("JOIN servers s ON s.server_id = task_bindings.server_id AND s.deleted_at IS NULL").
			Where("s.group_id IN ?", scope)
	}
	err := q.Count(&count).Error
	return count, err
}

// GetTaskByServerID 获取服务器当前绑定的完整任务（含任务包信息）
// 返回 (任务, 绑定, 是否找到)
func (d *TaskDAO) GetTaskByServerID(ctx context.Context, serverID string) (*model.Task, *model.TaskBinding, error) {
	binding, err := d.GetBindingByServerID(ctx, serverID)
	if err != nil {
		return nil, nil, err
	}
	if binding == nil {
		return nil, nil, nil
	}

	task, err := d.GetByTaskID(ctx, binding.TaskID)
	if err != nil {
		return nil, nil, err
	}
	if task == nil {
		return nil, binding, nil
	}
	return task, binding, nil
}

// ========== ST04: 监控统计 ==========

// taskScopeQuery 构建按组过滤的任务查询（受限用户仅统计绑定了组内服务器的任务）
func (d *TaskDAO) taskScopeQuery(q *gorm.DB, scope []int64) *gorm.DB {
	if scopeIsEmpty(scope) {
		return q.Where("1 = 0")
	}
	if !scopeIsAll(scope) {
		q = q.Where("id IN (SELECT DISTINCT tb.task_id FROM task_bindings tb "+
			"JOIN servers s ON tb.server_id = s.server_id AND s.deleted_at IS NULL "+
			"WHERE s.group_id IN ?)", scope)
	}
	return q
}

// CountAll 任务总数（scope 数据范围过滤）
func (d *TaskDAO) CountAll(ctx context.Context, scope []int64) (int64, error) {
	var count int64
	err := d.taskScopeQuery(d.db.WithContext(ctx).Model(&model.Task{}), scope).Count(&count).Error
	return count, err
}

// CountByStatus 按启用状态统计任务数（scope 数据范围过滤）
func (d *TaskDAO) CountByStatus(ctx context.Context, status int8, scope []int64) (int64, error) {
	var count int64
	err := d.taskScopeQuery(d.db.WithContext(ctx).Model(&model.Task{}).
		Where("status = ?", status), scope).Count(&count).Error
	return count, err
}

// CountBound 当前有绑定关系的任务数（去重；scope 数据范围过滤）
func (d *TaskDAO) CountBound(ctx context.Context, scope []int64) (int64, error) {
	if scopeIsEmpty(scope) {
		return 0, nil
	}
	q := d.db.WithContext(ctx).Model(&model.TaskBinding{}).
		Distinct("task_id")
	if !scopeIsAll(scope) {
		q = q.Joins("JOIN servers s ON s.server_id = task_bindings.server_id AND s.deleted_at IS NULL").
			Where("s.group_id IN ?", scope)
	}
	var count int64
	err := q.Count(&count).Error
	return count, err
}

// BatchGetBindings 批量查询多个服务器当前的绑定（返回 map[server_id]*binding）
func (d *TaskDAO) BatchGetBindings(ctx context.Context, serverIDs []string) (map[string]*model.TaskBinding, error) {
	if len(serverIDs) == 0 {
		return map[string]*model.TaskBinding{}, nil
	}
	var bindings []model.TaskBinding
	if err := d.db.WithContext(ctx).Where("server_id IN ?", serverIDs).Find(&bindings).Error; err != nil {
		return nil, err
	}
	m := make(map[string]*model.TaskBinding, len(bindings))
	for i := range bindings {
		b := bindings[i]
		m[b.ServerID] = &b
	}
	return m, nil
}

// UpdateBindingStatus 更新服务器绑定的任务状态（BUG-001：标记完成）
func (d *TaskDAO) UpdateBindingStatus(ctx context.Context, serverID string, status int8) error {
	return d.db.WithContext(ctx).Model(&model.TaskBinding{}).
		Where("server_id = ?", serverID).
		Update("bind_status", status).Error
}

// UnbindAllByServerID 解绑服务器上的所有任务（删除服务器时清理）
func (d *TaskDAO) UnbindAllByServerID(ctx context.Context, serverID string) error {
	return d.db.WithContext(ctx).
		Where("server_id = ?", serverID).
		Delete(&model.TaskBinding{}).Error
}

// ========== 绑定相关错误 ==========

var (
	ErrTaskNotFound   = errors.New("task not found")
	ErrTaskDisabled   = errors.New("task disabled")
	ErrServerNotFound = errors.New("server not found")
	ErrServerDisabled = errors.New("server disabled")
	ErrAlreadyBound   = errors.New("task already bound to server")
)

// ServerHasTaskError 服务器已绑定其他任务
type ServerHasTaskError struct{ TaskID string }

func (e *ServerHasTaskError) Error() string {
	return "server already bound to task " + e.TaskID
}
