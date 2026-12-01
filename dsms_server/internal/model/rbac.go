package model

import (
	"time"

	"gorm.io/gorm"
)

// User 系统用户
type User struct {
	ID            int64          `gorm:"primaryKey;autoIncrement" json:"id"`
	Username      string         `gorm:"size:64;notNull;uniqueIndex:uk_username" json:"username"`
	PasswordHash  string         `gorm:"size:128;notNull" json:"-"`
	Email         *string        `gorm:"size:128" json:"email,omitempty"`
	Status        int8           `gorm:"notNull;default:1" json:"status"` // 1启用 0禁用
	MustChangePwd int8           `gorm:"notNull;default:0" json:"must_change_pwd"`
	LastLoginAt   *time.Time     `json:"last_login_at,omitempty"`
	CreatedAt     time.Time      `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt     time.Time      `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"updated_at"`
	DeletedAt     gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`
}

func (User) TableName() string { return "users" }

// Role 角色
type Role struct {
	ID          int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	RoleName    string    `gorm:"size:64;notNull;uniqueIndex:uk_role_name" json:"role_name"`
	Description *string   `gorm:"size:255" json:"description,omitempty"`
	IsBuiltin   int8      `gorm:"notNull;default:0" json:"is_builtin"`
	CreatedAt   time.Time `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt   time.Time `gorm:"notNull;default:CURRENT_TIMESTAMP" json:"updated_at"`
}

func (Role) TableName() string { return "roles" }

// Permission 权限点
type Permission struct {
	ID            int64   `gorm:"primaryKey;autoIncrement" json:"id"`
	PermissionKey string  `gorm:"size:64;notNull;uniqueIndex:uk_perm_key" json:"permission_key"`
	Module        string  `gorm:"size:32;notNull;index:idx_module" json:"module"`
	Action        string  `gorm:"size:32;notNull" json:"action"`
	Description   *string `gorm:"size:255" json:"description,omitempty"`
}

func (Permission) TableName() string { return "permissions" }

// RolePermission 角色-权限关联
type RolePermission struct {
	RoleID       int64 `gorm:"primaryKey" json:"role_id"`
	PermissionID int64 `gorm:"primaryKey" json:"permission_id"`
}

func (RolePermission) TableName() string { return "role_permissions" }

// UserRole 用户-角色关联
type UserRole struct {
	UserID int64 `gorm:"primaryKey" json:"user_id"`
	RoleID int64 `gorm:"primaryKey" json:"role_id"`
}

func (UserRole) TableName() string { return "user_roles" }

// RoleServerGroup 角色-服务器组数据范围
type RoleServerGroup struct {
	RoleID  int64 `gorm:"primaryKey" json:"role_id"`
	GroupID int64 `gorm:"primaryKey" json:"group_id"`
}

func (RoleServerGroup) TableName() string { return "role_server_groups" }

// UserInfo 用户信息（含角色权限，用于 JWT 和前端）
type UserInfo struct {
	User        User     `json:"user"`
	Roles       []string `json:"roles"`
	Permissions []string `json:"permissions"`
	GroupIDs    []int64  `json:"group_ids"`
}
