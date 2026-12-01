// Package config 客户端配置加载、热更新与原子写入
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"dsms_worker/pkg/models"

	"github.com/pelletier/go-toml/v2"
)

// 默认路径
const (
	DefaultConfigPath = "/opt/dsms/config/config"
	DefaultClientVer  = "1.1.0"
)

type ServerConfig struct {
	Host     string `toml:"host" json:"host"`
	APIBase  string `toml:"api_base" json:"api_base"`
	CACert   string `toml:"ca_cert" json:"ca_cert"`
	Insecure bool   `toml:"insecure" json:"insecure"`
}

type ClientConfig struct {
	ServerID          string `toml:"server_id" json:"server_id"`
	RegisterID        string `toml:"register_id" json:"register_id"`
	TaskURL           string `toml:"task_url" json:"task_url"`
	CheckTime         int    `toml:"check_time" json:"check_time"`
	HeartbeatInterval int    `toml:"heartbeat_interval" json:"heartbeat_interval"`
	ClientVersion     string `toml:"client_version" json:"client_version"`
	TasksDir          string `toml:"tasks_dir" json:"tasks_dir"` // 任务二进制存放目录（F3.5 包下载）
}

type ResourceConfig struct {
	CPUHigh         float64 `toml:"cpu_high" json:"cpu_high"`
	CPULow          float64 `toml:"cpu_low" json:"cpu_low"`
	MemHigh         float64 `toml:"mem_high" json:"mem_high"`
	MemLow          float64 `toml:"mem_low" json:"mem_low"`
	DiskWarn        float64 `toml:"disk_warn" json:"disk_warn"`
	OverloadConfirm int     `toml:"overload_confirm" json:"overload_confirm"`
	RecoveryConfirm int     `toml:"recovery_confirm" json:"recovery_confirm"`
	SampleInterval  int     `toml:"sample_interval" json:"sample_interval"`
	AvgWindow       int     `toml:"avg_window" json:"avg_window"`
}

type DaemonConfig struct {
	WorkerCheckInterval int `toml:"worker_check_interval" json:"worker_check_interval"`
}

type LogConfig struct {
	Level         string `toml:"level" json:"level"`
	Dir           string `toml:"dir" json:"dir"`
	MaxSizeMB     int    `toml:"max_size_mb" json:"max_size_mb"`
	MaxFiles      int    `toml:"max_files" json:"max_files"`
	RetentionDays int    `toml:"retention_days" json:"retention_days"`
}

type Config struct {
	Server   ServerConfig   `toml:"server"`
	Client   ClientConfig   `toml:"client"`
	Resource ResourceConfig `toml:"resource"`
	Daemon   DaemonConfig   `toml:"daemon"`
	Log      LogConfig      `toml:"log"`

	path string
	mu   sync.RWMutex
}

// defaultTasksDir 返回平台默认任务二进制目录
func defaultTasksDir() string {
	return "/opt/dsms/tasks"
}

// SafeDefaults 安全默认值
func SafeDefaults() *Config {
	return &Config{
		Server: ServerConfig{
			Host:     "https://127.0.0.1:8080",
			APIBase:  "/api/v1",
			CACert:   "",
			Insecure: true,
		},
		Client: ClientConfig{
			ServerID:          "",
			RegisterID:        "",
			TaskURL:           "/client/task",
			CheckTime:         30,
			HeartbeatInterval: 60,
			ClientVersion:     DefaultClientVer,
			TasksDir:          defaultTasksDir(),
		},
		Resource: ResourceConfig{
			CPUHigh:         80,
			CPULow:          30,
			MemHigh:         85,
			MemLow:          40,
			DiskWarn:        90,
			OverloadConfirm: 3,
			RecoveryConfirm: 5,
			SampleInterval:  15,
			AvgWindow:       4,
		},
		Daemon: DaemonConfig{
			WorkerCheckInterval: 10,
		},
		Log: LogConfig{
			Level:         "info",
			Dir:           "/opt/dsms/logs",
			MaxSizeMB:     50,
			MaxFiles:      10,
			RetentionDays: 30,
		},
	}
}

// Load 加载配置；缺失/非法回退安全默认值（F7.6 / F9.5）
func Load(path string) (*Config, error) {
	if path == "" {
		path = os.Getenv("DSMS_CONFIG")
	}
	if path == "" {
		path = DefaultConfigPath
	}

	cfg := SafeDefaults()
	cfg.path = path

	content, err := os.ReadFile(path)
	if err != nil {
		return cfg, fmt.Errorf("config %s unreadable (%v), using safe defaults", path, err)
	}
	if err := toml.Unmarshal(content, cfg); err != nil {
		return cfg, fmt.Errorf("config %s parse failed (%v), using safe defaults", path, err)
	}
	// 修正零值（TOML 缺失字段）
	cfg.normalize()
	return cfg, nil
}

func (c *Config) normalize() {
	if c.Server.APIBase == "" {
		c.Server.APIBase = "/api/v1"
	}
	if c.Client.TaskURL == "" {
		c.Client.TaskURL = "/client/task"
	}
	if c.Client.CheckTime <= 0 {
		c.Client.CheckTime = 30
	}
	if c.Client.HeartbeatInterval <= 0 {
		c.Client.HeartbeatInterval = 60
	}
	if c.Client.ClientVersion == "" {
		c.Client.ClientVersion = DefaultClientVer
	}
	if c.Resource.OverloadConfirm <= 0 {
		c.Resource.OverloadConfirm = 3
	}
	if c.Resource.RecoveryConfirm <= 0 {
		c.Resource.RecoveryConfirm = 5
	}
	if c.Resource.SampleInterval <= 0 {
		c.Resource.SampleInterval = 15
	}
	if c.Resource.AvgWindow <= 0 {
		c.Resource.AvgWindow = 4
	}
	if c.Log.Level == "" {
		c.Log.Level = "info"
	}
	if c.Log.MaxFiles <= 0 {
		c.Log.MaxFiles = 10
	}
}

// Path 配置文件路径
func (c *Config) Path() string { return c.path }

// ServerID 读取（线程安全）
func (c *Config) ServerID() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Client.ServerID
}

// SetServerID 原子写入 ServerID 到配置文件（临时文件 + fsync + rename）
func (c *Config) SetServerID(id string) error {
	c.mu.Lock()
	c.Client.ServerID = id
	c.Client.RegisterID = ""
	err := c.saveLocked()
	c.mu.Unlock()
	return err
}

// SetRegisterID 记录 register_id（仅内存，注册中维护）
func (c *Config) SetRegisterID(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Client.RegisterID = id
}

// RegisterID 读取
func (c *Config) RegisterID() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Client.RegisterID
}

// ClearServerID 清除 ServerID（401/403 吊销时回到注册流程）
func (c *Config) ClearServerID() error {
	c.mu.Lock()
	c.Client.ServerID = ""
	err := c.saveLocked()
	c.mu.Unlock()
	return err
}

// apply 服务端下发配置更新
func (c *Config) applyUpdate(cu *models.ConfigUpdate) {
	if cu.SampleInterval != nil {
		c.Resource.SampleInterval = *cu.SampleInterval
	}
	if cu.CheckTime != nil {
		c.Client.CheckTime = *cu.CheckTime
	}
	if cu.HeartbeatInterval != nil {
		c.Client.HeartbeatInterval = *cu.HeartbeatInterval
	}
	if cu.CPUHigh != nil {
		c.Resource.CPUHigh = float64(*cu.CPUHigh)
	}
	if cu.CPULow != nil {
		c.Resource.CPULow = float64(*cu.CPULow)
	}
	if cu.MemHigh != nil {
		c.Resource.MemHigh = float64(*cu.MemHigh)
	}
	if cu.MemLow != nil {
		c.Resource.MemLow = float64(*cu.MemLow)
	}
	if cu.OverloadConfirm != nil {
		c.Resource.OverloadConfirm = *cu.OverloadConfirm
	}
	if cu.RecoveryConfirm != nil {
		c.Resource.RecoveryConfirm = *cu.RecoveryConfirm
	}
	if cu.AvgWindow != nil {
		c.Resource.AvgWindow = *cu.AvgWindow
	}
}

// ApplyConfigUpdate 应用服务端下发配置并持久化（服务端下发优先）；
// 值未变化时不落盘（服务端每拍心跳都会重发全量配置）
func (c *Config) ApplyConfigUpdate(cu *models.ConfigUpdate) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	beforeClient, beforeRes := c.Client, c.Resource
	c.applyUpdate(cu)
	if c.Client == beforeClient && c.Resource == beforeRes {
		return nil
	}
	return c.saveLocked()
}

// saveLocked 原子写回：临时文件 + fsync + rename
func (c *Config) saveLocked() error {
	path := c.path
	if path == "" {
		return fmt.Errorf("config path empty")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("mkdir config dir: %w", err)
	}

	// 读回磁盘上的原始配置树，仅覆盖 Worker 管理的键后整树写回，
	// 避免丢掉 daemon 段专属键（worker_path/task_process_dir/socket_path 等）
	tree := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil {
		_ = toml.Unmarshal(raw, &tree) // 文件已损坏时按空树重建
	}
	clientSec, _ := tree["client"].(map[string]any)
	if clientSec == nil {
		clientSec = map[string]any{}
		tree["client"] = clientSec
	}
	resSec, _ := tree["resource"].(map[string]any)
	if resSec == nil {
		resSec = map[string]any{}
		tree["resource"] = resSec
	}
	clientSec["server_id"] = c.Client.ServerID
	clientSec["register_id"] = c.Client.RegisterID
	clientSec["task_url"] = c.Client.TaskURL
	clientSec["check_time"] = c.Client.CheckTime
	clientSec["heartbeat_interval"] = c.Client.HeartbeatInterval
	clientSec["client_version"] = c.Client.ClientVersion
	resSec["cpu_high"] = c.Resource.CPUHigh
	resSec["cpu_low"] = c.Resource.CPULow
	resSec["mem_high"] = c.Resource.MemHigh
	resSec["mem_low"] = c.Resource.MemLow
	resSec["disk_warn"] = c.Resource.DiskWarn
	resSec["overload_confirm"] = c.Resource.OverloadConfirm
	resSec["recovery_confirm"] = c.Resource.RecoveryConfirm
	resSec["sample_interval"] = c.Resource.SampleInterval

	data, err := toml.Marshal(tree)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open tmp: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("write tmp: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("fsync tmp: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("close tmp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("rename tmp: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

// Snapshot 返回当前配置快照（供各模块并发读取）
func (c *Config) Snapshot() *Config {
	c.mu.RLock()
	defer c.mu.RUnlock()
	cp := *c
	return &cp
}
