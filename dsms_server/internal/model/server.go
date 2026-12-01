package model

import (
	"time"

	"gorm.io/gorm"
)

// ServerGroup 服务器组
type ServerGroup struct {
	ID          int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	GroupName   string    `gorm:"size:64;notNull;uniqueIndex:uk_group_name" json:"group_name"`
	Description *string   `gorm:"size:255" json:"description,omitempty"`
	CreatedAt   time.Time `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt   time.Time `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"updated_at"`
}

func (ServerGroup) TableName() string { return "server_groups" }

// Server 服务器设备
type Server struct {
	ID              int64          `gorm:"primaryKey;autoIncrement" json:"id"`
	ServerID        string         `gorm:"size:40;notNull;uniqueIndex:uk_server_id" json:"server_id"`
	Hostname        string         `gorm:"size:128;notNull" json:"hostname"`
	OSInfo          *string        `gorm:"size:128;column:os_info" json:"os_info,omitempty"`
	Arch            *string        `gorm:"size:16" json:"arch,omitempty"`
	IP              *string        `gorm:"size:45" json:"ip,omitempty"`
	MAC             *string        `gorm:"size:32;index:idx_mac" json:"mac,omitempty"`
	CPUCores        *int           `gorm:"column:cpu_cores" json:"cpu_cores,omitempty"`
	MemTotalMB      *int64         `gorm:"column:mem_total_mb" json:"mem_total_mb,omitempty"`
	DiskTotalGB     *int           `gorm:"column:disk_total_gb" json:"disk_total_gb,omitempty"`
	Description     *string        `gorm:"type:text" json:"description,omitempty"`
	Status          int8           `gorm:"notNull;default:1;index:idx_status" json:"status"` // 1启用 0禁用
	GroupID         *int64         `gorm:"index:idx_group" json:"group_id,omitempty"`
	LastHeartbeatAt *time.Time     `json:"last_heartbeat_at,omitempty"`
	ClientVersion   *string        `gorm:"size:32" json:"client_version,omitempty"`
	RegisteredAt    *time.Time     `json:"registered_at,omitempty"`
	ApprovedAt      *time.Time     `json:"approved_at,omitempty"`
	ApprovedBy      *int64         `json:"approved_by,omitempty"`
	CreatedAt       time.Time      `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt       time.Time      `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"updated_at"`
	DeletedAt       gorm.DeletedAt `gorm:"index:idx_deleted" json:"deleted_at,omitempty"`
}

func (Server) TableName() string { return "servers" }

// ServerStatusRedis Redis 中存储的在线状态
type ServerStatusRedis struct {
	ServerID   string  `json:"server_id"`
	Hostname   string  `json:"hostname"`
	Status     string  `json:"status"` // online/offline
	GroupID    int64   `json:"group_id"`
	CPUUsage   float64 `json:"cpu_usage"`
	MemUsage   float64 `json:"mem_usage"`
	DiskUsage  float64 `json:"disk_usage"`
	LoadStatus string  `json:"load_status"`
	LastBeatTS int64   `json:"last_beat_ts"`
	TaskID     string  `json:"task_id,omitempty"`
}
