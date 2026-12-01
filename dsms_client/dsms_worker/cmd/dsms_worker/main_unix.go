//go:build linux

// Package main Linux signal handler（SIGTERM/SIGINT/SIGQUIT）
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"
)

// signalHandler Linux 信号处理
func signalHandler(ctx context.Context, log *zap.Logger) chan struct{} {
	done := make(chan struct{})

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT, syscall.SIGQUIT)

	go func() {
		select {
		case sig := <-sigCh:
			log.Info("shutdown signal received", zap.String("signal", sig.String()))
		case <-ctx.Done():
			log.Info("shutdown via context")
		}
		close(done)
	}()

	return done
}

// pidFilePath 返回 Linux 平台 PID 文件路径
func pidFilePath() string {
	path := os.Getenv("DSMS_PID_FILE")
	if path != "" {
		return path
	}
	return "/opt/dsms/run/dsms_worker.pid"
}

// ipcSocketPath 返回 Linux 平台 IPC 路径
func ipcSocketPath() string {
	path := os.Getenv("DSMS_IPC_PATH")
	if path != "" {
		return path
	}
	return "/opt/dsms/run/dsms.sock"
}

// defaultIPCTimeout 返回默认 IPC 超时
func defaultIPCTimeout() time.Duration {
	return 5 * time.Second
}
