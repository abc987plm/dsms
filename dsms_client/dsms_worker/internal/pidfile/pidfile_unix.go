//go:build linux

// Package pidfile Linux 平台进程存活检测（syscall.Kill(pid, 0)）
package pidfile

import (
	"syscall"
)

// platformIsProcessAlive 检测进程是否存活（kill(pid, 0)）
func platformIsProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}