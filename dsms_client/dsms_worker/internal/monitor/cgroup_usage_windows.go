//go:build windows

// Package monitor Windows 平台任务资源占用（通过 IPC get_task_metrics 替代 cgroup 读取）
package monitor

import (
	"sync"
	"time"
)

var (
	cgroupOnce sync.Once
	cgroupVer  string // "v1" / "v2" / "none" — Windows 上始终为 "none"
)

func detectCgroup() string {
	cgroupOnce.Do(func() {
		cgroupVer = "none"
	})
	return cgroupVer
}

// taskUsageTracker Windows 平台任务资源占用追踪器
// 通过 IPC get_task_metrics 获取，而非 cgroup 文件读取
type taskUsageTracker struct {
	group  string
	lastNS uint64
	lastAt time.Time
}

// usage 返回任务自身占用：cpuPct 相对整机总容量，memPct 相对物理内存
// Windows 上 cgroup 不可用，返回 0,0（由 monitor 层通过 IPC 获取）
func (t *taskUsageTracker) usage(group string, cores int, memTotalBytes uint64) (cpuPct, memPct float64) {
	// Windows 上不通过 cgroup 读取，由 monitor 通过 IPC get_task_metrics 获取任务指标
	// 这里返回 0，monitor 层会使用 IPC 获取的指标进行判断
	return 0, 0
}

func readUint(path string) (uint64, bool) {
	return 0, false
}

func statField(path, key string) (uint64, bool) {
	return 0, false
}