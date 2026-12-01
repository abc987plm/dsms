package model

import "time"

// BatchInstallJob 批量安装任务
type BatchInstallJob struct {
	ID          int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	JobName     string     `gorm:"size:128;notNull" json:"job_name"`
	Total       int        `gorm:"notNull;default:0" json:"total"`
	Success     int        `gorm:"notNull;default:0" json:"success"`
	Failed      int        `gorm:"notNull;default:0" json:"failed"`
	Status      string     `gorm:"size:16;notNull;default:pending;index" json:"status"` // pending/running/completed/partial/failed
	AutoApprove int8       `gorm:"notNull;default:0" json:"auto_approve"`               // 1=注册自动审批
	CreatedBy   int64      `json:"created_by"`
	CreatedAt   time.Time  `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt   time.Time  `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"updated_at"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

// TableName 表名
func (BatchInstallJob) TableName() string { return "batch_install_jobs" }

// BatchInstallTarget 批量安装目标明细
type BatchInstallTarget struct {
	ID              int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	JobID           int64      `gorm:"notNull;index:idx_job" json:"job_id"`
	Hostname        string     `gorm:"size:128;notNull" json:"hostname"`
	OSType          string     `gorm:"size:16;notNull" json:"os_type"` // linux/windows
	IP              string     `gorm:"size:45;notNull;index" json:"ip"`
	Port            int        `gorm:"notNull" json:"port"`
	RemoteUser      string     `gorm:"size:64;notNull" json:"remote_user"`
	PasswordEnc     string     `gorm:"type:text" json:"-"`                            // AES-GCM 加密，json:"-" 永不序列化
	SudoPasswordEnc string     `gorm:"type:text" json:"-"`                            // 同上
	Status          string     `gorm:"size:16;notNull;default:pending" json:"status"` // pending/running/success/failed
	ErrorMsg        string     `gorm:"type:text" json:"error_msg,omitempty"`
	InstallLog      string     `gorm:"type:text" json:"-"`                 // 日志单独接口取
	ServerID        *string    `gorm:"size:40" json:"server_id,omitempty"` // 注册后回填
	StartedAt       *time.Time `json:"started_at,omitempty"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
	CreatedAt       time.Time  `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt       time.Time  `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"updated_at"`
}

// TableName 表名
func (BatchInstallTarget) TableName() string { return "batch_install_targets" }

// 批量安装任务/目标状态常量
const (
	InstallJobStatusPending   = "pending"
	InstallJobStatusRunning   = "running"
	InstallJobStatusCompleted = "completed"
	InstallJobStatusPartial   = "partial"
	InstallJobStatusFailed    = "failed"

	InstallTargetStatusPending = "pending"
	InstallTargetStatusRunning = "running"
	InstallTargetStatusSuccess = "success"
	InstallTargetStatusFailed  = "failed"
)

// OSType 常量
const (
	OSTypeLinux   = "linux"
	OSTypeWindows = "windows"
)
