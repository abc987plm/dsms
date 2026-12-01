package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"dsms-server/internal/dao/cache"
	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/model"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/idgen"
	appLog "dsms-server/internal/pkg/logger"
)

// TaskService 任务管理服务
type TaskService struct {
	taskDAO   *mysql.TaskDAO
	serverDAO *mysql.ServerDAO
	cache     *cache.RedisCache
	db        *gorm.DB
}

func NewTaskService(taskDAO *mysql.TaskDAO, serverDAO *mysql.ServerDAO, rc *cache.RedisCache, db *gorm.DB) *TaskService {
	return &TaskService{taskDAO: taskDAO, serverDAO: serverDAO, cache: rc, db: db}
}

// ========== 请求/响应结构体 ==========

// CreateTaskRequest 创建任务
type CreateTaskRequest struct {
	TaskName    string            `json:"task_name" binding:"required,min=1,max=128"`
	PackageID   int64             `json:"package_id"`
	ProcessName string            `json:"process_name" binding:"required,min=1,max=64"`
	CPUMin      int               `json:"cpu_min"`
	CPUMax      int               `json:"cpu_max"`
	MemMin      int               `json:"mem_min"`
	MemMax      int               `json:"mem_max"`
	Duration    int               `json:"duration"`
	// Status 任务状态（0禁用/1启用/2暂停）
	Status      int8              `json:"status"`
	// RunStart 每日运行开始时间 "HH:MM"，与 RunEnd 同时为空表示全天运行
	RunStart    string            `json:"run_start"`
	// RunEnd 每日运行结束时间 "HH:MM"
	RunEnd      string            `json:"run_end"`
	Args        []string          `json:"args"`
	Env         map[string]string `json:"env"`
	Description string            `json:"description"`
}

// UpdateTaskRequest 更新任务
type UpdateTaskRequest struct {
	TaskName    *string            `json:"task_name"`
	PackageID   *int64             `json:"package_id"`
	ProcessName *string            `json:"process_name"`
	CPUMin      *int               `json:"cpu_min"`
	CPUMax      *int               `json:"cpu_max"`
	MemMin      *int               `json:"mem_min"`
	MemMax      *int               `json:"mem_max"`
	Duration    *int               `json:"duration"`
	// Status 任务状态（0禁用/1启用/2暂停）
	Status      *int8              `json:"status"`
	RunStart    *string            `json:"run_start"`
	RunEnd      *string            `json:"run_end"`
	Args        *[]string          `json:"args"`
	Env         *map[string]string `json:"env"`
	Description *string            `json:"description"`
}

// TaskListItem 任务列表项（含绑定服务器数量）
type TaskListItem struct {
	model.Task
	BoundServers int64 `json:"bound_servers"`
}

// TaskDetail 任务详情（含绑定服务器列表）
type TaskDetail struct {
	Task            model.Task         `json:"task"`
	BoundServers    []*TaskBoundServer `json:"bound_servers"`
	PackageName     string             `json:"package_name,omitempty"`
	PackageVersion  string             `json:"package_version,omitempty"`
	PackageOSArch   string             `json:"package_os_arch,omitempty"` // linux-arm64/linux-amd64/windows-amd64，用于绑定服务器过滤
}

// TaskBoundServer 任务绑定的服务器
type TaskBoundServer struct {
	ServerID string `json:"server_id"`
	Hostname string `json:"hostname"`
	IP       string `json:"ip,omitempty"`
	Online   bool   `json:"online"`
	BoundAt  string `json:"bound_at,omitempty"`
}

// ========== 任务 CRUD ==========

// validateResourceRanges 校验资源区间与时长
func validateResourceRanges(cpuMin, cpuMax, memMin, memMax, duration int) error {
	if cpuMin < 0 || cpuMax < 0 || cpuMin > 100 || cpuMax > 100 {
		return appErr.InvalidParams("CPU 使用率范围必须在 0-100 之间")
	}
	if cpuMin > cpuMax {
		return appErr.InvalidParams("CPU 下限不能大于上限")
	}
	if memMin < 0 || memMax < 0 || memMin > 100 || memMax > 100 {
		return appErr.InvalidParams("内存使用率范围必须在 0-100 之间")
	}
	if memMin > memMax {
		return appErr.InvalidParams("内存下限不能大于上限")
	}
	if duration <= 0 {
		return appErr.InvalidParams("任务执行时长必须大于 0")
	}
	return nil
}

// parseHHMM 解析 "HH:MM" 为当日分钟数（0-1439），非法返回 -1
func parseHHMM(s string) int {
	if len(s) != 5 || s[2] != ':' {
		return -1
	}
	h := int(s[0]-'0')*10 + int(s[1]-'0')
	m := int(s[3]-'0')*10 + int(s[4]-'0')
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return -1
	}
	return h*60 + m
}

func taskRunStart(t *model.Task) string {
	if t.RunStart == nil {
		return ""
	}
	return *t.RunStart
}

func taskRunEnd(t *model.Task) string {
	if t.RunEnd == nil {
		return ""
	}
	return *t.RunEnd
}

// validateRunWindow 校验运行时间段：两者须同时为空或同时合法；相等视为全天
func validateRunWindow(start, end string) error {
	if start == "" && end == "" {
		return nil
	}
	if start == "" || end == "" {
		return appErr.InvalidParams("运行时间段须同时填写开始与结束时间（或同时留空表示全天）")
	}
	if parseHHMM(start) < 0 || parseHHMM(end) < 0 {
		return appErr.InvalidParams("运行时间格式必须为 HH:MM（如 08:00）")
	}
	return nil
}

// inRunWindow 判断 now（Asia/Shanghai）是否在每日运行时间段内
// 空/相等视为全天；start > end 表示跨天（如 22:00~06:00）
func inRunWindow(now time.Time, start, end string) bool {
	if start == "" || end == "" || start == end {
		return true
	}
	s, e := parseHHMM(start), parseHHMM(end)
	if s < 0 || e < 0 {
		return true
	}
	local := now.In(cst)
	cur := local.Hour()*60 + local.Minute()
	if s < e {
		return cur >= s && cur < e
	}
	return cur >= s || cur < e
}

// CreateTask 创建任务
func (s *TaskService) CreateTask(ctx context.Context, req *CreateTaskRequest, operatorID int64) (*model.Task, error) {
	if err := validateResourceRanges(req.CPUMin, req.CPUMax, req.MemMin, req.MemMax, req.Duration); err != nil {
		return nil, err
	}
	if err := validateRunWindow(req.RunStart, req.RunEnd); err != nil {
		return nil, err
	}

	// 任务名唯一校验
	var count int64
	if err := s.db.WithContext(ctx).Model(&model.Task{}).
		Where("task_name = ? AND deleted_at IS NULL", req.TaskName).Count(&count).Error; err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "校验任务名失败", err)
	}
	if count > 0 {
		return nil, appErr.Conflict("任务名称已存在")
	}

	// 生成 task_id（先创建获取自增 ID，再回填）
	task := model.Task{
		TaskName:    req.TaskName,
		ProcessName: req.ProcessName,
		CPUMin:      req.CPUMin,
		CPUMax:      req.CPUMax,
		MemMin:      req.MemMin,
		MemMax:      req.MemMax,
		Duration:    req.Duration,
		Status:      1,
		CreatedBy:   &operatorID,
	}
	if req.PackageID > 0 {
		task.PackageID = &req.PackageID
	}
	if req.Status == 0 || req.Status == 1 || req.Status == 2 {
		task.Status = req.Status
	}
	if req.RunStart != "" && req.RunEnd != "" {
		task.RunStart = &req.RunStart
		task.RunEnd = &req.RunEnd
	}
	if req.Description != "" {
		task.Description = &req.Description
	}
	if len(req.Args) > 0 {
		if b, err := json.Marshal(req.Args); err == nil {
			s := string(b)
			task.Args = &s
		}
	}
	if len(req.Env) > 0 {
		if b, err := json.Marshal(req.Env); err == nil {
			s := string(b)
			task.Env = &s
		}
	}

	// 事务：创建任务 + 生成 task_id
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&task).Error; err != nil {
			return err
		}
		taskID := idgen.TaskID(uint64(task.ID))
		return tx.Model(&model.Task{}).Where("id = ?", task.ID).Update("task_id", taskID).Error
	})
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "创建任务失败", err)
	}
	task.TaskID = idgen.TaskID(uint64(task.ID))

	if appLog.Logger != nil {
		appLog.Logger.Info("task created",
			zap.String("task_id", task.TaskID),
			zap.String("task_name", req.TaskName),
			zap.Int64("operator", operatorID),
		)
	}
	return &task, nil
}

// UpdateTask 更新任务（scope: 数据范围校验，F6.3/F6.4）
func (s *TaskService) UpdateTask(ctx context.Context, taskID string, req *UpdateTaskRequest, operatorID int64, scope []int64) (*model.Task, error) {
	task, err := s.taskDAO.GetByTaskID(ctx, taskID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询任务失败", err)
	}
	if task == nil {
		return nil, appErr.NotFound("任务不存在")
	}
	// 数据范围校验：任务不在用户数据范围内视为不存在
	ok, err := s.taskInScope(ctx, taskID, scope)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, appErr.NotFound("任务不存在")
	}

	if req.TaskName != nil {
		if *req.TaskName == "" {
			return nil, appErr.InvalidParams("任务名称不能为空")
		}
		task.TaskName = *req.TaskName
	}
	if req.PackageID != nil {
		if *req.PackageID > 0 {
			task.PackageID = req.PackageID
		} else {
			task.PackageID = nil
		}
	}
	if req.ProcessName != nil {
		task.ProcessName = *req.ProcessName
	}
	if req.CPUMin != nil {
		task.CPUMin = *req.CPUMin
	}
	if req.CPUMax != nil {
		task.CPUMax = *req.CPUMax
	}
	if req.MemMin != nil {
		task.MemMin = *req.MemMin
	}
	if req.MemMax != nil {
		task.MemMax = *req.MemMax
	}
	if req.Duration != nil {
		task.Duration = *req.Duration
	}
	if req.Description != nil {
		if *req.Description == "" {
			task.Description = nil
		} else {
			task.Description = req.Description
		}
	}
	if req.Args != nil {
		if len(*req.Args) == 0 {
			task.Args = nil
		} else if b, err := json.Marshal(*req.Args); err == nil {
			s := string(b)
			task.Args = &s
		}
	}
	if req.Env != nil {
		if len(*req.Env) == 0 {
			task.Env = nil
		} else if b, err := json.Marshal(*req.Env); err == nil {
			s := string(b)
			task.Env = &s
		}
	}
	if req.Status != nil {
		if *req.Status != 0 && *req.Status != 1 && *req.Status != 2 {
			return nil, appErr.InvalidParams("状态值无效（0禁用/1启用/2暂停）")
		}
		task.Status = *req.Status
	}
	if req.RunStart != nil || req.RunEnd != nil {
		start, end := taskRunStart(task), taskRunEnd(task)
		if req.RunStart != nil {
			start = *req.RunStart
		}
		if req.RunEnd != nil {
			end = *req.RunEnd
		}
		if err := validateRunWindow(start, end); err != nil {
			return nil, err
		}
		if start == "" || end == "" {
			task.RunStart, task.RunEnd = nil, nil
		} else {
			task.RunStart, task.RunEnd = &start, &end
		}
	}

	if err := validateResourceRanges(task.CPUMin, task.CPUMax, task.MemMin, task.MemMax, task.Duration); err != nil {
		return nil, err
	}

	if err := s.taskDAO.Update(ctx, task); err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "更新任务失败", err)
	}

	// 任务禁用 → 通知所有绑定服务器停止任务（清除 Redis 任务绑定）
	if req.Status != nil && *req.Status == 0 {
		s.clearTaskFromRedis(ctx, task.TaskID)
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("task updated",
			zap.String("task_id", taskID), zap.Int64("operator", operatorID))
	}
	return task, nil
}

// DeleteTask 删除任务（解绑 + 清理 Redis + 软删除；scope: 数据范围校验）
func (s *TaskService) DeleteTask(ctx context.Context, taskID string, operatorID int64, scope []int64) error {
	task, err := s.taskDAO.GetByTaskID(ctx, taskID)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "查询任务失败", err)
	}
	if task == nil {
		return appErr.NotFound("任务不存在")
	}
	// 数据范围校验
	ok, err := s.taskInScope(ctx, taskID, scope)
	if err != nil {
		return err
	}
	if !ok {
		return appErr.NotFound("任务不存在")
	}

	if err := s.taskDAO.Delete(ctx, task.ID); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "删除任务失败", err)
	}

	// 清理 Redis 中绑定该任务的服务器任务标记
	s.clearTaskFromRedis(ctx, taskID)

	if appLog.Logger != nil {
		appLog.Logger.Info("task deleted",
			zap.String("task_id", taskID),
			zap.String("task_name", task.TaskName),
			zap.Int64("operator", operatorID),
		)
	}
	return nil
}

// clearTaskFromRedis 清除所有绑定该任务的服务器的 Redis 任务标记
func (s *TaskService) clearTaskFromRedis(ctx context.Context, taskID string) {
	serverIDs, err := s.taskDAO.GetServerIDsByTaskID(ctx, taskID)
	if err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("get server ids by task failed", zap.Error(err))
		}
		return
	}
	for _, sid := range serverIDs {
		_ = s.cache.DelServerTask(ctx, sid)
	}
}

// ListTasks 任务列表（含绑定服务器数量；scope: 数据范围过滤）
func (s *TaskService) ListTasks(ctx context.Context, page, size int, keyword, status string, scope []int64) ([]*TaskListItem, int64, error) {
	tasks, total, err := s.taskDAO.List(ctx, page, size, keyword, status, scope)
	if err != nil {
		return nil, 0, appErr.Wrap(appErr.CodeDBError, "查询任务列表失败", err)
	}

	items := make([]*TaskListItem, 0, len(tasks))
	for i := range tasks {
		t := tasks[i]
		item := &TaskListItem{Task: t}
		cnt, err := s.taskDAO.CountBindingsByTaskID(ctx, t.TaskID, scope)
		if err != nil {
			if appLog.Logger != nil {
				appLog.Logger.Warn("count bindings failed", zap.String("task_id", t.TaskID), zap.Error(err))
			}
		} else {
			item.BoundServers = cnt
		}
		items = append(items, item)
	}
	return items, total, nil
}

// GetTaskDetail 任务详情（含绑定服务器列表；scope: 数据范围校验 + 绑定服务器过滤）
func (s *TaskService) GetTaskDetail(ctx context.Context, taskID string, scope []int64) (*TaskDetail, error) {
	task, err := s.taskDAO.GetByTaskID(ctx, taskID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询任务失败", err)
	}
	if task == nil {
		return nil, appErr.NotFound("任务不存在")
	}
	// 数据范围校验：任务不在用户数据范围内视为不存在
	ok, err := s.taskInScope(ctx, taskID, scope)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, appErr.NotFound("任务不存在")
	}

	detail := &TaskDetail{Task: *task, BoundServers: []*TaskBoundServer{}}

	// 绑定服务器列表
	bindings, err := s.taskDAO.GetBindingsByTaskID(ctx, taskID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询绑定列表失败", err)
	}

	// 在线状态批量获取
	statusMap := s.getOnlineStatusMap(ctx)

	for _, b := range bindings {
		srv, err := s.serverDAO.GetByServerID(ctx, b.ServerID)
		if err != nil || srv == nil {
			continue
		}
		// 数据范围过滤：受限用户仅可见其组内绑定的服务器
		if !scopeIsAll(scope) {
			if srv.GroupID == nil || !scopeContains(scope, *srv.GroupID) {
				continue
			}
		}
		bs := &TaskBoundServer{
			ServerID: srv.ServerID,
			Hostname: srv.Hostname,
			Online:   false,
			BoundAt:  b.BoundAt.In(cst).Format("2006-01-02 15:04:05"),
		}
		if srv.IP != nil {
			bs.IP = *srv.IP
		}
		if st, ok := statusMap[srv.ServerID]; ok {
			bs.Online = st.Status == "online"
		}
		detail.BoundServers = append(detail.BoundServers, bs)
	}

	// 包信息
	if task.PackageID != nil {
		if pkg, err := s.getPackageByID(ctx, *task.PackageID); err == nil && pkg != nil {
			detail.PackageName = pkg.PackageName
			detail.PackageVersion = pkg.Version
			detail.PackageOSArch = pkg.OSArch
		}
	}

	return detail, nil
}

// ========== 任务绑定 ==========

// archCompatible 判断服务器与任务包架构是否兼容
// pkgOSArch: linux-arm64/linux-amd64/windows-amd64
// 服务器 os_info/arch 缺失或包架构未知时不过滤（宽松放行）
func archCompatible(pkgOSArch, serverOSInfo, serverArch string) bool {
	switch pkgOSArch {
	case "linux-arm64", "linux-amd64", "windows-amd64":
	default:
		return true
	}
	if serverArch == "" {
		return true
	}
	osLower := strings.ToLower(serverOSInfo)
	archLower := strings.ToLower(serverArch)
	// 发行版名称（Ubuntu/CentOS 等）可能不含 "linux" 字样，按"非 Windows 即 Linux"判定
	isWindows := strings.Contains(osLower, "windows")
	isLinux := !isWindows
	isARM64 := archLower == "aarch64" || archLower == "arm64"
	isAMD64 := archLower == "x86_64" || archLower == "amd64"
	switch pkgOSArch {
	case "linux-arm64":
		return isLinux && isARM64
	case "linux-amd64":
		return isLinux && isAMD64
	case "windows-amd64":
		return isWindows && isAMD64
	}
	return true
}

var osArchLabels = map[string]string{
	"linux-arm64":   "Linux ARM64（aarch64）",
	"linux-amd64":   "Linux AMD64（x86_64）",
	"windows-amd64": "Windows AMD64（x86_64）",
}

// BindTask 绑定任务到服务器（scope: 任务与目标服务器均须在数据范围内）
func (s *TaskService) BindTask(ctx context.Context, taskID, serverID string, operatorID int64, scope []int64) error {
	// 数据范围校验：任务可见
	ok, err := s.taskInScope(ctx, taskID, scope)
	if err != nil {
		return err
	}
	if !ok {
		return appErr.NotFound("任务不存在")
	}
	// 数据范围校验：目标服务器可见
	ok, err = s.serverInScope(ctx, serverID, scope)
	if err != nil {
		return err
	}
	if !ok {
		return appErr.NotFound("服务器不存在")
	}

	// 架构兼容校验：任务绑定了包时，服务器 OS/架构须与包架构匹配
	task, err := s.taskDAO.GetByTaskID(ctx, taskID)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "查询任务失败", err)
	}
	if task != nil && task.PackageID != nil {
		if pkg, perr := s.getPackageByID(ctx, *task.PackageID); perr == nil && pkg != nil {
			srv, serr := s.serverDAO.GetByServerID(ctx, serverID)
			if serr == nil && srv != nil {
				osInfo, arch := "", ""
				if srv.OSInfo != nil {
					osInfo = *srv.OSInfo
				}
				if srv.Arch != nil {
					arch = *srv.Arch
				}
				if !archCompatible(pkg.OSArch, osInfo, arch) {
					return appErr.InvalidParams(fmt.Sprintf(
						"服务器架构不兼容：任务包为 %s，仅支持对应架构服务器（当前服务器 OS=%s Arch=%s）",
						osArchLabels[pkg.OSArch], osInfo, arch))
				}
			}
		}
	}

	binding, err := s.taskDAO.BindTask(ctx, taskID, serverID, operatorID)
	if err != nil {
		switch {
		case err == mysql.ErrTaskNotFound, err == mysql.ErrTaskDisabled:
			return appErr.NotFound(err.Error())
		case err == mysql.ErrServerNotFound, err == mysql.ErrServerDisabled:
			return appErr.NotFound(err.Error())
		default:
			// 服务器已绑定其他任务 / 已绑定
			if he, ok := err.(*mysql.ServerHasTaskError); ok {
				return appErr.Conflict(fmt.Sprintf("该服务器已绑定任务 %s，请先解绑", he.TaskID))
			}
			if err == mysql.ErrAlreadyBound {
				return appErr.Conflict("该服务器已绑定此任务")
			}
			return appErr.Wrap(appErr.CodeDBError, "绑定任务失败", err)
		}
	}

	// 同步 Redis 服务器任务标记
	_ = s.cache.SetServerTask(ctx, serverID, taskID)

	if appLog.Logger != nil {
		appLog.Logger.Info("task bound",
			zap.String("task_id", taskID),
			zap.String("server_id", serverID),
			zap.Int64("operator", operatorID),
		)
	}
	_ = binding
	return nil
}

// UnbindTask 解绑任务（scope: 任务与目标服务器均须在数据范围内）
func (s *TaskService) UnbindTask(ctx context.Context, taskID, serverID string, operatorID int64, scope []int64) error {
	// 数据范围校验：任务可见
	ok, err := s.taskInScope(ctx, taskID, scope)
	if err != nil {
		return err
	}
	if !ok {
		return appErr.NotFound("任务不存在")
	}
	// 数据范围校验：目标服务器可见
	ok, err = s.serverInScope(ctx, serverID, scope)
	if err != nil {
		return err
	}
	if !ok {
		return appErr.NotFound("服务器不存在")
	}

	if err := s.taskDAO.UnbindTask(ctx, taskID, serverID); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "解绑任务失败", err)
	}
	_ = s.cache.DelServerTask(ctx, serverID)

	if appLog.Logger != nil {
		appLog.Logger.Info("task unbound",
			zap.String("task_id", taskID),
			zap.String("server_id", serverID),
			zap.Int64("operator", operatorID),
		)
	}
	return nil
}

// ========== 暂停/恢复 ==========

// PauseTask 暂停任务（启用 1 → 暂停 2）
// 语义：客户端跑完正在执行的 task 后，不再接收该任务新 task
// 实现：仅更新 Status=2，不清空 Redis 服务器任务标记（让正在跑的继续完成）。
// 客户端下次拉取任务时因 task.Status != 1 返回空，实现"跑完当前不再接收"。
func (s *TaskService) PauseTask(ctx context.Context, taskID string, operatorID int64, scope []int64) error {
	task, err := s.taskDAO.GetByTaskID(ctx, taskID)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "查询任务失败", err)
	}
	if task == nil {
		return appErr.NotFound("任务不存在")
	}
	ok, err := s.taskInScope(ctx, taskID, scope)
	if err != nil {
		return err
	}
	if !ok {
		return appErr.NotFound("任务不存在")
	}
	if task.Status != 1 {
		return appErr.InvalidParams("仅启用状态的任务可暂停")
	}

	task.Status = 2
	if err := s.taskDAO.Update(ctx, task); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "暂停任务失败", err)
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("task paused",
			zap.String("task_id", taskID),
			zap.String("task_name", task.TaskName),
			zap.Int64("operator", operatorID),
		)
	}
	return nil
}

// ResumeTask 恢复任务（暂停 2 / 禁用 0 → 启用 1）
// 恢复后重新同步 Redis 服务器任务标记，确保已绑定且未完成的服务器可拉取到任务。
func (s *TaskService) ResumeTask(ctx context.Context, taskID string, operatorID int64, scope []int64) error {
	task, err := s.taskDAO.GetByTaskID(ctx, taskID)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "查询任务失败", err)
	}
	if task == nil {
		return appErr.NotFound("任务不存在")
	}
	ok, err := s.taskInScope(ctx, taskID, scope)
	if err != nil {
		return err
	}
	if !ok {
		return appErr.NotFound("任务不存在")
	}
	if task.Status == 1 {
		return appErr.InvalidParams("任务已处于启用状态")
	}

	task.Status = 1
	if err := s.taskDAO.Update(ctx, task); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "恢复任务失败", err)
	}

	// 恢复时重新写入绑定服务器的 Redis 任务标记（仅针对 BindStatus != 1 即未完成的服务器）
	serverIDs, err := s.taskDAO.GetServerIDsByTaskID(ctx, taskID)
	if err == nil {
		for _, sid := range serverIDs {
			binding, bErr := s.taskDAO.GetBindingByServerID(ctx, sid)
			if bErr == nil && binding != nil && binding.BindStatus != 1 {
				_ = s.cache.SetServerTask(ctx, sid, taskID)
			}
		}
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("task resumed",
			zap.String("task_id", taskID),
			zap.String("task_name", task.TaskName),
			zap.Int64("operator", operatorID),
		)
	}
	return nil
}

// ========== 辅助函数 ==========

// taskInScope 校验任务是否在用户数据范围内（F6.3/F6.4）
// 任务可见性 = 存在绑定到用户组内服务器的绑定关系（与 TaskDAO.List 语义一致）
func (s *TaskService) taskInScope(ctx context.Context, taskID string, scope []int64) (bool, error) {
	if scopeIsAll(scope) {
		return true, nil
	}
	task, err := s.taskDAO.GetByTaskID(ctx, taskID)
	if err != nil {
		return false, appErr.Wrap(appErr.CodeDBError, "查询任务失败", err)
	}
	if task == nil {
		return false, nil
	}
	if scopeIsEmpty(scope) {
		return false, nil
	}
	var count int64
	err = s.db.WithContext(ctx).Model(&model.TaskBinding{}).
		Joins("JOIN servers s ON s.server_id = task_bindings.server_id AND s.deleted_at IS NULL").
		Where("task_bindings.task_id = ? AND s.group_id IN ?", taskID, scope).
		Count(&count).Error
	if err != nil {
		return false, appErr.Wrap(appErr.CodeDBError, "校验任务数据范围失败", err)
	}
	return count > 0, nil
}

// serverInScope 校验服务器是否在用户数据范围内
func (s *TaskService) serverInScope(ctx context.Context, serverID string, scope []int64) (bool, error) {
	return serverInScopeByDAO(ctx, s.serverDAO, serverID, scope)
}

func (s *TaskService) getOnlineStatusMap(ctx context.Context) map[string]*model.ServerStatusRedis {
	statuses, err := s.cache.GetAllServerStatus(ctx)
	if err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("get all server status failed", zap.Error(err))
		}
		return map[string]*model.ServerStatusRedis{}
	}
	m := make(map[string]*model.ServerStatusRedis, len(statuses))
	for _, st := range statuses {
		m[st.ServerID] = st
	}
	return m
}

func (s *TaskService) getPackageByID(ctx context.Context, id int64) (*model.TaskPackage, error) {
	var pkg model.TaskPackage
	err := s.db.WithContext(ctx).First(&pkg, id).Error
	if err != nil {
		return nil, err
	}
	return &pkg, nil
}
