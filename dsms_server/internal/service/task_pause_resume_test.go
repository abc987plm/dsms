package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"dsms-server/internal/dao/cache"
	"dsms-server/internal/dao/mysql"
	appErr "dsms-server/internal/pkg/errors"
	"dsms-server/internal/model"
	"dsms-server/internal/pkg/scope"
)

// ========== 测试环境搭建 ==========

type pauseResumeEnv struct {
	db        *gorm.DB
	cache     *cache.RedisCache
	taskSvc   *TaskService
	clientSvc *ClientService
}

// createTestTables 用原生 DDL 建表（模型声明的 idx_deleted 索引名在 SQLite 全局命名空间下冲突，
// 无法直接 AutoMigrate，测试用不到这些二级索引，故手工建表）
func createTestTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	stmts := []string{
		`CREATE TABLE servers (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			server_id TEXT NOT NULL UNIQUE,
			hostname TEXT NOT NULL,
			os_info TEXT, arch TEXT, ip TEXT, mac TEXT,
			cpu_cores INTEGER, mem_total_mb INTEGER, disk_total_gb INTEGER,
			description TEXT,
			status INTEGER NOT NULL DEFAULT 1,
			group_id INTEGER,
			last_heartbeat_at DATETIME, client_version TEXT,
			registered_at DATETIME, approved_at DATETIME, approved_by INTEGER,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME
		)`,
		`CREATE TABLE tasks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id TEXT NOT NULL UNIQUE,
			task_name TEXT NOT NULL UNIQUE,
			package_id INTEGER,
			process_name TEXT NOT NULL,
			cpu_min INTEGER NOT NULL DEFAULT 0,
			cpu_max INTEGER NOT NULL DEFAULT 0,
			mem_min INTEGER NOT NULL DEFAULT 0,
			mem_max INTEGER NOT NULL DEFAULT 0,
			duration INTEGER NOT NULL DEFAULT 0,
			status INTEGER NOT NULL DEFAULT 1,
			run_start TEXT, run_end TEXT,
			args TEXT, env TEXT, description TEXT, created_by INTEGER,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME
		)`,
		`CREATE TABLE task_packages (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			package_name TEXT NOT NULL,
			version TEXT NOT NULL,
			source TEXT NOT NULL DEFAULT 'external',
			os_arch TEXT NOT NULL,
			file_path TEXT NOT NULL,
			file_size INTEGER NOT NULL DEFAULT 0,
			sha256 TEXT NOT NULL,
			description TEXT,
			is_latest INTEGER NOT NULL DEFAULT 0,
			uploaded_by INTEGER,
			uploaded_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME
		)`,
		`CREATE TABLE task_bindings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id TEXT NOT NULL,
			server_id TEXT NOT NULL,
			bind_status INTEGER NOT NULL DEFAULT 0,
			bound_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			bound_by INTEGER,
			UNIQUE(task_id, server_id),
			UNIQUE(server_id)
		)`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			t.Fatalf("create table failed: %v", err)
		}
	}
}

func newPauseResumeEnv(t *testing.T) *pauseResumeEnv {
	t.Helper()

	dsn := filepath.Join(t.TempDir(), "dsms_test.db")
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	createTestTables(t, db)
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	rc := cache.NewRedisCache(rdb)

	taskDAO := mysql.NewTaskDAO(db)
	serverDAO := mysql.NewServerDAO(db)
	packageDAO := mysql.NewPackageDAO(db)

	return &pauseResumeEnv{
		db:        db,
		cache:     rc,
		taskSvc:   NewTaskService(taskDAO, serverDAO, rc, db),
		clientSvc: NewClientService(serverDAO, taskDAO, packageDAO, rc, nil, db),
	}
}

func (e *pauseResumeEnv) seedTask(t *testing.T, taskID string, status int8) *model.Task {
	t.Helper()
	task := &model.Task{
		TaskID:      taskID,
		TaskName:    "task-" + taskID,
		ProcessName: "proc-" + taskID,
		CPUMin:      0, CPUMax: 100,
		MemMin: 0, MemMax: 100,
		Duration: 60,
		Status:   status,
	}
	if err := e.db.Create(task).Error; err != nil {
		t.Fatalf("seed task failed: %v", err)
	}
	// Status 带 gorm default:1 标签，零值 Create 时会被数据库默认值覆盖，需显式回写
	if status != 1 {
		if err := e.db.Model(&model.Task{}).
			Where("task_id = ?", taskID).
			UpdateColumn("status", status).Error; err != nil {
			t.Fatalf("seed task status failed: %v", err)
		}
	}
	return task
}

func (e *pauseResumeEnv) seedServer(t *testing.T, serverID string) *model.Server {
	t.Helper()
	srv := &model.Server{ServerID: serverID, Hostname: "host-" + serverID, Status: 1}
	if err := e.db.Create(srv).Error; err != nil {
		t.Fatalf("seed server failed: %v", err)
	}
	return srv
}

func (e *pauseResumeEnv) seedBinding(t *testing.T, taskID, serverID string, bindStatus int8) {
	t.Helper()
	b := &model.TaskBinding{TaskID: taskID, ServerID: serverID, BindStatus: bindStatus}
	if err := e.db.Create(b).Error; err != nil {
		t.Fatalf("seed binding failed: %v", err)
	}
}

func (e *pauseResumeEnv) getTaskStatus(t *testing.T, taskID string) int8 {
	t.Helper()
	var task model.Task
	if err := e.db.Where("task_id = ?", taskID).First(&task).Error; err != nil {
		t.Fatalf("query task failed: %v", err)
	}
	return task.Status
}

func (e *pauseResumeEnv) redisTaskMark(serverID string) string {
	v, err := e.cache.GetServerTask(context.Background(), serverID)
	if err != nil {
		return ""
	}
	return v
}

func assertAppErrCode(t *testing.T, err error, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %s, got nil", wantCode)
	}
	var ae *appErr.AppError
	if !errors.As(err, &ae) {
		t.Fatalf("expected *AppError, got %T: %v", err, err)
	}
	if ae.Code != wantCode {
		t.Fatalf("expected code %s, got %s (%v)", wantCode, ae.Code, err)
	}
}

var allScope = []int64{scope.All}

// ========== PauseTask ==========

// 暂停：启用→暂停，不清 Redis 标记（客户端跑完当前 task 后不再接收新 task）
func TestPauseTask_EnabledToPaused(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()

	env.seedTask(t, "task-001", 1)
	env.seedServer(t, "srv-001")
	env.seedBinding(t, "task-001", "srv-001", 0)
	if err := env.cache.SetServerTask(ctx, "srv-001", "task-001"); err != nil {
		t.Fatalf("set redis mark failed: %v", err)
	}

	if err := env.taskSvc.PauseTask(ctx, "task-001", 1, allScope); err != nil {
		t.Fatalf("PauseTask failed: %v", err)
	}

	if got := env.getTaskStatus(t, "task-001"); got != 2 {
		t.Errorf("expected status 2 (paused), got %d", got)
	}
	if got := env.redisTaskMark("srv-001"); got != "task-001" {
		t.Errorf("pause must NOT clear redis mark (client finishes current), got %q", got)
	}
}

// 仅启用状态可暂停：禁用/已暂停 → INVALID_PARAMS，状态不变
func TestPauseTask_NotEnabledRejected(t *testing.T) {
	for _, st := range []int8{0, 2} {
		env := newPauseResumeEnv(t)
		ctx := context.Background()
		env.seedTask(t, "task-x", st)

		err := env.taskSvc.PauseTask(ctx, "task-x", 1, allScope)
		assertAppErrCode(t, err, appErr.CodeInvalidParams)

		if got := env.getTaskStatus(t, "task-x"); got != st {
			t.Errorf("status must stay %d on rejected pause, got %d", st, got)
		}
	}
}

// 任务不存在 / 空数据范围 → NOT_FOUND
func TestPauseTask_NotFound(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()

	assertAppErrCode(t, env.taskSvc.PauseTask(ctx, "task-none", 1, allScope), appErr.CodeNotFound)

	env.seedTask(t, "task-y", 1)
	assertAppErrCode(t, env.taskSvc.PauseTask(ctx, "task-y", 1, []int64{}), appErr.CodeNotFound)
}

// ========== ResumeTask ==========

// 恢复：暂停→启用，Redis 标记保持可用
func TestResumeTask_PausedToEnabled(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()

	env.seedTask(t, "task-002", 2)
	env.seedServer(t, "srv-002")
	env.seedBinding(t, "task-002", "srv-002", 0)

	// 暂停期间标记仍在（正常路径）
	if err := env.cache.SetServerTask(ctx, "srv-002", "task-002"); err != nil {
		t.Fatalf("set redis mark failed: %v", err)
	}
	if err := env.taskSvc.ResumeTask(ctx, "task-002", 1, allScope); err != nil {
		t.Fatalf("ResumeTask failed: %v", err)
	}
	if got := env.getTaskStatus(t, "task-002"); got != 1 {
		t.Errorf("expected status 1 (enabled), got %d", got)
	}
	if got := env.redisTaskMark("srv-002"); got != "task-002" {
		t.Errorf("expected redis mark task-002 after resume, got %q", got)
	}
}

// 恢复：标记丢失时（如禁用被清空后）重新写入未完成服务器的标记
func TestResumeTask_RemarksLostMarks(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()

	env.seedTask(t, "task-003", 0) // 禁用（禁用路径会清空标记）
	env.seedServer(t, "srv-003")
	env.seedBinding(t, "task-003", "srv-003", 0)

	if got := env.redisTaskMark("srv-003"); got != "" {
		t.Fatalf("precondition: mark should be empty, got %q", got)
	}
	if err := env.taskSvc.ResumeTask(ctx, "task-003", 1, allScope); err != nil {
		t.Fatalf("ResumeTask failed: %v", err)
	}
	if got := env.getTaskStatus(t, "task-003"); got != 1 {
		t.Errorf("expected status 1, got %d", got)
	}
	if got := env.redisTaskMark("srv-003"); got != "task-003" {
		t.Errorf("expected redis mark re-written on resume, got %q", got)
	}
}

// 恢复：已完成（BindStatus=1）的服务器不重新写标记
func TestResumeTask_SkipsCompletedServers(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()

	env.seedTask(t, "task-004", 2)
	env.seedServer(t, "srv-done")
	env.seedServer(t, "srv-todo")
	env.seedBinding(t, "task-004", "srv-done", 1) // 已完成
	env.seedBinding(t, "task-004", "srv-todo", 0) // 未完成

	if err := env.taskSvc.ResumeTask(ctx, "task-004", 1, allScope); err != nil {
		t.Fatalf("ResumeTask failed: %v", err)
	}
	if got := env.redisTaskMark("srv-todo"); got != "task-004" {
		t.Errorf("pending server should be re-marked, got %q", got)
	}
	if got := env.redisTaskMark("srv-done"); got != "" {
		t.Errorf("completed server must NOT be re-marked, got %q", got)
	}
}

// 已启用任务不可恢复 → INVALID_PARAMS；任务不存在 → NOT_FOUND
func TestResumeTask_InvalidStates(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()

	env.seedTask(t, "task-on", 1)
	assertAppErrCode(t, env.taskSvc.ResumeTask(ctx, "task-on", 1, allScope), appErr.CodeInvalidParams)
	if got := env.getTaskStatus(t, "task-on"); got != 1 {
		t.Errorf("status must stay 1, got %d", got)
	}

	assertAppErrCode(t, env.taskSvc.ResumeTask(ctx, "task-none", 1, allScope), appErr.CodeNotFound)
}

// ========== 客户端拉取链路（暂停语义生效点） ==========

// 启用可拉取 → 暂停后拉不到 → 恢复后可再次拉取
func TestClientPull_PauseResumeFlow(t *testing.T) {
	env := newPauseResumeEnv(t)
	ctx := context.Background()

	env.seedTask(t, "task-005", 1)
	env.seedServer(t, "srv-005")
	env.seedBinding(t, "task-005", "srv-005", 0)

	// 启用：客户端可拉取任务
	resp, err := env.clientSvc.GetClientTask(ctx, "srv-005")
	if err != nil {
		t.Fatalf("GetClientTask failed: %v", err)
	}
	if !resp.Status || resp.TaskID != "task-005" {
		t.Fatalf("enabled task should be distributed, got status=%v taskID=%q", resp.Status, resp.TaskID)
	}

	// 暂停：客户端拉取返回空（跑完当前后不再接收）
	if err := env.taskSvc.PauseTask(ctx, "task-005", 1, allScope); err != nil {
		t.Fatalf("PauseTask failed: %v", err)
	}
	resp, err = env.clientSvc.GetClientTask(ctx, "srv-005")
	if err != nil {
		t.Fatalf("GetClientTask failed: %v", err)
	}
	if resp.Status || resp.TaskID != "" {
		t.Fatalf("paused task must not be distributed, got status=%v taskID=%q", resp.Status, resp.TaskID)
	}

	// 恢复：客户端可再次拉取
	if err := env.taskSvc.ResumeTask(ctx, "task-005", 1, allScope); err != nil {
		t.Fatalf("ResumeTask failed: %v", err)
	}
	resp, err = env.clientSvc.GetClientTask(ctx, "srv-005")
	if err != nil {
		t.Fatalf("GetClientTask failed: %v", err)
	}
	if !resp.Status || resp.TaskID != "task-005" {
		t.Fatalf("resumed task should be distributed again, got status=%v taskID=%q", resp.Status, resp.TaskID)
	}
}
