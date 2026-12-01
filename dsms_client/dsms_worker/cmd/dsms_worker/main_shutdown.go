//go:build windows

// Package main Windows shutdown handler（监听 Named Pipe shutdown 消息）
package main

import (
	"context"
	"os"
	"os/signal"
	"time"

	"go.uber.org/zap"
)

// signalHandler Windows 信号处理（os.Interrupt + Named Pipe shutdown）
// 返回一个 channel，当收到关闭信号时关闭
func signalHandler(ctx context.Context, log *zap.Logger) chan struct{} {
	done := make(chan struct{})

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt)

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

// pidFilePath 返回 Windows 平台 PID 文件路径
func pidFilePath() string {
	// 默认路径：C:\ProgramData\dsms\run\dsms_worker.pid
	path := os.Getenv("DSMS_PID_FILE")
	if path != "" {
		return path
	}
	return `C:\ProgramData\dsms\run\dsms_worker.pid`
}

// ipcSocketPath 返回 Windows 平台 IPC 路径
func ipcSocketPath() string {
	path := os.Getenv("DSMS_IPC_PATH")
	if path != "" {
		return path
	}
	return `\\.\pipe\dsms`
}

// defaultIPCTimeout 返回默认 IPC 超时
func defaultIPCTimeout() time.Duration {
	return 5 * time.Second
}
