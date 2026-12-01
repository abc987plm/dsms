//go:build windows

// Package pidfile Windows 平台进程存活检测（OpenProcess）
package pidfile

import (
	"golang.org/x/sys/windows"
)

// STILL_ACTIVE golang.org/x/sys/windows 未导出该常量，此处取 Win32 定义 0x103
const STILL_ACTIVE uint32 = 259

// platformIsProcessAlive 检测进程是否存活（OpenProcess + GetExitCodeProcess）
func platformIsProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	err = windows.GetExitCodeProcess(h, &code)
	return err == nil && code == STILL_ACTIVE
}