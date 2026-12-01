// Package monitor 系统指标采样 + 负载状态机（normal/overloaded/paused，防抖）
package monitor

import (
	"context"
	"sync"
	"time"

	"dsms_worker/internal/config"
	"dsms_worker/internal/ipc"
	"dsms_worker/pkg/models"

	"go.uber.org/zap"
)

// LoadState 负载状态
type LoadState struct {
	Status     models.LoadStatus
	Since      time.Time
	OverloadN  int // 连续超阈值计数
	RecoveryN  int // 连续恢复计数
}

// Monitor 系统监控器
type Monitor struct {
	cfg    *config.Config
	ipc    *ipc.Client
	logger *zap.Logger

	mu        sync.RWMutex
	last      models.SystemMetrics
	load      LoadState
	overloads int64 // 累计超阈值次数（统计用）

	// 滑动窗口（F6.1）：状态机按短期均值判断，防单次采样抖动
	// 窗口内是"外部负载"（整机 - 任务自身 cgroup 占用，F6.5）
	cpuWin []float64
	memWin []float64

	// 任务自身占用（F6.5）：组名回调 + CPU 增量基线
	taskGroupFn func() string
	cgTask      taskUsageTracker

	// 回调：状态变化通知（业务层据此暂停/恢复任务）
	onStateChange func(old, new models.LoadStatus)
}

// New 创建监控器
func New(cfg *config.Config, ipcClient *ipc.Client, logger *zap.Logger) *Monitor {
	return &Monitor{
		cfg:    cfg,
		ipc:    ipcClient,
		logger: logger,
		load: LoadState{
			Status: models.LoadNormal,
			Since:  time.Now(),
		},
	}
}

// SetStateChangeCallback 设置负载状态变化回调
func (m *Monitor) SetStateChangeCallback(fn func(old, new models.LoadStatus)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onStateChange = fn
}

// SetTaskGroupFn 注入"当前任务 cgroup 组名"查询回调（F6.5）
func (m *Monitor) SetTaskGroupFn(fn func() string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.taskGroupFn = fn
}

// Snapshot 当前指标与负载状态
func (m *Monitor) Snapshot() (models.SystemMetrics, models.LoadStatus) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.last, m.load.Status
}

// SampleOnce 采样一次并驱动状态机（供心跳协程调用）
func (m *Monitor) SampleOnce(ctx context.Context) {
	im, err := m.ipc.GetSystemMetrics()
	if err != nil {
		m.logger.Warn("sample system metrics failed", zap.Error(err))
		return
	}
	metrics := models.SystemMetrics{
		CPUUsage:   im.CPUUsage,
		MemUsage:   im.MemUsage,
		DiskUsage:  im.DiskUsage,
		CPUCores:   im.CPUCores,
		MemTotalMB: im.MemTotalMB,
	}

	// F6.5：读取任务自身 cgroup 占用（文件 IO 在锁外完成）
	group := ""
	m.mu.RLock()
	fn := m.taskGroupFn
	m.mu.RUnlock()
	if fn != nil {
		group = fn()
	}
	taskCPU, taskMem := m.cgTask.usage(group, int(metrics.CPUCores), metrics.MemTotalMB*1024*1024)

	m.evaluate(metrics, taskCPU, taskMem)
}

// Run 后台采样循环（按 sample_interval 间隔；配置热更新后自动调整）
func (m *Monitor) Run(ctx context.Context) {
	interval := m.sampleInterval()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.SampleOnce(ctx)
			// 采样间隔热更新：变化时重建 ticker
			if ni := m.sampleInterval(); ni != interval {
				interval = ni
				ticker.Reset(interval)
			}
		}
	}
}

// sampleInterval 当前采样间隔（非法值回退 15s）
func (m *Monitor) sampleInterval() time.Duration {
	d := time.Duration(m.cfg.Snapshot().Resource.SampleInterval) * time.Second
	if d <= 0 {
		d = 15 * time.Second
	}
	return d
}

// evaluate 评估负载并做状态迁移（防抖：滑动均值 + 连续次数确认）
// F6.5：判定使用"外部负载" = 整机均值 - 任务自身 cgroup 占用，任务自身负载不触发摘除
func (m *Monitor) evaluate(metrics models.SystemMetrics, taskCPU, taskMem float64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cfg := m.cfg.Snapshot()
	m.last = metrics // 上报心跳仍用整机真实指标

	extCPU, extMem := metrics.CPUUsage-taskCPU, metrics.MemUsage-taskMem
	if extCPU < 0 {
		extCPU = 0
	}
	if extMem < 0 {
		extMem = 0
	}

	// 短期滑动均值（F6.1）；avg_window<=1 时退化为瞬时值
	w := cfg.Resource.AvgWindow
	cpuAvg, memAvg := extCPU, extMem
	if w > 1 {
		m.cpuWin = appendWindow(m.cpuWin, extCPU, w)
		m.memWin = appendWindow(m.memWin, extMem, w)
		cpuAvg = avgOf(m.cpuWin)
		memAvg = avgOf(m.memWin)
	} else {
		m.cpuWin = m.cpuWin[:0]
		m.memWin = m.memWin[:0]
	}

	overloaded := cpuAvg >= cfg.Resource.CPUHigh ||
		memAvg >= cfg.Resource.MemHigh

	old := m.load.Status

	switch m.load.Status {
	case models.LoadNormal, models.LoadPaused:
		if overloaded {
			m.load.OverloadN++
			m.load.RecoveryN = 0
			if m.load.OverloadN >= cfg.Resource.OverloadConfirm {
				m.load.OverloadN = 0
				m.load.Status = models.LoadOverloaded
				m.load.Since = time.Now()
				m.overloads++
				m.notifyLocked(old, models.LoadOverloaded, cpuAvg, memAvg, taskCPU, taskMem)
			}
		} else {
			m.load.OverloadN = 0
			m.load.RecoveryN++
			// normal 状态下保持 normal
			if m.load.Status == models.LoadPaused && m.load.RecoveryN >= cfg.Resource.RecoveryConfirm {
				m.load.RecoveryN = 0
				m.load.Status = models.LoadNormal
				m.load.Since = time.Now()
				m.notifyLocked(old, models.LoadNormal, cpuAvg, memAvg, taskCPU, taskMem)
			}
		}
	case models.LoadOverloaded:
		// 恢复判定：cpu 低于 low 且 mem 低于 low（宽松阈值）
		recovered := cpuAvg < cfg.Resource.CPULow &&
			memAvg < cfg.Resource.MemLow
		if recovered {
			m.load.RecoveryN++
			m.load.OverloadN = 0
			if m.load.RecoveryN >= cfg.Resource.RecoveryConfirm {
				m.load.RecoveryN = 0
				m.load.Status = models.LoadPaused
				m.load.Since = time.Now()
				m.notifyLocked(old, models.LoadPaused, cpuAvg, memAvg, taskCPU, taskMem)
			}
		} else {
			m.load.RecoveryN = 0
			m.load.OverloadN++
		}
	}
}

// appendWindow 追加采样值并维持窗口大小
func appendWindow(win []float64, v float64, size int) []float64 {
	win = append(win, v)
	if len(win) > size {
		win = win[len(win)-size:]
	}
	return win
}

// avgOf 窗口均值（窗口为空返回 0，仅 evaluate 内部使用且非空）
func avgOf(win []float64) float64 {
	if len(win) == 0 {
		return 0
	}
	var sum float64
	for _, v := range win {
		sum += v
	}
	return sum / float64(len(win))
}

// notifyLocked 触发状态变化回调（调用方需持有锁）
// cpuAvg/memAvg 为"外部负载"均值；taskCPU/taskMem 为任务自身占用（F6.5）
func (m *Monitor) notifyLocked(old, new models.LoadStatus, cpuAvg, memAvg, taskCPU, taskMem float64) {
	m.logger.Info("load state changed",
		zap.String("old", string(old)),
		zap.String("new", string(new)),
		zap.Float64("cpu_ext", cpuAvg),
		zap.Float64("mem_ext", memAvg),
		zap.Float64("task_cpu", taskCPU),
		zap.Float64("task_mem", taskMem),
		zap.Int("window", len(m.cpuWin)))
	if m.onStateChange != nil {
		fn := m.onStateChange
		go fn(old, new)
	}
}

// Overloads 累计超阈值次数
func (m *Monitor) Overloads() int64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.overloads
}

// LastMetrics 最近一次指标
func (m *Monitor) LastMetrics() models.SystemMetrics {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.last
}
