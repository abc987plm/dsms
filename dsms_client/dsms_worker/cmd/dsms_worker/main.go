// Package main dsms_worker 入口：装配配置/日志/IPC/认证/监控/心跳/任务
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"dsms_worker/internal/auth"
	"dsms_worker/internal/client"
	"dsms_worker/internal/config"
	"dsms_worker/internal/heartbeat"
	"dsms_worker/internal/ipc"
	"dsms_worker/internal/logger"
	"dsms_worker/internal/monitor"
	"dsms_worker/internal/pidfile"
	"dsms_worker/internal/poller"
	"dsms_worker/internal/task"
	"dsms_worker/pkg/models"

	"go.uber.org/zap"
)

const (
	workerVer = "1.1.0"
)

func main() {
	configPath := flag.String("config", "", "配置文件路径")
	version := flag.Bool("version", false, "打印版本")
	flag.Parse()

	if *version {
		fmt.Printf("dsms_worker %s\n", workerVer)
		return
	}

	// 加载配置
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[WARN] %v\n", err)
	}

	// 初始化日志
	log, cleanup, err := logger.Init(&cfg.Log)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[FATAL] init logger: %v\n", err)
		os.Exit(1)
	}
	defer cleanup()
	defer log.Sync()

	// 注册敏感值脱敏
	logger.RegisterSecrets(cfg.ServerID(), cfg.RegisterID())
	log.Info("dsms_worker starting", zap.String("version", workerVer))

	// PID 文件（单实例）
	pfPath := pidFilePath()
	writePidFile(pfPath, log)

	// 信号上下文
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// PID 文件保活
	go pidfileTouchLoop(ctx, pfPath, log)

	// IPC 客户端
	ipcPath := ipcSocketPath()
	ipcTimeout := defaultIPCTimeout()
	ipcClient := ipc.New(ipcPath, ipcTimeout, log)

	// HTTP 客户端
	httpClient, err := client.NewHttpClient(cfg, log)
	if err != nil {
		log.Fatal("init http client", zap.Error(err))
	}

	// 认证管理器
	authMgr := auth.New(cfg, httpClient, log)
	authMgr.SetHostInfoCollector(func() (*models.HostInfo, error) {
		hi, err := ipcClient.CollectHostInfo()
		if err != nil {
			return nil, err
		}
		return &models.HostInfo{
			Hostname:    hi.Hostname,
			OS:          hi.OS,
			Arch:        hi.Arch,
			IP:          hi.IP,
			MAC:         hi.MAC,
			CPUCores:    hi.CPUCores,
			MemTotalMB:  hi.MemTotalMB,
			DiskTotalGB: hi.DiskTotal,
		}, nil
	})

	// 监控器
	mon := monitor.New(cfg, ipcClient, log)

	// 任务管理器
	taskMgr := task.New(cfg, ipcClient, log)

	// F6.5：monitor 通过任务组名读取 cgroup，判定时扣除任务自身占用
	mon.SetTaskGroupFn(taskMgr.GroupPath)

	// 心跳
	hb := heartbeat.New(cfg, httpClient, ipcClient, authMgr, mon, taskMgr, log)

	// 任务轮询
	pl := poller.New(cfg, httpClient, authMgr, mon, taskMgr, log)

	// 负载状态联动
	mon.SetStateChangeCallback(func(old, new models.LoadStatus) {
		switch new {
		case models.LoadOverloaded:
			_ = taskMgr.StopTask(true)
		case models.LoadPaused:
			pl.TriggerPoll()
		}
	})

	// 认证完成回调
	authDone := make(chan struct{})

	// 任务结束回调
	taskMgr.SetOnFinished(func(t *models.TaskInfo, st models.TaskState) {
		log.Info("task lifecycle end", zap.String("task_id", t.TaskID), zap.String("state", string(st)))
	})

	// 服务端 config_update 热更新
	go func() {
		for cu := range hb.ConfigUpdates() {
			if err := cfg.ApplyConfigUpdate(cu); err != nil {
				log.Warn("apply config update failed", zap.Error(err))
			} else {
				log.Debug("config update applied", zap.Any("update", cu))
			}
		}
	}()

	// 主协程：认证
	go func() {
		for {
			log.Info("starting auth flow")
			if err := authMgr.RegisterLoop(ctx); err != nil {
				log.Error("auth flow failed, will retry", zap.Error(err))
				select {
				case <-ctx.Done():
					close(authDone)
					return
				case <-time.After(30 * time.Second):
					continue
				}
			}
			break
		}
		close(authDone)
		log.Info("auth ok, starting worker loops")
	}()

	<-authDone

	// 启动各循环
	hb.SetOnline(true)
	go mon.Run(ctx)
	go hb.Run(ctx)
	go pl.Run(ctx)
	go taskAliveLoop(ctx, taskMgr, log)

	// F2.5：吊销监测
	go reauthLoop(ctx, authMgr, taskMgr, log)

	// 信号处理（平台差异）
	done := signalHandler(ctx, log)
	<-done

	hb.SetOnline(false)
	cancel()

	// 优雅停止任务
	_ = taskMgr.StopTask(true)

	// 清理 PID
	_ = pidfile.Remove(pfPath)
	log.Info("dsms_worker stopped")
}

// writePidFile 写 PID 文件（单实例互斥）
func writePidFile(path string, log *zap.Logger) {
	if pidfile.Exists(path) {
		pid, _ := pidfile.Read(path)
		if pidfile.IsAlive(pid) {
			log.Fatal("another dsms_worker instance running", zap.Int("pid", pid))
		}
		log.Warn("stale pid file, overwriting", zap.Int("pid", pid))
	}
	if err := pidfile.Write(path, os.Getpid()); err != nil {
		log.Fatal("write pid file", zap.Error(err))
	}
}

// taskAliveLoop 周期性检查任务进程存活
func taskAliveLoop(ctx context.Context, tm *task.Manager, log *zap.Logger) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := tm.CheckAlive(); err != nil {
				log.Warn("task alive check", zap.Error(err))
			}
		}
	}
}

// reauthLoop F2.5：认证态失效监测
func reauthLoop(ctx context.Context, am *auth.Manager, tm *task.Manager, log *zap.Logger) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if am.State() == auth.StateRegistered {
				continue
			}
			log.Warn("auth invalid (revoked or rejected), stop task and re-register")
			if err := tm.StopTask(true); err != nil {
				log.Error("stop task on auth invalid failed", zap.Error(err))
			}
			if err := am.RegisterLoop(ctx); err != nil {
				if ctx.Err() != nil {
					return
				}
				log.Error("re-register failed, will retry", zap.Error(err))
			}
		}
	}
}

// pidfileTouchLoop 周期性 touch PID 文件
func pidfileTouchLoop(ctx context.Context, path string, log *zap.Logger) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := pidfile.Touch(path); err != nil {
				log.Debug("touch pid file failed", zap.Error(err))
			}
		}
	}
}
