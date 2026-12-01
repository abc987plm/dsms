// Package task 任务生命周期管理（单任务约束、崩溃重启保护、暂停/恢复/停止）
package task

import (
	"fmt"
	"sync"
	"time"

	"dsms_worker/internal/config"
	"dsms_worker/internal/ipc"
	"dsms_worker/pkg/models"
	appErr "dsms_worker/pkg/errors"

	"go.uber.org/zap"
)

// Manager 任务管理器（单任务）
type Manager struct {
	cfg    *config.Config
	ipc    *ipc.Client
	logger *zap.Logger

	mu sync.Mutex

	// 当前任务信息（服务端下发）
	current *models.TaskInfo

	// 运行态
	procPID     uint32
	groupPath   string
	state       models.TaskState
	startedAt   time.Time
	elapsedBase int64 // 已累计运行秒数（跨暂停）
	pausedAt    time.Time

	// 崩溃重启保护
	crashCount    int
	lastCrashAt   time.Time
	restartWindow time.Duration

	// 负载暂停中
	loadPaused bool

	// 任务完成回调（用于通知心跳上报 finished）
	onFinished func(*models.TaskInfo, models.TaskState)
}

// New 创建任务管理器
func New(cfg *config.Config, ipcClient *ipc.Client, logger *zap.Logger) *Manager {
	return &Manager{
		cfg:           cfg,
		ipc:           ipcClient,
		logger:        logger,
		state:         models.TaskIdle,
		restartWindow: 5 * time.Minute,
	}
}

// SetOnFinished 设置任务结束回调
func (m *Manager) SetOnFinished(fn func(*models.TaskInfo, models.TaskState)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onFinished = fn
}

// State 当前任务状态
func (m *Manager) State() models.TaskState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Current 当前任务
func (m *Manager) Current() *models.TaskInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current
}

// GroupPath 当前任务的 cgroup 组名（无运行任务时为空；供 monitor 扣除任务自身占用）
func (m *Manager) GroupPath() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.groupPath
}

// UpdateLimits F4.6：同任务参数变更时热更新资源限制（写 cgroup，不重启任务进程）
func (m *Manager) UpdateLimits(t *models.TaskInfo) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.current == nil || m.current.TaskID != t.TaskID {
		return appErr.New(appErr.TaskErrStart, "no matching task for limits update")
	}

	// 进程存活才下发 cgroup 更新；否则仅刷新任务信息（下次启动按新参数执行）
	if m.state == models.TaskRunning || m.state == models.TaskPaused {
		if err := m.ipc.UpdateLimits(ipc.UpdateLimitsParams{
			PID:       m.procPID,
			CPUMax:    float64(t.CPUMax),
			MemMax:    float64(t.MemMax),
			GroupPath: m.groupPath,
		}); err != nil {
			m.logger.Error("update limits failed", zap.String("task_id", t.TaskID), zap.Error(err))
			return err
		}
		m.logger.Info("task limits updated",
			zap.String("task_id", t.TaskID),
			zap.Uint32("pid", m.procPID),
			zap.Int("cpu_max", t.CPUMax),
			zap.Int("mem_max", t.MemMax))
	}
	m.current = t
	return nil
}

// Pid 任务进程 PID
func (m *Manager) Pid() uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.procPID
}

// ElapsedSec 已运行秒数（跨暂停累计）
func (m *Manager) ElapsedSec() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current == nil {
		return 0
	}
	base := m.elapsedBase
	if m.state == models.TaskRunning {
		base += int64(time.Since(m.startedAt).Seconds())
	}
	return base
}

// StartTask 启动服务端下发的任务（单任务约束：已有任务则拒绝）
func (m *Manager) StartTask(t *models.TaskInfo) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.state != models.TaskIdle && m.state != models.TaskFinished && m.state != models.TaskError {
		return appErr.New(appErr.TaskErrStart, fmt.Sprintf("busy with task %s (state=%s)", m.current.TaskID, m.state))
	}
	if t == nil || t.TaskID == "" {
		return appErr.New(appErr.TaskErrStart, "empty task")
	}

	// 启动子进程（受 cgroup 限制）
	params := ipc.SpawnTaskParams{
		ProcessName: t.ProcessName,
		Args:        t.Args,
		CPUMax:      float64(t.CPUMax),
		MemMax:      float64(t.MemMax), // 百分比（与 daemon mem_limit_bytes 对齐）
		TaskID:      t.TaskID,
	}
	if len(t.Env) > 0 {
		params.Env = make([]ipc.EnvPair, 0, len(t.Env))
		for k, v := range t.Env {
			params.Env = append(params.Env, ipc.EnvPair{K: k, V: v})
		}
	}
	result, err := m.ipc.SpawnTask(params)
	if err != nil {
		m.state = models.TaskError
		m.logger.Error("spawn task failed", zap.String("task_id", t.TaskID), zap.Error(err))
		return err
	}

	m.current = t
	m.procPID = result.PID
	m.groupPath = result.GroupPath
	m.state = models.TaskRunning
	m.startedAt = time.Now()
	m.elapsedBase = 0
	m.pausedAt = time.Time{}
	m.crashCount = 0
	m.loadPaused = false

	m.logger.Info("task started",
		zap.String("task_id", t.TaskID),
		zap.String("process", t.ProcessName),
		zap.Uint32("pid", result.PID),
		zap.String("group", result.GroupPath),
		zap.Int("cpu_max", t.CPUMax),
		zap.Int("mem_max", t.MemMax))

	// 任务时长校验：超时自动结束
	if t.Duration > 0 {
		go m.watchDuration(t.Duration)
	}
	return nil
}

// watchDuration 任务时长监控：到点优雅停止
func (m *Manager) watchDuration(durationSec int) {
	timer := time.NewTimer(time.Duration(durationSec) * time.Second)
	defer timer.Stop()
	<-timer.C
	m.StopTask(true)
}

// StopTask 停止任务（graceful: SIGTERM 等超时; force: 直接 SIGKILL）
func (m *Manager) StopTask(graceful bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.state != models.TaskRunning && m.state != models.TaskPaused {
		return nil
	}

	m.logger.Info("stopping task", zap.String("task_id", m.current.TaskID), zap.Uint32("pid", m.procPID), zap.Bool("graceful", graceful))

	// 先恢复再杀（暂停中 SIGTERM 不生效）
	if m.state == models.TaskPaused {
		_ = m.ipc.ResumeTask(m.procPID)
	}

	timeout := uint64(10)
	if !graceful {
		timeout = 0
	}
	_, err := m.ipc.KillTask(ipc.KillTaskParams{
		PID:          m.procPID,
		Graceful:     graceful,
		TimeoutSec:   timeout,
		DestroyGroup: true,
		GroupPath:    m.groupPath,
	})

	// 记入已完成
	m.finishLocked(models.TaskFinished)
	return err
}

// Pause 挂起任务（负载过高，恢复后重跑由上层决策）
func (m *Manager) Pause() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.state != models.TaskRunning {
		return nil
	}
	if err := m.ipc.PauseTask(m.procPID); err != nil {
		m.logger.Error("pause task failed", zap.Uint32("pid", m.procPID), zap.Error(err))
		return err
	}
	// 暂停时累计 elapsed
	m.elapsedBase += int64(time.Since(m.startedAt).Seconds())
	m.pausedAt = time.Now()
	m.state = models.TaskPaused
	m.loadPaused = true
	m.logger.Info("task paused", zap.String("task_id", m.current.TaskID), zap.Uint32("pid", m.procPID))
	return nil
}

// Resume 恢复任务
func (m *Manager) Resume() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.state != models.TaskPaused {
		return nil
	}
	if err := m.ipc.ResumeTask(m.procPID); err != nil {
		m.logger.Error("resume task failed", zap.Uint32("pid", m.procPID), zap.Error(err))
		return err
	}
	m.startedAt = time.Now()
	m.pausedAt = time.Time{}
	m.state = models.TaskRunning
	m.loadPaused = false
	m.logger.Info("task resumed", zap.String("task_id", m.current.TaskID), zap.Uint32("pid", m.procPID))
	return nil
}

// CheckAlive 检查任务进程存活；崩溃则尝试重启（带防雪崩）
func (m *Manager) CheckAlive() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.state != models.TaskRunning || m.current == nil {
		return nil
	}

	metrics, err := m.ipc.GetTaskMetrics(m.procPID)
	if err != nil {
		m.logger.Warn("get task metrics failed", zap.Uint32("pid", m.procPID), zap.Error(err))
		return err
	}
	if metrics.Alive {
		return nil
	}

	// 进程死了：崩溃处理
	m.logger.Warn("task process crashed", zap.String("task_id", m.current.TaskID), zap.Uint32("pid", m.procPID))

	// 防雪崩：窗口内重启次数限制
	now := time.Now()
	if !m.lastCrashAt.IsZero() && now.Sub(m.lastCrashAt) > m.restartWindow {
		m.crashCount = 0
	}
	m.crashCount++
	m.lastCrashAt = now

	if m.crashCount > 3 {
		m.logger.Error("task restart avalanche, giving up", zap.String("task_id", m.current.TaskID))
		m.finishLocked(models.TaskError)
		return appErr.New(appErr.TaskErrAvalanche, "task restart avalanche exceeded")
	}

	// 重启
	m.logger.Info("restarting crashed task", zap.String("task_id", m.current.TaskID), zap.Int("attempt", m.crashCount))
	params := ipc.SpawnTaskParams{
		ProcessName: m.current.ProcessName,
		Args:        m.current.Args,
		CPUMax:      float64(m.current.CPUMax),
		MemMax:      float64(m.current.MemMax),
		TaskID:      m.current.TaskID,
	}
	if len(m.current.Env) > 0 {
		params.Env = make([]ipc.EnvPair, 0, len(m.current.Env))
		for k, v := range m.current.Env {
			params.Env = append(params.Env, ipc.EnvPair{K: k, V: v})
		}
	}
	result, err := m.ipc.SpawnTask(params)
	if err != nil {
		m.finishLocked(models.TaskError)
		return err
	}
	m.procPID = result.PID
	m.groupPath = result.GroupPath
	m.startedAt = time.Now()
	m.state = models.TaskRunning
	m.logger.Info("task restarted", zap.String("task_id", m.current.TaskID), zap.Uint32("pid", result.PID))
	return nil
}

// finishLocked 结束当前任务并触发回调（调用方持有锁）
func (m *Manager) finishLocked(st models.TaskState) {
	if m.current == nil {
		return
	}
	if m.state == models.TaskRunning {
		m.elapsedBase += int64(time.Since(m.startedAt).Seconds())
	}
	t := m.current
	oldState := m.state
	m.state = st
	m.procPID = 0
	m.groupPath = ""
	m.current = nil
	m.loadPaused = false

	m.logger.Info("task finished",
		zap.String("task_id", t.TaskID),
		zap.String("from", string(oldState)),
		zap.String("to", string(st)))

	if m.onFinished != nil {
		fn := m.onFinished
		go fn(t, st)
	}
}
