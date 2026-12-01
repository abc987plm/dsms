// Package ipc Go Worker 侧 IPC 客户端（连接 Rust 守护进程 UDS）
// 协议：JSON 行分隔，见 dsms_client/src/protocol.rs
package ipc

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"time"

	appErr "dsms_worker/pkg/errors"

	"go.uber.org/zap"
)

const (
	defaultSocket  = "/opt/dsms/run/dsms.sock"
	defaultTimeout = 5 * time.Second
)

// Client UDS IPC 客户端
type Client struct {
	socketPath string
	timeout    time.Duration
	conn       net.Conn
	reader     *bufio.Reader
	mu         sync.Mutex
	nextID     int64
	logger     *zap.Logger
}

// New 创建客户端（懒连接，首次 Call 时建连）
func New(socketPath string, timeout time.Duration, logger *zap.Logger) *Client {
	if socketPath == "" {
		socketPath = defaultSocket
	}
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	return &Client{socketPath: socketPath, timeout: timeout, logger: logger}
}

// dial 建立连接（平台差异隐藏在 dialIpc 中）
func (c *Client) dial() error {
	conn, err := dialIpc(c.socketPath)
	if err != nil {
		return appErr.Wrap(appErr.IPCErrConnect, "dial daemon pipe", err)
	}
	c.conn = conn
	c.reader = bufio.NewReader(conn)
	return nil
}

func (c *Client) ensureConn() error {
	if c.conn != nil {
		return nil
	}
	return c.dial()
}

// Call 发送请求并等待响应。
// params 为 nil 时发送空对象；result 为 nil 时忽略结果。
func (c *Client) Call(method string, params interface{}, result interface{}) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureConn(); err != nil {
		return err
	}

	c.nextID++
	// 参数序列化
	var raw json.RawMessage
	if params == nil {
		raw = json.RawMessage("{}")
	} else {
		b, err := json.Marshal(params)
		if err != nil {
			return appErr.Wrap(appErr.IPCErrMethod, "marshal params", err)
		}
		raw = b
	}
	req := IpcRequest{
		Method: method,
		Params: raw,
		ID:     c.nextID,
	}

	data, err := json.Marshal(req)
	if err != nil {
		return appErr.Wrap(appErr.IPCErrMethod, "marshal request", err)
	}
	data = append(data, '\n')

	// 写请求（失败则重连一次）
	if err := c.writeWithTimeout(data); err != nil {
		c.closeConn()
		if derr := c.dial(); derr != nil {
			return err
		}
		if err := c.writeWithTimeout(data); err != nil {
			c.closeConn()
			return err
		}
	}

	// 读响应（匹配 id）
	for {
		line, err := c.readLineWithTimeout()
		if err != nil {
			c.closeConn()
			return appErr.Wrap(appErr.IPCErrTimeout, "read response", err)
		}
		var resp IpcResponse
		if err := json.Unmarshal(line, &resp); err != nil {
			c.logger.Warn("ipc: bad response line", zap.String("line", truncate(string(line), 120)), zap.Error(err))
			continue
		}
		if resp.ID != c.nextID {
			continue // 丢弃乱序/过期响应
		}
		if resp.Error != nil {
			return appErr.New(int(resp.Error.Code), resp.Error.Message)
		}
		if result != nil && resp.Result != nil {
			return json.Unmarshal(*resp.Result, result)
		}
		return nil
	}
}

// Ping 探测守护进程
func (c *Client) Ping() (*PingResult, error) {
	var r PingResult
	if err := c.Call("ping", map[string]interface{}{}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// CollectHostInfo 获取主机信息
func (c *Client) CollectHostInfo() (*HostInfo, error) {
	var r HostInfo
	if err := c.Call("collect_host_info", map[string]interface{}{}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// GetSystemMetrics 获取系统指标
func (c *Client) GetSystemMetrics() (*SystemMetrics, error) {
	var r SystemMetrics
	if err := c.Call("get_system_metrics", map[string]interface{}{}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// SpawnTask 启动任务进程（受 cgroup 限制）
func (c *Client) SpawnTask(p SpawnTaskParams) (*SpawnTaskResult, error) {
	var r SpawnTaskResult
	if err := c.Call("spawn_task", p, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// KillTask 终止任务
func (c *Client) KillTask(p KillTaskParams) (*KillTaskResult, error) {
	var r KillTaskResult
	if err := c.Call("kill_task", p, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// PauseTask 挂起任务（SIGSTOP）
func (c *Client) PauseTask(pid uint32) error {
	var r BoolResult
	return c.Call("pause_task", PidParams{PID: pid}, &r)
}

// ResumeTask 恢复任务（SIGCONT）
func (c *Client) ResumeTask(pid uint32) error {
	var r BoolResult
	return c.Call("resume_task", PidParams{PID: pid}, &r)
}

// UpdateLimits 动态调整资源限制
func (c *Client) UpdateLimits(p UpdateLimitsParams) error {
	var r BoolResult
	return c.Call("update_limits", p, &r)
}

// GetTaskMetrics 获取任务进程指标
func (c *Client) GetTaskMetrics(pid uint32) (*TaskMetrics, error) {
	var r TaskMetrics
	if err := c.Call("get_task_metrics", PidParams{PID: pid}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Close 关闭连接
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeConn()
	return nil
}

func (c *Client) closeConn() {
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
		c.reader = nil
	}
}

func (c *Client) writeWithTimeout(data []byte) error {
	_ = c.conn.SetWriteDeadline(time.Now().Add(c.timeout))
	_, err := c.conn.Write(data)
	return err
}

func (c *Client) readLineWithTimeout() ([]byte, error) {
	_ = c.conn.SetReadDeadline(time.Now().Add(c.timeout))
	line, err := c.reader.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	return line, nil
}

// ------------- 协议结构（与 Rust 端一致） -------------

// IpcRequest 请求
type IpcRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	ID     int64           `json:"id"`
}

// IpcResponse 响应
type IpcResponse struct {
	ID     int64            `json:"id"`
	Result *json.RawMessage `json:"result,omitempty"`
	Error  *IpcError        `json:"error,omitempty"`
}

// IpcError 错误
type IpcError struct {
	Code    int64  `json:"code"`
	Message string `json:"message"`
}

// PingResult ping 响应
type PingResult struct {
	Pong    bool   `json:"pong"`
	Version string `json:"version"`
}

// HostInfo 主机信息
type HostInfo struct {
	Hostname   string `json:"hostname"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	IP         string `json:"ip"`
	MAC        string `json:"mac"`
	CPUCores   uint32 `json:"cpu_cores"`
	MemTotalMB uint64 `json:"mem_total_mb"`
	DiskTotal  uint64 `json:"disk_total_gb"`
}

// SystemMetrics 系统指标
type SystemMetrics struct {
	CPUUsage   float64 `json:"cpu_usage"`
	MemUsage   float64 `json:"mem_usage"`
	DiskUsage  float64 `json:"disk_usage"`
	CPUCores   uint32  `json:"cpu_cores"`
	MemTotalMB uint64  `json:"mem_total_mb"`
}

// EnvPair 环境变量对
type EnvPair struct {
	K string `json:"k"`
	V string `json:"v"`
}

// SpawnTaskParams 启动任务参数
type SpawnTaskParams struct {
	ProcessName string    `json:"process_name"`
	Args        []string  `json:"args,omitempty"`
	CPUMax      float64   `json:"cpu_max"`
	MemMax      float64   `json:"mem_max"`
	Env         []EnvPair `json:"env,omitempty"`
	TaskID      string    `json:"task_id,omitempty"`
}

// SpawnTaskResult 启动结果
type SpawnTaskResult struct {
	PID       uint32 `json:"pid"`
	GroupPath string `json:"group_path"`
}

// KillTaskParams 终止任务参数
type KillTaskParams struct {
	PID          uint32 `json:"pid"`
	Graceful     bool   `json:"graceful,omitempty"`
	TimeoutSec   uint64 `json:"timeout_sec,omitempty"`
	DestroyGroup bool   `json:"destroy_group,omitempty"`
	GroupPath    string `json:"group_path,omitempty"`
}

// KillTaskResult 终止结果
type KillTaskResult struct {
	Killed bool `json:"killed"`
}

// PidParams pid 参数
type PidParams struct {
	PID uint32 `json:"pid"`
}

// BoolResult 布尔结果
type BoolResult struct {
	Value bool `json:"value"`
}

// UpdateLimitsParams 更新限制参数
type UpdateLimitsParams struct {
	PID       uint32  `json:"pid"`
	CPUMax    float64 `json:"cpu_max"`
	MemMax    float64 `json:"mem_max"`
	GroupPath string  `json:"group_path"`
}

// TaskMetrics 任务进程指标
type TaskMetrics struct {
	PID        uint32  `json:"pid"`
	CPUUsage   float64 `json:"cpu_usage"`
	MemUsageMB float64 `json:"mem_usage_mb"`
	Alive      bool    `json:"alive"`
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return fmt.Sprintf("%s...(%d bytes)", s[:n], len(s))
}
