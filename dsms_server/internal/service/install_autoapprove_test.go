package service

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	appConfig "dsms-server/internal/config"
	"dsms-server/internal/dao/cache"
	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/model"
)

// createAutoApproveTables 自动审批测试所需表（servers 复用 createTestTables 中的定义）
func createAutoApproveTables(t *testing.T, db *gorm.DB) {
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
		`CREATE TABLE auth_requests (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			register_id TEXT NOT NULL UNIQUE,
			hostname TEXT NOT NULL,
			os_info TEXT, arch TEXT, ip TEXT, mac TEXT,
			cpu_cores INTEGER, mem_total_mb INTEGER, disk_total_gb INTEGER,
			client_version TEXT,
			status TEXT NOT NULL DEFAULT 'pending',
			server_id TEXT, reject_reason TEXT,
			approved_by INTEGER, approved_at DATETIME,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE batch_install_targets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			job_id INTEGER NOT NULL,
			hostname TEXT NOT NULL,
			os_type TEXT NOT NULL,
			ip TEXT NOT NULL,
			port INTEGER NOT NULL,
			remote_user TEXT NOT NULL,
			password_enc TEXT, sudo_password_enc TEXT,
			status TEXT NOT NULL DEFAULT 'pending',
			error_msg TEXT, install_log TEXT,
			server_id TEXT,
			started_at DATETIME, finished_at DATETIME,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			t.Fatalf("create table failed: %v", err)
		}
	}
}

type autoApproveEnv struct {
	db      *gorm.DB
	cache   *cache.RedisCache
	authSvc *AuthService
	ctx     context.Context
}

func newAutoApproveEnv(t *testing.T) *autoApproveEnv {
	t.Helper()

	dsn := filepath.Join(t.TempDir(), "dsms_autoapprove.db")
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	createAutoApproveTables(t, db)
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	rc := cache.NewRedisCache(rdb)

	authSvc := NewAuthService(
		nil,                    // userDAO
		mysql.NewAuthDAO(db),   // authDAO
		nil,                    // serverDAO
		nil,                    // configDAO
		nil,                    // installDAO（tryAutoApprove 内已判空）
		rc,
		nil,                    // jwtMgr
		db,
		appConfig.SecurityConfig{},
	)
	return &autoApproveEnv{db: db, cache: rc, authSvc: authSvc, ctx: context.Background()}
}

func (e *autoApproveEnv) register(t *testing.T, hostname, ip, mac string) *RegisterServerResult {
	t.Helper()
	result, err := e.authSvc.RegisterServer(e.ctx, &RegisterServerRequest{
		Hostname: hostname,
		OSInfo:   "linux",
		Arch:     "x86_64",
		IP:       ip,
		MAC:      mac,
		CPUCores: 4,
	})
	if err != nil {
		t.Fatalf("RegisterServer failed: %v", err)
	}
	return result
}

// TestRegisterServerHitInstallWhitelist 安装成功 → 白名单已写入 → 客户端注册直接通过
func TestRegisterServerHitInstallWhitelist(t *testing.T) {
	e := newAutoApproveEnv(t)

	if err := e.cache.SetInstallAutoApprove(e.ctx, "10.1.1.10", 100); err != nil {
		t.Fatalf("seed whitelist failed: %v", err)
	}

	result := e.register(t, "web-01", "10.1.1.10", "AA:BB:CC:DD:EE:01")
	if result.Status != "approved" || result.ServerID == "" {
		t.Fatalf("want auto approved with server_id, got status=%q server_id=%q msg=%q",
			result.Status, result.ServerID, result.Message)
	}
}

// TestGetRegisterStatusAutoApproveCompensation 复现批量安装自动审批时序 bug：
// 客户端装完立即注册（白名单尚未写入）→ pending → 白名单写入后客户端轮询状态 → 应补偿批准。
// 修复前 GetRegisterStatus 只回读 DB 状态，pending 永远不会自动转 approved
func TestGetRegisterStatusAutoApproveCompensation(t *testing.T) {
	e := newAutoApproveEnv(t)

	// 1. 注册时白名单不存在（时序窗口）→ pending
	result := e.register(t, "web-02", "10.1.1.20", "AA:BB:CC:DD:EE:02")
	if result.Status != "pending" {
		t.Fatalf("want pending before whitelist written, got %q", result.Status)
	}

	// 2. 安装成功后白名单写入（本次修复后 finishTarget 即时写入）
	if err := e.cache.SetInstallAutoApprove(e.ctx, "10.1.1.20", 100); err != nil {
		t.Fatalf("seed whitelist failed: %v", err)
	}

	// 3. 客户端轮询注册状态 → 应被补偿性自动批准
	status, err := e.authSvc.GetRegisterStatus(e.ctx, result.RegisterID)
	if err != nil {
		t.Fatalf("GetRegisterStatus failed: %v", err)
	}
	if status.Status != "approved" || status.ServerID == "" {
		t.Fatalf("want compensated approved with server_id, got status=%q server_id=%q msg=%q",
			status.Status, status.ServerID, status.Message)
	}

	// 4. 白名单一次性：再次轮询应返回已批准状态（DB 命中，不再走白名单）
	status2, err := e.authSvc.GetRegisterStatus(e.ctx, result.RegisterID)
	if err != nil {
		t.Fatalf("GetRegisterStatus(2nd) failed: %v", err)
	}
	if status2.Status != "approved" {
		t.Fatalf("2nd poll want approved, got %q", status2.Status)
	}
}

// TestGetRegisterStatusStaysPendingWithoutWhitelist 无白名单时轮询必须保持 pending（不误批）
func TestGetRegisterStatusStaysPendingWithoutWhitelist(t *testing.T) {
	e := newAutoApproveEnv(t)

	result := e.register(t, "web-03", "10.1.1.30", "AA:BB:CC:DD:EE:03")
	if result.Status != "pending" {
		t.Fatalf("want pending, got %q", result.Status)
	}

	for i := 0; i < 3; i++ {
		status, err := e.authSvc.GetRegisterStatus(e.ctx, result.RegisterID)
		if err != nil {
			t.Fatalf("GetRegisterStatus failed: %v", err)
		}
		if status.Status != "pending" {
			t.Fatalf("poll %d: want pending (no whitelist), got %q", i, status.Status)
		}
	}
}

// TestFinishTargetWritesWhitelistImmediately 单台安装成功即时写白名单（不等全部终态）。
// 复现原 bug：白名单在 finalizeJob（全部目标终态后）才写入，先装完的客户端注册时命不中
func TestFinishTargetWritesWhitelistImmediately(t *testing.T) {
	e := newAutoApproveEnv(t)

	installDAO := mysql.NewInstallDAO(e.db)
	svc := NewBatchInstallService(installDAO, e.cache, appConfig.InstallConfig{}, "test-secret")

	jobID := int64(500)
	target := &model.BatchInstallTarget{
		ID:       1,
		JobID:    jobID,
		Hostname: "web-04",
		OSType:   model.OSTypeLinux,
		IP:       "10.1.1.40",
		Port:     22,
		RemoteUser: "root",
		Status:   model.InstallTargetStatusRunning,
	}
	if err := e.db.Create(target).Error; err != nil {
		t.Fatalf("create target failed: %v", err)
	}

	// 模拟 CreateJob 已登记 jobID → autoApprove=1
	svc.mu.Lock()
	svc.jobAutoApprove[jobID] = 1
	svc.mu.Unlock()

	svc.finishTarget(jobID, target, true, "install ok", "")

	jobIDHit, hit, err := e.cache.GetInstallAutoApproveJobID(e.ctx, "10.1.1.40")
	if err != nil {
		t.Fatalf("query whitelist failed: %v", err)
	}
	if !hit {
		t.Fatal("whitelist should be written immediately after single target success")
	}
	if jobIDHit != jobID {
		t.Fatalf("whitelist job_id = %d, want %d", jobIDHit, jobID)
	}

	// 目标状态应已更新为 success
	var got model.BatchInstallTarget
	if err := e.db.First(&got, target.ID).Error; err != nil {
		t.Fatalf("reload target failed: %v", err)
	}
	if got.Status != model.InstallTargetStatusSuccess {
		t.Fatalf("target status = %q, want success", got.Status)
	}
}

// TestFinishTargetNoWhitelistWhenAutoApproveOff auto_approve=0 时成功也不写白名单
func TestFinishTargetNoWhitelistWhenAutoApproveOff(t *testing.T) {
	e := newAutoApproveEnv(t)

	installDAO := mysql.NewInstallDAO(e.db)
	svc := NewBatchInstallService(installDAO, e.cache, appConfig.InstallConfig{}, "test-secret")

	jobID := int64(501)
	target := &model.BatchInstallTarget{
		ID:       2,
		JobID:    jobID,
		Hostname: "web-05",
		OSType:   model.OSTypeLinux,
		IP:       "10.1.1.50",
		Port:     22,
		RemoteUser: "root",
		Status:   model.InstallTargetStatusRunning,
	}
	if err := e.db.Create(target).Error; err != nil {
		t.Fatalf("create target failed: %v", err)
	}

	// autoApprove 默认 0（不登记）

	svc.finishTarget(jobID, target, true, "install ok", "")

	_, hit, err := e.cache.GetInstallAutoApproveJobID(e.ctx, "10.1.1.50")
	if err != nil {
		t.Fatalf("query whitelist failed: %v", err)
	}
	if hit {
		t.Fatal("whitelist must NOT be written when auto_approve=0")
	}
}
