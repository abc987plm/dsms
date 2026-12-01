package model

import "time"

// AuthRequest 认证审批
type AuthRequest struct {
	ID            int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	RegisterID    string     `gorm:"size:40;notNull;uniqueIndex:uk_register_id" json:"register_id"`
	Hostname      string     `gorm:"size:128;notNull" json:"hostname"`
	OSInfo        *string    `gorm:"size:128;column:os_info" json:"os_info,omitempty"`
	Arch          *string    `gorm:"size:16" json:"arch,omitempty"`
	IP            *string    `gorm:"size:45" json:"ip,omitempty"`
	MAC           *string    `gorm:"size:32;index:idx_mac_status,priority:1" json:"mac,omitempty"`
	CPUCores      *int       `gorm:"column:cpu_cores" json:"cpu_cores,omitempty"`
	MemTotalMB    *int64     `gorm:"column:mem_total_mb" json:"mem_total_mb,omitempty"`
	DiskTotalGB   *int       `gorm:"column:disk_total_gb" json:"disk_total_gb,omitempty"`
	ClientVersion *string    `gorm:"size:32" json:"client_version,omitempty"`
	Status        string     `gorm:"size:16;notNull;default:pending;index:idx_status" json:"status"` // pending/approved/rejected/expired
	ServerID      *string    `gorm:"size:40" json:"server_id,omitempty"`
	RejectReason  *string    `gorm:"type:text" json:"reject_reason,omitempty"`
	ApprovedBy    *int64     `json:"approved_by,omitempty"`
	ApprovedAt    *time.Time `json:"approved_at,omitempty"`
	CreatedAt     time.Time  `gorm:"notNull;default:CURRENT_TIMESTAMP;index:idx_created" json:"created_at"`
}

func (AuthRequest) TableName() string { return "auth_requests" }

// AuditLog 审计日志
type AuditLog struct {
	ID         int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID     *int64    `gorm:"index:idx_user" json:"user_id,omitempty"`
	Username   *string   `gorm:"size:64" json:"username,omitempty"`
	Action     string    `gorm:"size:32;notNull;index:idx_action" json:"action"`
	TargetType *string   `gorm:"size:32;index:idx_target,priority:1" json:"target_type,omitempty"`
	TargetID   *string   `gorm:"size:40;index:idx_target,priority:2" json:"target_id,omitempty"`
	TargetName *string   `gorm:"size:128" json:"target_name,omitempty"`
	Detail     *string   `gorm:"type:text" json:"detail,omitempty"`
	SourceIP   *string   `gorm:"size:45" json:"source_ip,omitempty"`
	UserAgent  *string   `gorm:"size:256" json:"user_agent,omitempty"`
	RequestID  *string   `gorm:"size:64" json:"request_id,omitempty"`
	CreatedAt  time.Time `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"created_at"`
}

func (AuditLog) TableName() string { return "audit_logs" }

// Alert 告警记录
type Alert struct {
	ID           int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	AlertType    string     `gorm:"size:32;notNull;index:idx_type" json:"alert_type"`
	ServerID     *string    `gorm:"size:40;index:idx_server" json:"server_id,omitempty"`
	Metric       *string    `gorm:"size:32" json:"metric,omitempty"`
	Value        *string    `gorm:"size:64" json:"value,omitempty"`
	Threshold    *string    `gorm:"size:64" json:"threshold,omitempty"`
	Severity     string     `gorm:"size:16;notNull;default:warning" json:"severity"`
	Message      *string    `gorm:"type:text" json:"message,omitempty"`
	Acknowledged int8       `gorm:"notNull;default:0" json:"acknowledged"`
	AckedBy      *int64     `json:"acked_by,omitempty"`
	AckedAt      *time.Time `json:"acked_at,omitempty"`
	CreatedAt    time.Time  `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"created_at"`
}

func (Alert) TableName() string { return "alerts" }

// SysConfig 系统配置
type SysConfig struct {
	ID          int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	ConfigKey   string    `gorm:"size:64;notNull;uniqueIndex:uk_config_key" json:"config_key"`
	ConfigValue *string   `gorm:"type:text" json:"config_value,omitempty"`
	Description *string   `gorm:"size:255" json:"description,omitempty"`
	UpdatedBy   *int64    `json:"updated_by,omitempty"`
	CreatedAt   time.Time `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt   time.Time `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"updated_at"`
}

func (SysConfig) TableName() string { return "sys_configs" }
