package mysql

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"dsms-server/internal/model"
)

// InstallDAO 批量安装任务数据访问
type InstallDAO struct {
	db *gorm.DB
}

// NewInstallDAO 创建批量安装 DAO
func NewInstallDAO(db *gorm.DB) *InstallDAO {
	return &InstallDAO{db: db}
}

// CreateJob 创建任务（含目标明细，事务）
func (d *InstallDAO) CreateJob(ctx context.Context, job *model.BatchInstallJob, targets []*model.BatchInstallTarget) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(job).Error; err != nil {
			return err
		}
		for i := range targets {
			targets[i].JobID = job.ID
		}
		if len(targets) > 0 {
			if err := tx.CreateInBatches(targets, 100).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// GetJob 根据 ID 查询任务
func (d *InstallDAO) GetJob(ctx context.Context, id int64) (*model.BatchInstallJob, error) {
	var job model.BatchInstallJob
	if err := d.db.WithContext(ctx).First(&job, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &job, nil
}

// UpdateJob 更新任务（状态/计数等）
func (d *InstallDAO) UpdateJob(ctx context.Context, job *model.BatchInstallJob) error {
	return d.db.WithContext(ctx).Save(job).Error
}

// ListJobs 分页查询任务（可选状态过滤）
func (d *InstallDAO) ListJobs(ctx context.Context, page, size int, status string) ([]model.BatchInstallJob, int64, error) {
	var jobs []model.BatchInstallJob
	var total int64
	q := d.db.WithContext(ctx).Model(&model.BatchInstallJob{})
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := q.Scopes(Paginate(page, size)).Order("id DESC").Find(&jobs).Error; err != nil {
		return nil, 0, err
	}
	return jobs, total, nil
}

// ListTargets 分页查询任务目标明细（可选状态过滤）
func (d *InstallDAO) ListTargets(ctx context.Context, jobID int64, page, size int, status string) ([]model.BatchInstallTarget, int64, error) {
	var targets []model.BatchInstallTarget
	var total int64
	q := d.db.WithContext(ctx).Model(&model.BatchInstallTarget{}).Where("job_id = ?", jobID)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := q.Scopes(Paginate(page, size)).Order("id ASC").Find(&targets).Error; err != nil {
		return nil, 0, err
	}
	return targets, total, nil
}

// GetTarget 根据 ID 查询目标
func (d *InstallDAO) GetTarget(ctx context.Context, id int64) (*model.BatchInstallTarget, error) {
	var t model.BatchInstallTarget
	if err := d.db.WithContext(ctx).First(&t, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &t, nil
}

// GetTargetInJob 根据 job_id + id 查询目标（防止跨任务访问）
func (d *InstallDAO) GetTargetInJob(ctx context.Context, jobID, targetID int64) (*model.BatchInstallTarget, error) {
	var t model.BatchInstallTarget
	if err := d.db.WithContext(ctx).Where("job_id = ? AND id = ?", jobID, targetID).First(&t).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &t, nil
}

// UpdateTarget 更新目标（状态/日志/错误/server_id 等）
func (d *InstallDAO) UpdateTarget(ctx context.Context, t *model.BatchInstallTarget) error {
	return d.db.WithContext(ctx).Save(t).Error
}

// UpdateTargetColumns 按列更新目标（状态/日志/错误/时间戳等）
func (d *InstallDAO) UpdateTargetColumns(ctx context.Context, targetID int64, updates map[string]interface{}) error {
	return d.db.WithContext(ctx).Model(&model.BatchInstallTarget{}).
		Where("id = ?", targetID).Updates(updates).Error
}

// MarkTargetRunning 置目标为运行中（乐观条件更新，防止重复执行）
func (d *InstallDAO) MarkTargetRunning(ctx context.Context, targetID int64) error {
	res := d.db.WithContext(ctx).Model(&model.BatchInstallTarget{}).
		Where("id = ? AND status = ?", targetID, model.InstallTargetStatusPending).
		Updates(map[string]interface{}{
			"status":     model.InstallTargetStatusRunning,
			"started_at": gorm.Expr("NOW()"),
			"error_msg":  "",
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("目标不在 pending 状态，跳过执行")
	}
	return nil
}

// IncrJobStat 任务计数原子 +1（field: success/failed），并判断是否全部到达终态
func (d *InstallDAO) IncrJobStat(ctx context.Context, jobID int64, success bool) (finished bool, err error) {
	err = d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		col := "failed"
		if success {
			col = "success"
		}
		// 行锁读任务，防并发计数竞态
		var job model.BatchInstallJob
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&job, jobID).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.BatchInstallJob{}).Where("id = ?", jobID).
			Update(col, gorm.Expr(col+" + 1")).Error; err != nil {
			return err
		}
		if success {
			job.Success++
		} else {
			job.Failed++
		}
		finished = job.Success+job.Failed >= job.Total
		return nil
	})
	return finished, err
}

// FinishJob 任务全部终态后更新任务终态
func (d *InstallDAO) FinishJob(ctx context.Context, jobID int64, status string) error {
	return d.db.WithContext(ctx).Model(&model.BatchInstallJob{}).
		Where("id = ?", jobID).
		Updates(map[string]interface{}{
			"status":      status,
			"finished_at": gorm.Expr("NOW()"),
			"updated_at":  time.Now(),
		}).Error
}

// ClearJobPasswords 任务全部终态后清空全部目标的密码字段（安全要求：密码不留存）
func (d *InstallDAO) ClearJobPasswords(ctx context.Context, jobID int64) error {
	return d.db.WithContext(ctx).Model(&model.BatchInstallTarget{}).
		Where("job_id = ?", jobID).
		Updates(map[string]interface{}{
			"password_enc":      "",
			"sudo_password_enc": "",
		}).Error
}

// DeleteJob 物理删除任务及其目标明细（仅终态任务可调用，由 service 层校验）
func (d *InstallDAO) DeleteJob(ctx context.Context, jobID int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("job_id = ?", jobID).Delete(&model.BatchInstallTarget{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.BatchInstallJob{}, jobID).Error
	})
}

// StatsTargets 统计任务目标各状态数量（重试后刷新任务计数/终态用）
func (d *InstallDAO) StatsTargets(ctx context.Context, jobID int64) (success, failed, active int64, err error) {
	var rows []struct {
		Status string
		Cnt    int64
	}
	if err := d.db.WithContext(ctx).Model(&model.BatchInstallTarget{}).
		Select("status, COUNT(*) AS cnt").
		Where("job_id = ?", jobID).
		Group("status").Scan(&rows).Error; err != nil {
		return 0, 0, 0, err
	}
	for _, r := range rows {
		switch r.Status {
		case model.InstallTargetStatusSuccess:
			success = r.Cnt
		case model.InstallTargetStatusFailed:
			failed = r.Cnt
		default: // pending / running
			active += r.Cnt
		}
	}
	return success, failed, active, nil
}

// ListSuccessIPsByJob 查询任务内安装成功的目标 IP 列表（自动审批白名单用）
func (d *InstallDAO) ListSuccessIPsByJob(ctx context.Context, jobID int64) ([]string, error) {
	var ips []string
	err := d.db.WithContext(ctx).Model(&model.BatchInstallTarget{}).
		Where("job_id = ? AND status = ?", jobID, model.InstallTargetStatusSuccess).
		Pluck("ip", &ips).Error
	return ips, err
}

// CountPendingTargets 统计任务内未到终态的目标数
func (d *InstallDAO) CountPendingTargets(ctx context.Context, jobID int64) (int64, error) {
	var count int64
	err := d.db.WithContext(ctx).Model(&model.BatchInstallTarget{}).
		Where("job_id = ? AND status IN ?", jobID,
			[]string{model.InstallTargetStatusPending, model.InstallTargetStatusRunning}).
		Count(&count).Error
	return count, err
}
