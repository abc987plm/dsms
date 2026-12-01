// Package models 定义 DSMS 客户端共享类型	
package models

// TaskInfo 任务信息（服务端 GET /client/task 响应）
type TaskInfo struct {
	TaskID      string             `json:"task_id"`
	TaskName    string             `json:"task_name"`
	ProcessName string             `json:"process_name"`
	CPUMin      int                `json:"cpu_min"`
	CPUMax      int                `json:"cpu_max"`
	MemMin      int                `json:"mem_min"`
	MemMax      int                `json:"mem_max"`
	Duration    int                `json:"duration"`
	Status      bool               `json:"status"`
	Description string             `json:"description"`
	Args        []string           `json:"args,omitempty"`
	Env         map[string]string  `json:"env,omitempty"`
	Package     *ClientPackageInfo `json:"package,omitempty"`
}

// ClientPackageInfo 任务包下发信息（F3.5）
type ClientPackageInfo struct {
	PackageID   int64  `json:"package_id"`
	PackageName string `json:"package_name"`
	Version     string `json:"version"`
	OSArch      string `json:"os_arch"`
	FileSize    int64  `json:"file_size"`
	SHA256      string `json:"sha256"`
	DownloadURL string `json:"download_url"`
}

// IsEmpty 是否无任务
func (t *TaskInfo) IsEmpty() bool {
	return t == nil || t.TaskID == ""
}

// SystemMetrics 系统整体指标（IPC get_system_metrics）
type SystemMetrics struct {
	CPUUsage   float64 `json:"cpu_usage"`
	MemUsage   float64 `json:"mem_usage"`
	DiskUsage  float64 `json:"disk_usage"`
	CPUCores   uint32  `json:"cpu_cores"`
	MemTotalMB uint64  `json:"mem_total_mb"`
}

// ProcessMetrics 任务进程指标（IPC get_task_metrics）
type ProcessMetrics struct {
	PID        uint32  `json:"pid"`
	CPUUsage   float64 `json:"cpu_usage"`
	MemUsageMB float64 `json:"mem_usage_mb"`
	Alive      bool    `json:"alive"`
}

// HostInfo 主机信息（IPC collect_host_info）
type HostInfo struct {
	Hostname     string `json:"hostname"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	IP           string `json:"ip"`
	MAC          string `json:"mac"`
	CPUCores     uint32 `json:"cpu_cores"`
	MemTotalMB   uint64 `json:"mem_total_mb"`
	DiskTotalGB  uint64 `json:"disk_total_gb"`
}

// RegisterRequest 注册请求（POST /client/register）
type RegisterRequest struct {
	Hostname      string `json:"hostname"`
	OSInfo        string `json:"os_info"`
	Arch          string `json:"arch"`
	IP            string `json:"ip"`
	MAC           string `json:"mac"`
	CPUCores      uint32 `json:"cpu_cores"`
	MemTotalMB    uint64 `json:"mem_total_mb"`
	DiskTotalGB   uint64 `json:"disk_total_gb"`
	ClientVersion string `json:"client_version"`
}

// RegisterResult 注册结果
type RegisterResult struct {
	RegisterID string `json:"register_id"`
	Status     string `json:"status"` // pending / approved
	ServerID   string `json:"server_id,omitempty"`
	Message    string `json:"message"`
}

// AuthStatus 认证状态查询结果（GET /client/auth/status）
type AuthStatus struct {
	RegisterID string `json:"register_id"`
	Status     string `json:"status"` // pending / approved / rejected
	ServerID   string `json:"server_id,omitempty"`
	Message    string `json:"message"`
}

// CurrentTask 当前任务状态（心跳上报）
type CurrentTask struct {
	TaskID      string  `json:"task_id"`
	TaskName    string  `json:"task_name"`
	ProcessName string  `json:"process_name"`
	ElapsedSec  int64   `json:"elapsed_sec"`
	State       string  `json:"state"` // running / paused / stopped / completed / error
	CPUUsage    float64 `json:"cpu_usage"`
	MemUsage    float64 `json:"mem_usage"`
	PID         int     `json:"pid"`
}

// StatusReport 状态/心跳上报（POST /client/status）
type StatusReport struct {
	Online        bool          `json:"online"`
	CPUUsage      float64       `json:"cpu_usage"`
	MemUsage      float64       `json:"mem_usage"`
	DiskUsage     float64       `json:"disk_usage"`
	LoadStatus    string        `json:"load_status"` // normal / overloaded / paused
	CurrentTask   *CurrentTask  `json:"current_task,omitempty"`
	ClientVersion string        `json:"client_version"`
	Timestamp     int64         `json:"timestamp"`

	// 扩展指标（可选）
	UptimeSeconds int64   `json:"uptime_seconds"`
	NetRxBytes    int64   `json:"net_rx_bytes"`
	NetTxBytes    int64   `json:"net_tx_bytes"`
	Load1m        float64 `json:"load_1m"`
	Load5m        float64 `json:"load_5m"`
	Load15m       float64 `json:"load_15m"`
	ProcessCount  int     `json:"process_count"`
}

// StatusResult 状态上报响应
type StatusResult struct {
	Ack          bool           `json:"ack"`
	ConfigUpdate *ConfigUpdate  `json:"config_update,omitempty"`
}

// ConfigUpdate 服务端下发的配置更新
type ConfigUpdate struct {
	SampleInterval    *int `json:"sample_interval,omitempty"`
	CheckTime         *int `json:"check_time,omitempty"`
	HeartbeatInterval *int `json:"heartbeat_interval,omitempty"`
	CPUHigh           *int `json:"cpu_high,omitempty"`
	CPULow            *int `json:"cpu_low,omitempty"`
	MemHigh           *int `json:"mem_high,omitempty"`
	MemLow            *int `json:"mem_low,omitempty"`
	OverloadConfirm   *int `json:"overload_confirm,omitempty"`
	RecoveryConfirm   *int `json:"recovery_confirm,omitempty"`
	AvgWindow         *int `json:"avg_window,omitempty"`
}

// LoadStatus 负载状态
type LoadStatus string

const (
	LoadNormal     LoadStatus = "normal"
	LoadOverloaded LoadStatus = "overloaded"
	LoadPaused     LoadStatus = "paused"
)

// TaskState 任务生命周期状态
type TaskState string

const (
	TaskIdle      TaskState = "idle"
	TaskStarting  TaskState = "starting"
	TaskRunning   TaskState = "running"
	TaskPaused    TaskState = "paused"
	TaskStopping  TaskState = "stopping"
	TaskFinished  TaskState = "finished"
	TaskError     TaskState = "error"
)
