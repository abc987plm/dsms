// Package heartbeat 心跳上报：POST /client/status，处理服务端 config_update 下发
package heartbeat

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"dsms_worker/internal/auth"
	"dsms_worker/internal/client"
	"dsms_worker/internal/config"
	"dsms_worker/internal/ipc"
	"dsms_worker/internal/monitor"
	"dsms_worker/internal/task"
	"dsms_worker/pkg/models"
	appErr "dsms_worker/pkg/errors"

	"go.uber.org/zap"
)

// Reporter 心跳上报器
type Reporter struct {
	cfg     *config.Config
	http    *client.HttpClient
	ipc     *ipc.Client
	auth    *auth.Manager
	monitor *monitor.Monitor
	tasks   *task.Manager
	logger  *zap.Logger

	online      atomic.Bool
	lastSentAt  atomic.Int64
	configCh    chan *models.ConfigUpdate // 服务端下发的配置更新
}

// New 创建心跳上报器
func New(cfg *config.Config, hc *client.HttpClient, ipcClient *ipc.Client,
	authMgr *auth.Manager, mon *monitor.Monitor, tm *task.Manager, logger *zap.Logger) *Reporter {
	return &Reporter{
		cfg:      cfg,
		http:     hc,
		ipc:      ipcClient,
		auth:     authMgr,
		monitor:  mon,
		tasks:    tm,
		logger:   logger,
		configCh: make(chan *models.ConfigUpdate, 8),
	}
}

// ConfigUpdates 服务端配置更新通道（上层监听并应用）
func (r *Reporter) ConfigUpdates() <-chan *models.ConfigUpdate {
	return r.configCh
}

// SetOnline 设置在线状态
func (r *Reporter) SetOnline(v bool) {
	r.online.Store(v)
}

// ReportOnce 上报一次心跳
func (r *Reporter) ReportOnce(ctx context.Context) error {
	// 未注册则跳过（由认证协程处理）
	if r.auth.State() != auth.StateRegistered {
		return nil
	}

	metrics, loadStatus := r.monitor.Snapshot()

	// 扩展指标（uptime/load/进程数）
	uptime := getUptime()
	load1, load5, load15 := getLoadAvg()
	procCount := getProcCount()
	netRx, netTx := getNetBytes()

	// 任务信息
	cur := r.tasks.Current()
	var currentTask *models.CurrentTask
	if cur != nil {
		pid := int(r.tasks.Pid())
		metrics, err := r.ipc.GetTaskMetrics(r.tasks.Pid())
		if err != nil {
			r.logger.Debug("get current task metrics failed", zap.Error(err))
		}
		var cpu, mem float64
		if err == nil && metrics != nil {
			cpu = metrics.CPUUsage
			mem = metrics.MemUsageMB
		}
		currentTask = &models.CurrentTask{
			TaskID:      cur.TaskID,
			TaskName:    cur.TaskName,
			ProcessName: cur.ProcessName,
			ElapsedSec:  r.tasks.ElapsedSec(),
			State:       string(r.tasks.State()),
			CPUUsage:    cpu,
			MemUsage:    mem,
			PID:         pid,
		}
	}

	report := models.StatusReport{
		Online:        r.online.Load(),
		CPUUsage:      metrics.CPUUsage,
		MemUsage:      metrics.MemUsage,
		DiskUsage:     metrics.DiskUsage,
		LoadStatus:    string(loadStatus),
		CurrentTask:   currentTask,
		ClientVersion: r.cfg.Client.ClientVersion,
		Timestamp:     time.Now().Unix(),
		UptimeSeconds: uptime,
		NetRxBytes:    netRx,
		NetTxBytes:    netTx,
		Load1m:        load1,
		Load5m:        load5,
		Load15m:       load15,
		ProcessCount:  procCount,
	}

	resp, err := r.http.Post("/client/status", report)
	if err != nil {
		// 吊销处理
		if r.auth.HandleRevoked(err) {
			return nil
		}
		return err
	}
	if resp.StatusCode != http.StatusOK {
		client.DecodeJSON(resp, nil)
		if r.auth.HandleRevoked(appErr.New(resp.StatusCode, "status http error")) {
			return nil
		}
		return appErr.New(appErr.HTTPErrForbidden, fmt.Sprintf("status http %d", resp.StatusCode))
	}

	var result models.StatusResult
	if err := client.DecodeEnvelope(resp, &result); err != nil {
		return err
	}
	if result.ConfigUpdate != nil {
		r.logger.Info("server config update received")
		select {
		case r.configCh <- result.ConfigUpdate:
		default:
			r.logger.Warn("config update channel full, dropped")
		}
	}
	r.lastSentAt.Store(time.Now().Unix())
	return nil
}

// Run 心跳循环：按 heartbeat_interval 周期上报
func (r *Reporter) Run(ctx context.Context) {
	interval := time.Duration(r.cfg.Snapshot().Client.HeartbeatInterval) * time.Second
	if interval <= 0 {
		interval = 60 * time.Second
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	// 立即上报一次
	r.ReportOnce(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := r.ReportOnce(ctx); err != nil {
				r.logger.Warn("heartbeat report failed", zap.Error(err))
			}
		}
	}
}
