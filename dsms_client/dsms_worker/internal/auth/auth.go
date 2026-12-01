// Package auth 客户端认证流程：注册 → 轮询审核 → 原子写 ServerID
// 对齐服务端: POST /api/v1/client/register, GET /api/v1/client/auth/status
package auth

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"dsms_worker/internal/client"
	"dsms_worker/internal/config"
	"dsms_worker/internal/logger"
	"dsms_worker/pkg/models"
	appErr "dsms_worker/pkg/errors"

	"go.uber.org/zap"
)

// AuthState 认证状态
type AuthState int

const (
	StateUnauth    AuthState = iota // 未注册
	StateRegistering                // 注册中（已拿到 register_id，待审核）
	StateRegistered                 // 已注册（持有 server_id）
	StateRejected                   // 被拒绝
)

func (s AuthState) String() string {
	switch s {
	case StateUnauth:
		return "unauth"
	case StateRegistering:
		return "registering"
	case StateRegistered:
		return "registered"
	case StateRejected:
		return "rejected"
	default:
		return "unknown"
	}
}

const (
	pollBaseInterval = 5 * time.Second
	pollMaxInterval  = 60 * time.Second
)

// Manager 认证管理器
type Manager struct {
	cfg    *config.Config
	http   *client.HttpClient
	logger *zap.Logger

	mu               sync.RWMutex
	state            AuthState
	hostInfoCollector HostInfoCollector
}

// New 创建认证管理器
func New(cfg *config.Config, hc *client.HttpClient, logger *zap.Logger) *Manager {
	st := StateUnauth
	if cfg.ServerID() != "" {
		st = StateRegistered
	}
	return &Manager{cfg: cfg, http: hc, logger: logger, state: st}
}

// State 当前认证状态
func (m *Manager) State() AuthState {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state
}

// ServerID 已注册的 server_id
func (m *Manager) ServerID() string {
	return m.cfg.ServerID()
}

func (m *Manager) setState(s AuthState) {
	m.mu.Lock()
	m.state = s
	m.mu.Unlock()
	m.logger.Info("auth state changed", zap.String("state", s.String()))
}

// RegisterOnce 执行一次注册请求（不循环）。
// 返回是否已拿到 server_id（approved 且下发）。
func (m *Manager) RegisterOnce(ctx context.Context) (bool, error) {
	info, err := m.collectHostInfo()
	if err != nil {
		return false, appErr.Wrap(appErr.AuthErrRegister, "collect host info", err)
	}

	req := models.RegisterRequest{
		Hostname:      info.Hostname,
		OSInfo:        info.OS,
		Arch:          info.Arch,
		IP:            info.IP,
		MAC:           info.MAC,
		CPUCores:      info.CPUCores,
		MemTotalMB:    info.MemTotalMB,
		DiskTotalGB:   info.DiskTotalGB,
		ClientVersion: m.cfg.Snapshot().Client.ClientVersion,
	}

	resp, err := m.http.Post("/client/register", req)
	if err != nil {
		return false, appErr.Wrap(appErr.AuthErrRegister, "post register", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		client.DecodeJSON(resp, nil)
		return false, appErr.New(appErr.AuthErrRegister, fmt.Sprintf("register http %d", resp.StatusCode))
	}

	var result models.RegisterResult
	if err := client.DecodeEnvelope(resp, &result); err != nil {
		return false, appErr.Wrap(appErr.AuthErrRegister, "decode register resp", err)
	}

	// approved 直接拿到 server_id
	if result.Status == "approved" && result.ServerID != "" {
		if err := m.cfg.SetServerID(result.ServerID); err != nil {
			return false, appErr.Wrap(appErr.AuthErrRegister, "persist server_id", err)
		}
		logger.RegisterSecrets(result.ServerID)
		m.setState(StateRegistered)
		m.logger.Info("registered and approved", zap.String("server_id", logger.Redact(result.ServerID)))
		return true, nil
	}

	// pending：保存 register_id 进入轮询
	if result.RegisterID != "" {
		m.cfg.SetRegisterID(result.RegisterID)
		m.setState(StateRegistering)
		m.logger.Info("register pending, waiting approval",
			zap.String("register_id", logger.Redact(result.RegisterID)),
			zap.String("message", result.Message))
		return false, nil
	}

	return false, appErr.New(appErr.AuthErrRegister, "register resp missing register_id/server_id")
}

// RegisterLoop 注册主流程：
//  1. 无 server_id 时注册
//  2. 拿到 register_id 后轮询 /client/auth/status 直到 approved / rejected
//  3. approved → 原子写 server_id，返回
//  4. ctx 取消则返回
func (m *Manager) RegisterLoop(ctx context.Context) error {
	// 已有 server_id 直接通过
	if m.cfg.ServerID() != "" {
		m.setState(StateRegistered)
		m.logger.Info("already registered")
		return nil
	}

	// 注册请求（退避重试，网络抖动容忍）
	backoff := pollBaseInterval
	for {
		ok, err := m.RegisterOnce(ctx)
		if err == nil && ok {
			return nil
		}
		if err != nil {
			m.logger.Warn("register attempt failed", zap.Error(err), zap.Duration("retry_in", backoff))
		} else {
			// pending：进入轮询
			return m.pollStatus(ctx)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		if backoff < pollMaxInterval {
			backoff *= 2
		}
	}
}

// pollStatus 轮询认证状态直到 approved / rejected
func (m *Manager) pollStatus(ctx context.Context) error {
	registerID := m.cfg.RegisterID()
	if registerID == "" {
		return appErr.New(appErr.AuthErrRegister, "no register_id to poll")
	}

	backoff := pollBaseInterval
	for {
		status, err := m.queryStatus(ctx, registerID)
		if err != nil {
			m.logger.Warn("poll auth status failed", zap.Error(err), zap.Duration("retry_in", backoff))
		} else {
			switch status.Status {
			case "approved":
				if status.ServerID == "" {
					m.logger.Warn("approved but server_id empty")
				} else {
					if err := m.cfg.SetServerID(status.ServerID); err != nil {
						return appErr.Wrap(appErr.AuthErrRegister, "persist server_id", err)
					}
					logger.RegisterSecrets(status.ServerID)
					m.setState(StateRegistered)
					m.logger.Info("auth approved, server_id persisted")
					return nil
				}
			case "rejected":
				m.setState(StateRejected)
				m.logger.Error("registration rejected", zap.String("message", logger.Redact(status.Message)))
				return appErr.New(appErr.AuthErrRejected, "registration rejected: "+status.Message)
			}
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		if backoff < pollMaxInterval {
			backoff *= 2
		}
	}
}

// queryStatus 查询认证状态
func (m *Manager) queryStatus(ctx context.Context, registerID string) (*models.AuthStatus, error) {
	// http.Get 不支持 context，这里直接构造（短超时由 client 保障）
	resp, err := m.http.Get("/client/auth/status", map[string]string{"register_id": registerID})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		client.DecodeJSON(resp, nil)
		return nil, appErr.New(appErr.AuthErrRegister, fmt.Sprintf("auth status http %d", resp.StatusCode))
	}
	var st models.AuthStatus
	if err := client.DecodeEnvelope(resp, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// HandleRevoked 处理 401/403 吊销：清除 server_id 回到注册流程
func (m *Manager) HandleRevoked(err error) bool {
	if err == nil {
		return false
	}
	if !appErr.IsCode(err, appErr.HTTPErrUnauthorized) && !appErr.IsCode(err, appErr.HTTPErrForbidden) {
		return false
	}
	// 未持有 server_id 时的空 401（重新注册等待期）不重复清理，
	// 也避免吊销前的陈旧响应误清重注册后的新凭据
	if m.cfg.ServerID() == "" {
		return true
	}
	m.logger.Warn("server_id revoked by server, re-registering")
	_ = m.cfg.ClearServerID()
	m.setState(StateUnauth)
	return true
}

// collectHostInfo 通过注入的收集器获取主机信息
// （由主程序注入，内部通过 IPC 调用守护进程，避免 import cycle: auth -> ipc）
func (m *Manager) collectHostInfo() (*models.HostInfo, error) {
	m.mu.RLock()
	fn := m.hostInfoCollector
	m.mu.RUnlock()
	if fn == nil {
		return nil, fmt.Errorf("host info collector not set")
	}
	return fn()
}

// HostInfoCollector 主机信息获取函数类型
type HostInfoCollector func() (*models.HostInfo, error)

// SetHostInfoCollector 注入主机信息获取函数
func (m *Manager) SetHostInfoCollector(fn HostInfoCollector) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hostInfoCollector = fn
}
