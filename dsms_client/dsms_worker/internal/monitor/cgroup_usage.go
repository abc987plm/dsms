//go:build linux

// 任务自身资源占用读取（cgroup v1/v2）：
// F6.5 —— 区分"任务自身占用"与"外部业务占用"，任务自身导致的负载上升不触发节点摘除。
package monitor

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	cgroupOnce sync.Once
	cgroupVer  string // "v1" / "v2" / "none"
)

func detectCgroup() string {
	cgroupOnce.Do(func() {
		if _, err := os.Stat("/sys/fs/cgroup/cgroup.controllers"); err == nil {
			cgroupVer = "v2"
			return
		}
		if _, err := os.Stat("/sys/fs/cgroup/memory"); err == nil {
			cgroupVer = "v1"
			return
		}
		cgroupVer = "none"
	})
	return cgroupVer
}

// v1 cpu 子系统挂载名可能是 cpu 或 cpu,cpuacct
func cpuBase() string {
	for _, c := range []string{"cpu,cpuacct", "cpu"} {
		if _, err := os.Stat("/sys/fs/cgroup/" + c); err == nil {
			return "/sys/fs/cgroup/" + c
		}
	}
	return ""
}

func readUint(path string) (uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// statField 从 memory.stat/cpu.stat 中取字段值
func statField(path, key string) (uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		parts := strings.Fields(line)
		if len(parts) == 2 && parts[0] == key {
			v, err := strconv.ParseUint(parts[1], 10, 64)
			if err != nil {
				return 0, false
			}
			return v, true
		}
	}
	return 0, false
}

// taskUsageTracker CPU 累计量基线（cpuacct.usage / cpu.stat usage 均为累计值，需两次采样取增量）
type taskUsageTracker struct {
	group  string
	lastNS uint64
	lastAt time.Time
}

// usage 返回任务自身占用：cpuPct 相对整机总容量（0-100*cores），memPct 相对物理内存（0-100）
// group 为空 / 组已销毁 → 返回 0,0；CPU 首次采样只记基线
func (t *taskUsageTracker) usage(group string, cores int, memTotalBytes uint64) (cpuPct, memPct float64) {
	if group == "" || cores <= 0 || memTotalBytes == 0 || detectCgroup() == "none" {
		t.group = ""
		return 0, 0
	}

	// ---- CPU 累计量（ns）----
	var usageNS uint64
	var ok bool
	switch detectCgroup() {
	case "v1":
		base := cpuBase()
		if base == "" {
			return 0, 0
		}
		usageNS, ok = readUint(base + "/dsms/" + group + "/cpuacct.usage")
	case "v2":
		// usage_usec → ns
		if u, k := statField("/sys/fs/cgroup/dsms/"+group+"/cpu.stat", "usage_usec"); k {
			usageNS, ok = u*1000, true
		}
	}

	// ---- 内存（扣除 page cache，接近真实占用）----
	var memBytes uint64
	switch detectCgroup() {
	case "v1":
		dir := "/sys/fs/cgroup/memory/dsms/" + group
		if u, k := readUint(dir + "/memory.usage_in_bytes"); k {
			if inact, k2 := statField(dir+"/memory.stat", "total_inactive_file"); k2 && inact < u {
				memBytes = u - inact
			} else {
				memBytes = u
			}
		}
	case "v2":
		dir := "/sys/fs/cgroup/dsms/" + group
		if u, k := readUint(dir + "/memory.current"); k {
			if inact, k2 := statField(dir+"/memory.stat", "inactive_file"); k2 && inact < u {
				memBytes = u - inact
			} else {
				memBytes = u
			}
		}
	}
	if memBytes > 0 {
		memPct = float64(memBytes) / float64(memTotalBytes) * 100
	}

	// ---- CPU% 增量（换组/首次采样时重置基线）----
	if !ok {
		t.group = ""
		return 0, memPct
	}
	now := time.Now()
	if t.group != group || t.lastAt.IsZero() {
		t.group, t.lastNS, t.lastAt = group, usageNS, now
		return 0, memPct
	}
	elapsed := now.Sub(t.lastAt).Nanoseconds()
	delta := int64(usageNS) - int64(t.lastNS)
	t.group, t.lastNS, t.lastAt = group, usageNS, now
	if elapsed <= 0 || delta <= 0 {
		return 0, memPct
	}
	cpuPct = (float64(delta) / float64(elapsed)) / float64(cores) * 100
	return cpuPct, memPct
}
