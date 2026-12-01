package service

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"dsms-server/internal/dao/cache"
	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/dao/tsdb"
	"dsms-server/internal/model"
	appErr "dsms-server/internal/pkg/errors"
	appLog "dsms-server/internal/pkg/logger"
)

// ClientService 客户端服务（任务拉取、状态上报、包下载）
type ClientService struct {
	serverDAO  *mysql.ServerDAO
	taskDAO    *mysql.TaskDAO
	packageDAO *mysql.PackageDAO
	cache      *cache.RedisCache
	tsdb       *tsdb.DAO
	db         *gorm.DB
}

func NewClientService(
	serverDAO *mysql.ServerDAO,
	taskDAO *mysql.TaskDAO,
	packageDAO *mysql.PackageDAO,
	rc *cache.RedisCache,
	td *tsdb.DAO,
	db *gorm.DB,
) *ClientService {
	return &ClientService{
		serverDAO:  serverDAO,
		taskDAO:    taskDAO,
		packageDAO: packageDAO,
		cache:      rc,
		tsdb:       td,
		db:         db,
	}
}

// ========== 请求/响应结构体 ==========

// ClientPackageInfo 客户端包下载信息
type ClientPackageInfo struct {
	PackageID   int64  `json:"package_id"`
	PackageName string `json:"package_name"`
	Version     string `json:"version"`
	OSArch      string `json:"os_arch"`
	FileSize    int64  `json:"file_size"`
	SHA256      string `json:"sha256"`
	DownloadURL string `json:"download_url"`
}

// ClientTaskResponse 客户端拉取任务响应
type ClientTaskResponse struct {
	TaskID      string             `json:"task_id"`
	TaskName    string             `json:"task_name"`
	ProcessName string             `json:"process_name"`
	CPUMin      int                `json:"cpu_min"`
	CPUMax      int                `json:"cpu_max"`
	MemMin      int                `json:"mem_min"`
	MemMax      int                `json:"mem_max"`
	Duration    int                `json:"duration"`
	Status      bool               `json:"status"`
	Description string             `json:"description"`
	Args        []string           `json:"args,omitempty"`
	Env         map[string]string  `json:"env,omitempty"`
	Package     *ClientPackageInfo `json:"package,omitempty"`
}

// ClientTaskStatus 客户端上报的任务运行状态
type ClientTaskStatus struct {
	TaskID      string  `json:"task_id"`
	TaskName    string  `json:"task_name"`
	ProcessName string  `json:"process_name"`
	ElapsedSec  int64   `json:"elapsed_sec"`
	State       string  `json:"state"` // running/paused/stopped/completed
	CPUUsage    float64 `json:"cpu_usage"`
	MemUsage    float64 `json:"mem_usage"`
	PID         int     `json:"pid"`
}

// ClientStatusRequest 客户端状态/心跳上报
type ClientStatusRequest struct {
	Online        bool              `json:"online"`
	CPUUsage      float64           `json:"cpu_usage"`
	MemUsage      float64           `json:"mem_usage"`
	DiskUsage     float64           `json:"disk_usage"`
	LoadStatus    string            `json:"load_status"` // normal/overloaded/paused
	CurrentTask   *ClientTaskStatus `json:"current_task,omitempty"`
	ClientVersion string            `json:"client_version"`
	Timestamp     int64             `json:"timestamp"` // 客户端时间戳（秒），0 则用服务端时间

	// 扩展指标（可选）
	UptimeSeconds int64   `json:"uptime_seconds"`
	NetRxBytes    int64   `json:"net_rx_bytes"`
	NetTxBytes    int64   `json:"net_tx_bytes"`
	Load1m        float64 `json:"load_1m"`
	Load5m        float64 `json:"load_5m"`
	Load15m       float64 `json:"load_15m"`
	ProcessCount  int     `json:"process_count"`
}

// ConfigUpdate 下发给客户端的配置更新
type ConfigUpdate struct {
	SampleInterval    *int `json:"sample_interval,omitempty"`
	CheckTime         *int `json:"check_time,omitempty"`
	HeartbeatInterval *int `json:"heartbeat_interval,omitempty"`
	CPUHigh           *int `json:"cpu_high,omitempty"`
	CPULow            *int `json:"cpu_low,omitempty"`
	MemHigh           *int `json:"mem_high,omitempty"`
	MemLow            *int `json:"mem_low,omitempty"`
	OverloadConfirm   *int `json:"overload_confirm,omitempty"`
	RecoveryConfirm   *int `json:"recovery_confirm,omitempty"`
	AvgWindow         *int `json:"avg_window,omitempty"`
}

// ClientStatusResponse 状态上报响应
type ClientStatusResponse struct {
	Ack          bool          `json:"ack"`
	ConfigUpdate *ConfigUpdate `json:"config_update,omitempty"`
}

// ========== 任务拉取 ==========

// GetClientTask 客户端按 ServerID 拉取绑定任务
// 返回的响应中 task_id 为空表示无任务
func (s *ClientService) GetClientTask(ctx context.Context, serverID string) (*ClientTaskResponse, error) {
	// 1. 查询服务器
	srv, err := s.serverDAO.GetByServerID(ctx, serverID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询服务器失败", err)
	}
	if srv == nil {
		return nil, appErr.Unauthorized("服务器不存在或已删除")
	}

	// 2. 查询绑定任务
	task, binding, err := s.taskDAO.GetTaskByServerID(ctx, serverID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询绑定任务失败", err)
	}

	// 3. 更新心跳（拉取任务视为在线）
	s.touchHeartbeat(ctx, serverID, srv, "")

	// 4. 无绑定或任务禁用或已完成 → 返回空任务
	if binding == nil || task == nil || task.Status != 1 || binding.BindStatus == 1 {
		// 更新 Redis 在线状态（仅在线标记）
		s.touchOnlineRedis(ctx, srv, "")
		return &ClientTaskResponse{Status: false}, nil
	}

	// 4.5 运行时间段过滤：不在每日运行时间段内 → 返回空任务
	// 语义与暂停一致：客户端跑完当前正在执行的 task 后不再接收新 task
	if !inRunWindow(time.Now(), taskRunStart(task), taskRunEnd(task)) {
		s.touchOnlineRedis(ctx, srv, task.TaskID)
		if appLog.Logger != nil {
			appLog.Logger.Debug("task outside run window",
				zap.String("server_id", serverID),
				zap.String("task_id", task.TaskID),
			)
		}
		return &ClientTaskResponse{Status: false}, nil
	}

	// 5. 构造响应（含包下载信息）
	resp := &ClientTaskResponse{
		TaskID:      task.TaskID,
		TaskName:    task.TaskName,
		ProcessName: task.ProcessName,
		CPUMin:      task.CPUMin,
		CPUMax:      task.CPUMax,
		MemMin:      task.MemMin,
		MemMax:      task.MemMax,
		Duration:    task.Duration,
		Status:      true,
	}
	if task.Description != nil {
		resp.Description = *task.Description
	}
	if task.Args != nil && *task.Args != "" {
		_ = json.Unmarshal([]byte(*task.Args), &resp.Args)
	}
	if task.Env != nil && *task.Env != "" {
		_ = json.Unmarshal([]byte(*task.Env), &resp.Env)
	}

	// 包下载信息
	if task.PackageID != nil {
		if pkg, err := s.packageDAO.GetByID(ctx, *task.PackageID); err == nil && pkg != nil {
			resp.Package = &ClientPackageInfo{
				PackageID:   pkg.ID,
				PackageName: pkg.PackageName,
				Version:     pkg.Version,
				OSArch:      pkg.OSArch,
				FileSize:    pkg.FileSize,
				SHA256:      pkg.SHA256,
				DownloadURL: "/api/v1/client/package/download?package_id=" + itoa(pkg.ID),
			}
		}
	}

	// 更新 Redis 在线状态（含任务标记）
	s.touchOnlineRedis(ctx, srv, task.TaskID)

	if appLog.Logger != nil {
		appLog.Logger.Debug("client task fetched",
			zap.String("server_id", serverID),
			zap.String("task_id", task.TaskID),
		)
	}
	return resp, nil
}

// ========== 状态/心跳上报 ==========

// ReportStatus 处理客户端状态上报
// 三路写入：Redis（实时在线）+ TDengine（时序指标）+ MariaDB（心跳）
func (s *ClientService) ReportStatus(ctx context.Context, serverID string, req *ClientStatusRequest) (*ClientStatusResponse, error) {
	// 1. 查询服务器
	srv, err := s.serverDAO.GetByServerID(ctx, serverID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询服务器失败", err)
	}
	if srv == nil {
		return nil, appErr.Unauthorized("服务器不存在或已删除")
	}

	// 2. 归一化负载状态
	loadStatus := req.LoadStatus
	if loadStatus == "" {
		loadStatus = "normal"
	}

	// 判定机制：CPU 与内存须"同时"达到高阈值才认定为 overloaded。
	// 客户端按单维度（或）判定上报 overloaded 时，服务端双维度复核，不满足则降级为 normal。
	if loadStatus == "overloaded" {
		cpuHigh, memHigh := s.overloadThresholds(ctx)
		if !(req.CPUUsage >= cpuHigh && req.MemUsage >= memHigh) {
			loadStatus = "normal"
		}
	}
	req.LoadStatus = loadStatus

	// 3. Redis：实时在线状态
	redisStatus := &model.ServerStatusRedis{
		ServerID:   serverID,
		Hostname:   srv.Hostname,
		Status:     "online",
		CPUUsage:   req.CPUUsage,
		MemUsage:   req.MemUsage,
		DiskUsage:  req.DiskUsage,
		LoadStatus: loadStatus,
		LastBeatTS: time.Now().Unix(),
	}
	if srv.GroupID != nil {
		redisStatus.GroupID = *srv.GroupID
	}
	if req.CurrentTask != nil {
		redisStatus.TaskID = req.CurrentTask.TaskID
	}
	if !req.Online {
		redisStatus.Status = "offline"
	}
	if err := s.cache.SetServerStatus(ctx, redisStatus); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("set server status in redis failed",
				zap.String("server_id", serverID), zap.Error(err))
		}
	}

	// 4. TDengine：时序指标写入（失败不阻断主流程）
	s.writeTSData(ctx, serverID, srv, req)

	// BUG-001: 客户端上报任务完成 → 标记绑定为已完成
	if req.CurrentTask != nil && req.CurrentTask.State == "completed" {
		if err := s.taskDAO.UpdateBindingStatus(ctx, serverID, 1); err != nil {
			if appLog.Logger != nil {
				appLog.Logger.Warn("update binding status to completed failed",
					zap.String("server_id", serverID), zap.Error(err))
			}
		}
	}

	// 5. MariaDB：更新心跳
	s.touchHeartbeat(ctx, serverID, srv, req.ClientVersion)

	// 6. 读取配置下发
	configUpdate := s.loadConfigUpdate(ctx)

	return &ClientStatusResponse{
		Ack:          true,
		ConfigUpdate: configUpdate,
	}, nil
}

// writeTSData 写入 TDengine（指标 + 心跳 + 任务状态）
func (s *ClientService) writeTSData(ctx context.Context, serverID string, srv *model.Server, req *ClientStatusRequest) {
	if s.tsdb == nil {
		return
	}
	ts := time.Now()
	if req.Timestamp > 0 {
		ts = time.Unix(req.Timestamp, 0)
	}

	// 指标
	groupID := int64(0)
	if srv.GroupID != nil {
		groupID = *srv.GroupID
	}
	mp := &tsdb.MetricPoint{
		ServerID:   serverID,
		Hostname:   srv.Hostname,
		GroupID:    groupID,
		CPUUsage:   req.CPUUsage,
		MemUsage:   req.MemUsage,
		DiskUsage:  req.DiskUsage,
		NetRxBytes: req.NetRxBytes,
		NetTxBytes: req.NetTxBytes,
		Load1m:     req.Load1m,
		Load5m:     req.Load5m,
		Load15m:    req.Load15m,
		ProcessCnt: req.ProcessCount,
		LoadStatus: req.LoadStatus,
		Ts:         ts,
	}
	if err := s.tsdb.WriteMetrics(ctx, mp); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("write tdengine metrics failed",
				zap.String("server_id", serverID), zap.Error(err))
		}
	}

	// 心跳
	osInfo, arch := "", ""
	if srv.OSInfo != nil {
		osInfo = *srv.OSInfo
	}
	if srv.Arch != nil {
		arch = *srv.Arch
	}
	cpuCores := 0
	if srv.CPUCores != nil {
		cpuCores = *srv.CPUCores
	}
	memTotal := int64(0)
	if srv.MemTotalMB != nil {
		memTotal = *srv.MemTotalMB
	}
	diskTotal := 0
	if srv.DiskTotalGB != nil {
		diskTotal = *srv.DiskTotalGB
	}
	hp := &tsdb.HeartbeatPoint{
		ServerID:    serverID,
		Hostname:    srv.Hostname,
		CliVersion:  req.ClientVersion,
		UptimeSec:   req.UptimeSeconds,
		CPUCores:    cpuCores,
		MemTotalMB:  memTotal,
		DiskTotalGB: diskTotal,
		OSInfo:      osInfo,
		Arch:        arch,
		Ts:          ts,
	}
	if err := s.tsdb.WriteHeartbeat(ctx, hp); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("write tdengine heartbeat failed",
				zap.String("server_id", serverID), zap.Error(err))
		}
	}

	// 任务执行状态
	if req.CurrentTask != nil && req.CurrentTask.TaskID != "" {
		tp := &tsdb.TaskExecPoint{
			ServerID:    serverID,
			TaskID:      req.CurrentTask.TaskID,
			TaskName:    req.CurrentTask.TaskName,
			ProcessName: req.CurrentTask.ProcessName,
			Status:      req.CurrentTask.State,
			CPUUsage:    req.CurrentTask.CPUUsage,
			MemUsage:    req.CurrentTask.MemUsage,
			PID:         req.CurrentTask.PID,
			Ts:          ts,
		}
		if err := s.tsdb.WriteTaskExec(ctx, tp); err != nil {
			if appLog.Logger != nil {
				appLog.Logger.Warn("write tdengine task exec failed",
					zap.String("server_id", serverID), zap.Error(err))
			}
		}
	}
}

// overloadThresholds 读取 overloaded 判定阈值（sys_config 可配，默认 cpu 80 / mem 85，与客户端默认一致）
func (s *ClientService) overloadThresholds(ctx context.Context) (float64, float64) {
	cpuHigh, memHigh := 80.0, 85.0
	var configs []model.SysConfig
	if err := s.db.WithContext(ctx).
		Where("config_key IN ?", []string{"resource.cpu_high", "resource.mem_high"}).
		Find(&configs).Error; err != nil {
		return cpuHigh, memHigh
	}
	for _, c := range configs {
		if c.ConfigValue == nil {
			continue
		}
		v, err := strconv.ParseFloat(*c.ConfigValue, 64)
		if err != nil {
			continue
		}
		switch c.ConfigKey {
		case "resource.cpu_high":
			cpuHigh = v
		case "resource.mem_high":
			memHigh = v
		}
	}
	return cpuHigh, memHigh
}

// touchHeartbeat 更新 MariaDB 心跳时间
func (s *ClientService) touchHeartbeat(ctx context.Context, serverID string, srv *model.Server, clientVersion string) {
	if clientVersion == "" && srv.ClientVersion != nil {
		clientVersion = *srv.ClientVersion
	}
	if err := s.serverDAO.UpdateHeartbeat(ctx, serverID, clientVersion); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("update heartbeat failed",
				zap.String("server_id", serverID), zap.Error(err))
		}
	}
}

// touchOnlineRedis 更新 Redis 在线状态（任务拉取时）
// 仅刷新在线/任务/心跳字段，保留最近一次心跳上报的指标，
// 避免 30s 任务轮询用零值覆盖 /client/status 写入的真实指标
func (s *ClientService) touchOnlineRedis(ctx context.Context, srv *model.Server, taskID string) {
	status := &model.ServerStatusRedis{
		ServerID:   srv.ServerID,
		Hostname:   srv.Hostname,
		Status:     "online",
		TaskID:     taskID,
		LastBeatTS: time.Now().Unix(),
	}
	if srv.GroupID != nil {
		status.GroupID = *srv.GroupID
	}
	if prev, err := s.cache.GetServerStatus(ctx, srv.ServerID); err == nil && prev != nil {
		status.CPUUsage = prev.CPUUsage
		status.MemUsage = prev.MemUsage
		status.DiskUsage = prev.DiskUsage
		status.LoadStatus = prev.LoadStatus
	}
	if err := s.cache.SetServerStatus(ctx, status); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("set online status failed",
				zap.String("server_id", srv.ServerID), zap.Error(err))
		}
	}
}

// loadConfigUpdate 从系统配置读取客户端可下发配置
func (s *ClientService) loadConfigUpdate(ctx context.Context) *ConfigUpdate {
	cfg := &ConfigUpdate{}
	keys := map[string]**int{
		"monitor.sample_interval":   &cfg.SampleInterval,
		"client.check_time":         &cfg.CheckTime,
		"client.heartbeat_interval": &cfg.HeartbeatInterval,
		"resource.cpu_high":         &cfg.CPUHigh,
		"resource.cpu_low":          &cfg.CPULow,
		"resource.mem_high":         &cfg.MemHigh,
		"resource.mem_low":          &cfg.MemLow,
		"resource.overload_confirm": &cfg.OverloadConfirm,
		"resource.recovery_confirm": &cfg.RecoveryConfirm,
		"resource.avg_window":       &cfg.AvgWindow,
	}

	var configs []model.SysConfig
	if err := s.db.WithContext(ctx).
		Where("config_key IN ?", []string{
			"monitor.sample_interval", "client.check_time", "client.heartbeat_interval",
			"resource.cpu_high", "resource.cpu_low", "resource.mem_high", "resource.mem_low",
			"resource.overload_confirm", "resource.recovery_confirm", "resource.avg_window",
		}).
		Find(&configs).Error; err != nil {
		return nil
	}

	found := false
	for _, c := range configs {
		if c.ConfigValue == nil {
			continue
		}
		v, err := parseIntSafe(*c.ConfigValue)
		if err != nil {
			continue
		}
		if target, ok := keys[c.ConfigKey]; ok && target != nil {
			val := v
			*target = &val
			found = true
		}
	}
	if !found {
		return nil
	}
	return cfg
}

// ========== 包下载 ==========

// DownloadPackage 客户端下载任务二进制包
// 校验：包必须属于该服务器绑定的任务，或为内置包（source=builtin）
func (s *ClientService) DownloadPackage(ctx context.Context, serverID string, packageID int64) (*model.TaskPackage, error) {
	pkg, err := s.packageDAO.GetByID(ctx, packageID)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询包失败", err)
	}
	if pkg == nil {
		return nil, appErr.NotFound("二进制包不存在")
	}

	// 校验授权：内置包允许下载；外部包必须属于绑定任务
	if pkg.Source != "builtin" {
		task, _, err := s.taskDAO.GetTaskByServerID(ctx, serverID)
		if err != nil {
			return nil, appErr.Wrap(appErr.CodeDBError, "查询绑定任务失败", err)
		}
		if task == nil || task.PackageID == nil || *task.PackageID != packageID {
			return nil, appErr.Forbidden("无权下载该二进制包（非绑定任务的程序包）")
		}
	}

	// 文件存在性校验
	if _, err := os.Stat(pkg.FilePath); err != nil {
		return nil, appErr.NotFound("包文件不存在或已被清理")
	}

	return pkg, nil
}

// itoa 简易 int64 → string
func itoa(v int64) string {
	return strconv.FormatInt(v, 10)
}

func parseIntSafe(s string) (int, error) {
	return strconv.Atoi(s)
}
