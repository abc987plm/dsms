package model

import (
	"time"

	"gorm.io/gorm"
)

// TaskPackage 任务二进制包
type TaskPackage struct {
	ID          int64          `gorm:"primaryKey;autoIncrement" json:"id"`
	PackageName string         `gorm:"size:64;notNull;index:idx_pkg_name" json:"package_name"`
	Version     string         `gorm:"size:32;notNull" json:"version"`
	Source      string         `gorm:"size:16;notNull;default:external" json:"source"` // builtin/external
	OSArch      string         `gorm:"size:16;notNull;column:os_arch" json:"os_arch"`
	FilePath    string         `gorm:"size:256;notNull;column:file_path" json:"file_path"`
	FileSize    int64          `gorm:"notNull;default:0" json:"file_size"`
	SHA256      string         `gorm:"size:64;notNull" json:"sha256"`
	Description *string        `gorm:"type:text" json:"description,omitempty"`
	IsLatest    int8           `gorm:"notNull;default:0" json:"is_latest"`
	UploadedBy  *int64         `json:"uploaded_by,omitempty"`
	UploadedAt  time.Time      `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"uploaded_at"`
	CreatedAt   time.Time      `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt   time.Time      `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"index:idx_deleted" json:"deleted_at,omitempty"`
}

func (TaskPackage) TableName() string { return "task_packages" }

// Task 任务定义
type Task struct {
	ID          int64          `gorm:"primaryKey;autoIncrement" json:"id"`
	TaskID      string         `gorm:"size:32;notNull;uniqueIndex:uk_task_id" json:"task_id"`
	TaskName    string         `gorm:"size:128;notNull;uniqueIndex:uk_task_name" json:"task_name"`
	PackageID   *int64         `gorm:"index:idx_package" json:"package_id,omitempty"`
	ProcessName string         `gorm:"size:64;notNull" json:"process_name"`
	CPUMin      int            `gorm:"notNull" json:"cpu_min"`
	CPUMax      int            `gorm:"notNull" json:"cpu_max"`
	MemMin      int            `gorm:"notNull" json:"mem_min"`
	MemMax      int            `gorm:"notNull" json:"mem_max"`
	Duration    int            `gorm:"notNull" json:"duration"`         // 秒
	Status      int8           `gorm:"notNull;default:1" json:"status"` // 1启用 0禁用 2暂停
	RunStart    *string        `gorm:"size:5;column:run_start" json:"run_start,omitempty"` // 每日运行开始时间 "HH:MM"，空=全天
	RunEnd      *string        `gorm:"size:5;column:run_end" json:"run_end,omitempty"`   // 每日运行结束时间 "HH:MM"，空=全天
	Args        *string        `gorm:"type:text" json:"args,omitempty"` // JSON 数组字符串，如 ["-mem","45"]
	Env         *string        `gorm:"type:text" json:"env,omitempty"`  // JSON 对象字符串，如 {"KEY":"VALUE"}
	Description *string        `gorm:"type:text" json:"description,omitempty"`
	CreatedBy   *int64         `json:"created_by,omitempty"`
	CreatedAt   time.Time      `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt   time.Time      `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"index:idx_deleted" json:"deleted_at,omitempty"`
}

func (Task) TableName() string { return "tasks" }

// TaskBinding 任务-服务器绑定
type TaskBinding struct {
	ID         int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TaskID     string    `gorm:"size:32;notNull;uniqueIndex:uk_task_server,priority:1;index:idx_task" json:"task_id"`
	ServerID   string    `gorm:"size:40;notNull;uniqueIndex:uk_task_server,priority:2;uniqueIndex:uk_server_task" json:"server_id"` // 单设备单任务约束
	BindStatus int8      `gorm:"notNull;default:0;index:idx_bind_status" json:"bind_status"`                                        // 0=pending 1=completed
	BoundAt    time.Time `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"bound_at"`
	BoundBy    *int64    `json:"bound_by,omitempty"`
}

func (TaskBinding) TableName() string { return "task_bindings" }
