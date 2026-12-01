package service

import (
	"context"
	"testing"
	"time"

	"dsms-server/internal/model"
	appErr "dsms-server/internal/pkg/errors"
)

// ========== 功能1：任务运行时间段 ==========

func TestParseHHMM(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"00:00", 0}, {"08:00", 480}, {"15:59", 959}, {"23:59", 1439},
		{"24:00", -1}, {"12:60", -1}, {"8:00", -1}, {"0800", -1}, {"", -1}, {"ab:cd", -1},
	}
	for _, c := range cases {
		if got := parseHHMM(c.in); got != c.want {
			t.Errorf("parseHHMM(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestValidateRunWindow(t *testing.T) {
	if err := validateRunWindow("", ""); err != nil {
		t.Errorf("empty window should pass: %v", err)
	}
	if err := validateRunWindow("08:00", "15:00"); err != nil {
		t.Errorf("valid window should pass: %v", err)
	}
	if err := validateRunWindow("22:00", "06:00"); err != nil {
		t.Errorf("cross-midnight window should pass: %v", err)
	}
	if err := validateRunWindow("08:00", ""); err == nil {
		t.Error("half-filled window should fail")
	}
	if err := validateRunWindow("", "15:00"); err == nil {
		t.Error("half-filled window should fail")
	}
	if err := validateRunWindow("8:00", "15:00"); err == nil {
		t.Error("bad format should fail")
	}
}

func TestInRunWindow(t *testing.T) {
	at := func(h, m int) time.Time {
		// 构造 Asia/Shanghai 本地时间
		return time.Date(2026, 9, 15, h, m, 0, 0, cst)
	}
	cases := []struct {
		name        string
		start, end  string
		h, m        int
		want        bool
	}{
		{"empty=all day", "", "", 3, 0, true},
		{"equal=all day", "08:00", "08:00", 3, 0, true},
		{"in window", "08:00", "15:00", 8, 0, true},
		{"in window mid", "08:00", "15:00", 11, 30, true},
		{"before window", "08:00", "15:00", 7, 59, false},
		{"at end exclusive", "08:00", "15:00", 15, 0, false},
		{"cross midnight in late", "22:00", "06:00", 23, 0, true},
		{"cross midnight in early", "22:00", "06:00", 2, 0, true},
		{"cross midnight out", "22:00", "06:00", 12, 0, false},
	}
	for _, c := range cases {
		if got := inRunWindow(at(c.h, c.m), c.start, c.end); got != c.want {
			t.Errorf("%s: inRunWindow(%02d:%02d, %q, %q) = %v, want %v",
				c.name, c.h, c.m, c.start, c.end, got, c.want)
		}
	}
	// UTC 时间也应按 Asia/Shanghai 解释
	utc8 := time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC) // UTC 00:00 = CST 08:00
	if !inRunWindow(utc8, "08:00", "15:00") {
		t.Error("UTC 00:00 (= CST 08:00) should be in window 08:00~15:00")
	}
}

// CreateTask 携带时间段 → 落库；非法格式 → INVALID_PARAMS
func TestCreateTask_RunWindow(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()

	task, err := env.taskSvc.CreateTask(ctx, &CreateTaskRequest{
		TaskName: "task-win", ProcessName: "proc-win",
		CPUMin: 0, CPUMax: 100, MemMin: 0, MemMax: 100, Duration: 60,
		RunStart: "08:00", RunEnd: "15:00",
	}, 1)
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if task.RunStart == nil || *task.RunStart != "08:00" || task.RunEnd == nil || *task.RunEnd != "15:00" {
		t.Errorf("run window not persisted: %+v", task)
	}

	_, err = env.taskSvc.CreateTask(ctx, &CreateTaskRequest{
		TaskName: "task-bad", ProcessName: "proc",
		CPUMin: 0, CPUMax: 100, MemMin: 0, MemMax: 100, Duration: 60,
		RunStart: "8:00", RunEnd: "15:00",
	}, 1)
	assertAppErrCode(t, err, appErr.CodeInvalidParams)

	_, err = env.taskSvc.CreateTask(ctx, &CreateTaskRequest{
		TaskName: "task-half", ProcessName: "proc",
		CPUMin: 0, CPUMax: 100, MemMin: 0, MemMax: 100, Duration: 60,
		RunStart: "08:00",
	}, 1)
	assertAppErrCode(t, err, appErr.CodeInvalidParams)
}

// UpdateTask 更新/清空时间段
func TestUpdateTask_RunWindow(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()
	env.seedTask(t, "task-wu", 1)

	start, end := "09:30", "18:00"
	if _, err := env.taskSvc.UpdateTask(ctx, "task-wu", &UpdateTaskRequest{
		RunStart: &start, RunEnd: &end,
	}, 1, allScope); err != nil {
		t.Fatalf("UpdateTask failed: %v", err)
	}
	var got model.Task
	if err := env.db.Where("task_id = ?", "task-wu").First(&got).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if got.RunStart == nil || *got.RunStart != "09:30" || got.RunEnd == nil || *got.RunEnd != "18:00" {
		t.Errorf("run window not updated: %v %v", got.RunStart, got.RunEnd)
	}

	// 清空（两字段同时置空）
	empty1, empty2 := "", ""
	if _, err := env.taskSvc.UpdateTask(ctx, "task-wu", &UpdateTaskRequest{
		RunStart: &empty1, RunEnd: &empty2,
	}, 1, allScope); err != nil {
		t.Fatalf("UpdateTask clear failed: %v", err)
	}
	if err := env.db.Where("task_id = ?", "task-wu").First(&got).Error; err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if got.RunStart != nil || got.RunEnd != nil {
		t.Errorf("run window should be cleared, got %v %v", got.RunStart, got.RunEnd)
	}

	// 只更新一端而另一端沿用旧值：旧值已空 → 半填拒绝
	only := "10:00"
	_, err := env.taskSvc.UpdateTask(ctx, "task-wu", &UpdateTaskRequest{RunStart: &only}, 1, allScope)
	assertAppErrCode(t, err, appErr.CodeInvalidParams)
}

// GetClientTask：窗口外返回空任务（不清 Redis 标记），窗口内/全天返回任务
func TestGetClientTask_RunWindowFilter(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()

	// 构造必然不覆盖当前时刻的窗口：[当前小时+2, 当前小时+3)
	now := time.Now().In(cst)
	startH, endH := (now.Hour()+2)%24, (now.Hour()+3)%24
	outStart, outEnd := hhmm(startH), hhmm(endH)

	env.seedTask(t, "task-rw", 1)
	env.seedServer(t, "srv-rw")
	env.seedBinding(t, "task-rw", "srv-rw", 0)
	if err := env.db.Model(&model.Task{}).Where("task_id = ?", "task-rw").
		Updates(map[string]interface{}{"run_start": outStart, "run_end": outEnd}).Error; err != nil {
		t.Fatalf("set run window failed: %v", err)
	}
	if err := env.cache.SetServerTask(ctx, "srv-rw", "task-rw"); err != nil {
		t.Fatalf("set redis mark failed: %v", err)
	}

	resp, err := env.clientSvc.GetClientTask(ctx, "srv-rw")
	if err != nil {
		t.Fatalf("GetClientTask failed: %v", err)
	}
	if resp.Status || resp.TaskID != "" {
		t.Errorf("outside run window must return empty task, got %+v", resp)
	}
	if got := env.redisTaskMark("srv-rw"); got != "task-rw" {
		t.Errorf("outside window must NOT clear redis mark, got %q", got)
	}

	// 改为全天（清空窗口）→ 返回任务
	if err := env.db.Model(&model.Task{}).Where("task_id = ?", "task-rw").
		Updates(map[string]interface{}{"run_start": nil, "run_end": nil}).Error; err != nil {
		t.Fatalf("clear run window failed: %v", err)
	}
	resp, err = env.clientSvc.GetClientTask(ctx, "srv-rw")
	if err != nil {
		t.Fatalf("GetClientTask failed: %v", err)
	}
	if !resp.Status || resp.TaskID != "task-rw" {
		t.Errorf("all-day window must return task, got %+v", resp)
	}
}

func hhmm(h int) string {
	return string(rune('0'+h/10)) + string(rune('0'+h%10)) + ":00"
}

// ========== 功能2：绑定架构过滤 ==========

func TestArchCompatible(t *testing.T) {
	cases := []struct {
		pkg, os, arch string
		want          bool
	}{
		{"linux-arm64", "Linux 5.15", "aarch64", true},
		{"linux-arm64", "Ubuntu 22.04 LTS", "arm64", true},
		{"linux-arm64", "Linux 5.15", "x86_64", false},
		{"linux-arm64", "Microsoft Windows 11", "aarch64", false},
		{"linux-arm64", "Linux 5.15", "", true}, // arch 缺失宽松放行
		{"linux-amd64", "Linux 5.15", "x86_64", true},
		{"linux-amd64", "Linux 5.15", "amd64", true},
		{"linux-amd64", "Linux 5.15", "aarch64", false},
		{"linux-amd64", "Windows Server 2022", "x86_64", false},
		{"windows-amd64", "Microsoft Windows 10 Pro", "x86_64", true},
		{"windows-amd64", "windows 11", "AMD64", true},
		{"windows-amd64", "Linux 5.15", "x86_64", false},
		{"windows-amd64", "Microsoft Windows 11", "aarch64", false},
		{"unknown-arch", "anything", "anything", true}, // 未知架构放行
		{"", "Linux", "x86_64", true},
	}
	for _, c := range cases {
		if got := archCompatible(c.pkg, c.os, c.arch); got != c.want {
			t.Errorf("archCompatible(%q, %q, %q) = %v, want %v", c.pkg, c.os, c.arch, got, c.want)
		}
	}
}

// seedArchServer 指定 OS/arch 的服务器
func (e *pauseResumeEnv) seedArchServer(t *testing.T, serverID, osInfo, arch string) {
	t.Helper()
	srv := &model.Server{ServerID: serverID, Hostname: "host-" + serverID, Status: 1, OSInfo: &osInfo, Arch: &arch}
	if err := e.db.Create(srv).Error; err != nil {
		t.Fatalf("seed server failed: %v", err)
	}
}

// seedArchTask 绑定了指定架构包的任务
func (e *pauseResumeEnv) seedArchTask(t *testing.T, taskID, osArch string) {
	t.Helper()
	pkg := &model.TaskPackage{
		PackageName: "pkg-" + taskID, Version: "1.0.0", Source: "external",
		OSArch: osArch, FilePath: "/tmp/x", SHA256: "abc",
	}
	if err := e.db.Create(pkg).Error; err != nil {
		t.Fatalf("seed package failed: %v", err)
	}
	task := &model.Task{
		TaskID: taskID, TaskName: "task-" + taskID, ProcessName: "proc-" + taskID,
		PackageID: &pkg.ID,
		CPUMin: 0, CPUMax: 100, MemMin: 0, MemMax: 100, Duration: 60, Status: 1,
	}
	if err := e.db.Create(task).Error; err != nil {
		t.Fatalf("seed task failed: %v", err)
	}
}

// 绑定架构校验：兼容通过、不兼容拒绝、无包放行
func TestBindTask_ArchCheck(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()

	env.seedArchTask(t, "task-arm", "linux-arm64")
	env.seedArchServer(t, "srv-aarch", "Linux 5.15", "aarch64")
	env.seedArchServer(t, "srv-x86", "Linux 5.15", "x86_64")

	if err := env.taskSvc.BindTask(ctx, "task-arm", "srv-aarch", 1, allScope); err != nil {
		t.Errorf("compatible arch should bind: %v", err)
	}

	assertAppErrCode(t, env.taskSvc.BindTask(ctx, "task-arm", "srv-x86", 1, allScope), appErr.CodeInvalidParams)

	// 无包任务：任何架构服务器均可绑定
	env.seedTask(t, "task-nopkg", 1)
	env.seedArchServer(t, "srv-win", "Microsoft Windows 11", "x86_64")
	if err := env.taskSvc.BindTask(ctx, "task-nopkg", "srv-win", 1, allScope); err != nil {
		t.Errorf("task without package should bind freely: %v", err)
	}
}

// GetTaskDetail 返回 package_os_arch
func TestGetTaskDetail_PackageOSArch(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()

	env.seedArchTask(t, "task-det", "windows-amd64")
	detail, err := env.taskSvc.GetTaskDetail(ctx, "task-det", allScope)
	if err != nil {
		t.Fatalf("GetTaskDetail failed: %v", err)
	}
	if detail.PackageOSArch != "windows-amd64" {
		t.Errorf("expected package_os_arch windows-amd64, got %q", detail.PackageOSArch)
	}
}

// ========== 功能3：overloaded 双维度复核 ==========

func TestReportStatus_OverloadedBothRequired(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()
	env.seedServer(t, "srv-ov")

	report := func(cpu, mem float64, clientStatus string) string {
		t.Helper()
		resp, err := env.clientSvc.ReportStatus(ctx, "srv-ov", &ClientStatusRequest{
			Online: true, CPUUsage: cpu, MemUsage: mem, LoadStatus: clientStatus,
		})
		if err != nil {
			t.Fatalf("ReportStatus failed: %v", err)
		}
		if !resp.Ack {
			t.Fatal("expected ack")
		}
		st, err := env.cache.GetServerStatus(ctx, "srv-ov")
		if err != nil || st == nil {
			t.Fatalf("get redis status failed: %v", err)
		}
		return st.LoadStatus
	}

	// 客户端报 overloaded，但内存未达阈值（默认 85）→ 服务端复核降级 normal
	if got := report(90, 50, "overloaded"); got != "normal" {
		t.Errorf("cpu-only high must NOT be overloaded (both required), got %q", got)
	}
	// CPU 与内存同时达到阈值 → 认定 overloaded
	if got := report(90, 90, "overloaded"); got != "overloaded" {
		t.Errorf("both high must be overloaded, got %q", got)
	}
	// 客户端报 normal → 保持 normal（不升级）
	if got := report(90, 90, "normal"); got != "normal" {
		t.Errorf("client normal should stay normal (server only demotes), got %q", got)
	}
	// 边界：恰好等于阈值 → 达到条件
	if got := report(80, 85, "overloaded"); got != "overloaded" {
		t.Errorf("exactly at thresholds must be overloaded, got %q", got)
	}
	// 客户端未上报状态（空）→ 归一化 normal
	if got := report(10, 10, ""); got != "normal" {
		t.Errorf("empty status should normalize to normal, got %q", got)
	}
}
