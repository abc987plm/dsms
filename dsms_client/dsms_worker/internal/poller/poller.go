// Package poller 任务拉取：GET /client/task，启动/协调任务生命周期
package poller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"dsms_worker/internal/auth"
	"dsms_worker/internal/client"
	"dsms_worker/internal/config"
	"dsms_worker/internal/monitor"
	"dsms_worker/internal/task"
	"dsms_worker/pkg/models"

	"go.uber.org/zap"
)

// Poller 任务轮询器
type Poller struct {
	cfg           *config.Config
	http          *client.HttpClient
	auth          *auth.Manager
	mon           *monitor.Monitor
	tasks         *task.Manager
	logger        *zap.Logger
	triggerCh     chan struct{}
	lastPackage   *models.ClientPackageInfo // 当前任务的包信息（用于结束后清理）
}

// New 创建任务轮询器
func New(cfg *config.Config, hc *client.HttpClient, authMgr *auth.Manager, mon *monitor.Monitor, tm *task.Manager, logger *zap.Logger) *Poller {
	return &Poller{
		cfg:       cfg,
		http:      hc,
		auth:      authMgr,
		mon:       mon,
		tasks:     tm,
		logger:    logger,
		triggerCh: make(chan struct{}, 1),
	}
}

// TriggerPoll 信号通知轮询器立即拉取一次任务（非阻塞，缓冲 1，重复触发自动去重）
func (p *Poller) TriggerPoll() {
	select {
	case p.triggerCh <- struct{}{}:
	default:
	}
}

// Run 轮询循环：按 check_time 周期拉取任务并处理
func (p *Poller) Run(ctx context.Context) {
	interval := time.Duration(p.cfg.Snapshot().Client.CheckTime) * time.Second
	if interval <= 0 {
		interval = 30 * time.Second
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := p.PollOnce(ctx); err != nil {
				p.logger.Warn("poll task failed", zap.Error(err))
			}
		case <-p.triggerCh:
			if err := p.PollOnce(ctx); err != nil {
				p.logger.Warn("poll task failed", zap.Error(err))
			}
		}
	}
}

// stopIfRunning 服务端不再下发任务时彻底停止当前任务（kill + 释放 cgroup + 清理二进制包）
func (p *Poller) stopIfRunning(reason string) {
	if cur := p.tasks.Current(); cur != nil {
		p.logger.Info("stopping current task", zap.String("task_id", cur.TaskID), zap.String("reason", reason))
		_ = p.tasks.StopTask(true)
	}
	// 清理当前任务的二进制包（F3.5 时间结束后清理）
	client.RemovePackage(p.cfg.Snapshot().Client.TasksDir, p.lastPackage, p.logger)
	p.lastPackage = nil
}

// PollOnce 拉取一次任务
func (p *Poller) PollOnce(ctx context.Context) error {
	// 未注册跳过
	if p.auth.State() != auth.StateRegistered {
		return nil
	}

	resp, err := p.http.Get(p.cfg.Snapshot().Client.TaskURL, nil)
	if err != nil {
		if p.auth.HandleRevoked(err) {
			return nil
		}
		return err
	}
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		p.stopIfRunning("no task from server (unbound/deleted)")
		return nil // 无任务
	}
	if resp.StatusCode != http.StatusOK {
		client.DecodeJSON(resp, nil)
		return fmt.Errorf("task http error: status %d", resp.StatusCode)
	}

	var t models.TaskInfo
	if err := client.DecodeEnvelope(resp, &t); err != nil {
		return err
	}

	// 空任务
	if t.IsEmpty() {
		p.stopIfRunning("empty task from server")
		return nil
	}

	cur := p.tasks.Current()
	if cur != nil && cur.TaskID == t.TaskID {
		// F4.6：同任务资源参数变更 → 热更新 cgroup 限制（不重启任务进程）
		if cur.CPUMax != t.CPUMax || cur.MemMax != t.MemMax {
			if err := p.tasks.UpdateLimits(&t); err != nil {
				p.logger.Warn("hot update limits failed", zap.String("task_id", t.TaskID), zap.Error(err))
			}
		}
		return nil // 已在运行同一任务
	}

	// F6.4：过载节点摘除任务池——过载期间不启动新任务，
	// 待均值回落触发恢复（overloaded→paused）后由状态机 TriggerPoll 重新拉取
	if _, st := p.mon.Snapshot(); st == models.LoadOverloaded {
		p.stopIfRunning("load overloaded, skip task start")
		p.logger.Debug("load overloaded, skip task start", zap.String("task_id", t.TaskID))
		return nil
	}

	// 服务端下发新任务：若当前有任务先停掉，并清理旧二进制包
	if cur != nil {
		p.logger.Info("server issued new task, stopping old", zap.String("old", cur.TaskID), zap.String("new", t.TaskID))
		_ = p.tasks.StopTask(true)
		// 清理旧任务的二进制包
		client.RemovePackage(p.cfg.Snapshot().Client.TasksDir, p.lastPackage, p.logger)
		p.lastPackage = nil
	}

	// F3.5: 下载任务二进制包（如有）
	if t.Package != nil && t.Package.DownloadURL != "" {
		execPath, err := p.http.DownloadPackage(p.cfg.Snapshot().Client.TasksDir, t.Package, p.logger)
		if err != nil {
			return fmt.Errorf("download package for task %s: %w", t.TaskID, err)
		}
		// 使用绝对路径作为进程名，daemon resolve_exec_path 直接找到
		t.ProcessName = execPath
		p.lastPackage = t.Package
	}

	p.logger.Info("received task from server", zap.String("task_id", t.TaskID), zap.String("process", t.ProcessName))
	return p.tasks.StartTask(&t)
}

// 便于调试/测试的 JSON 解析
func unmarshalTask(data []byte) (*models.TaskInfo, error) {
	var t models.TaskInfo
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, err
	}
	return &t, nil
}
