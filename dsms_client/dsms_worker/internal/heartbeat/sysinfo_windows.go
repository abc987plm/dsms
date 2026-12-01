//go:build windows

// Package heartbeat Windows 系统信息采集（Win32 API）
package heartbeat

import (
	"golang.org/x/sys/windows"
)

// GetTickCount64 未被 golang.org/x/sys/windows 封装，走 lazy DLL 调用
var (
	modkernel32        = windows.NewLazySystemDLL("kernel32.dll")
	procGetTickCount64 = modkernel32.NewProc("GetTickCount64")
)

// getUptime 系统运行秒数（GetTickCount64）
func getUptime() int64 {
	ms, _, _ := procGetTickCount64.Call()
	return int64(ms / 1000)
}

// getLoadAvg Windows 无 loadavg，返回 0；准确 CPU 使用率由守护进程侧 metric 采集提供
func getLoadAvg() (float64, float64, float64) {
	return 0, 0, 0
}

// getProcCount Windows 进程数（通过 EnumProcesses）
func getProcCount() int {
	// 使用 EnumProcesses 获取进程列表
	var pids [4096]uint32
	var cbNeeded uint32
	if err := windows.EnumProcesses(pids[:], &cbNeeded); err != nil {
		return 0
	}
	return int(cbNeeded / 4) // 每个 PID 占 4 字节
}

// getNetBytes 网络累计收发字节
// Windows 通过 GetIfTable/GetIfTable2 获取，这里简化处理
func getNetBytes() (rx int64, tx int64) {
	// 简化实现：Windows 上网络统计较复杂，返回 0
	// 详细实现可使用 GetIfTable2
	return 0, 0
}