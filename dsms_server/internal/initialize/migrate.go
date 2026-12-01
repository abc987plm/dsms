package initialize

import (
	"os"
	"path/filepath"

	"go.uber.org/zap"
	"gorm.io/gorm"

	appConfig "dsms-server/internal/config"
	"dsms-server/internal/model"
	"dsms-server/internal/pkg/crypto"
	appLog "dsms-server/internal/pkg/logger"
)

// RunMigrations 启动时自动迁移 + 种子数据
func RunMigrations(cfg appConfig.StorageConfig) error {
	// 1. 确保存储目录存在
	if err := EnsureDir(cfg.PackageDir); err != nil {
		return err
	}

	if DB == nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("DB not initialized, skipping migrations")
		}
		return nil
	}

	// 2. AutoMigrate 所有表（GORM 自动建表/加列）
	if err := autoMigrate(DB); err != nil {
		return err
	}

	// 3. 种子数据
	if err := seedData(DB); err != nil {
		return err
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("Migrations & seed completed")
	}
	return nil
}

// EnsureDir 递归创建目录
func EnsureDir(dir string) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0755); err != nil {
		return err
	}
	return os.MkdirAll(dir, 0755)
}

// autoMigrate GORM 自动建表
func autoMigrate(db *gorm.DB) error {
	models := []interface{}{
		&model.User{},
		&model.Role{},
		&model.Permission{},
		&model.RolePermission{},
		&model.UserRole{},
		&model.RoleServerGroup{},
		&model.ServerGroup{},
		&model.Server{},
		&model.AuthRequest{},
		&model.TaskPackage{},
		&model.Task{},
		&model.TaskBinding{},
		&model.AuditLog{},
		&model.Alert{},
		&model.SysConfig{},
		&model.BatchInstallJob{},
		&model.BatchInstallTarget{},
	}

	if err := db.AutoMigrate(models...); err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Error("AutoMigrate failed", zap.Error(err))
		}
		return err
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("AutoMigrate completed", zap.Int("tables", len(models)))
	}
	return nil
}

// seedData 初始化种子数据（幂等：已存在则跳过）
func seedData(db *gorm.DB) error {
	// 1. 超级管理员
	seedAdmin(db)

	// 2. 内置角色
	seedRoles(db)

	// 3. 权限点
	seedPermissions(db)

	// 4. 角色-权限关联
	seedRolePermissions(db)

	// 5. 用户-角色关联
	seedUserRoles(db)

	// 6. 默认服务器组
	seedServerGroup(db)

	// 7. 内置任务包
	seedBuiltinPackages(db)

	// 8. 系统配置
	seedSysConfigs(db)

	return nil
}

func seedAdmin(db *gorm.DB) {
	var user model.User
	if err := db.Where("username = ?", "admin").First(&user).Error; err == nil {
		return // 已存在
	}

	hash, _ := crypto.BcryptHash("admin123")
	admin := model.User{
		Username:      "admin",
		PasswordHash:  hash,
		Email:         strPtr("admin@dsms.local"),
		Status:        1,
		MustChangePwd: 1, // 首次登录强制改密
	}
	if err := db.Create(&admin).Error; err != nil {
		if appLog.Logger != nil {
			appLog.Logger.Warn("seed admin user failed", zap.Error(err))
		}
	} else if appLog.Logger != nil {
		appLog.Logger.Info("seeded admin user (password: admin123)")
	}
}

func seedRoles(db *gorm.DB) {
	roles := []model.Role{
		{RoleName: "super_admin", Description: strPtr("超级管理员（全部权限）"), IsBuiltin: 1},
		{RoleName: "admin", Description: strPtr("管理员（非敏感操作）"), IsBuiltin: 1},
		{RoleName: "viewer", Description: strPtr("只读用户"), IsBuiltin: 1},
	}
	for _, r := range roles {
		var existing model.Role
		if db.Where("role_name = ?", r.RoleName).First(&existing).Error != nil {
			db.Create(&r)
		}
	}
}

func seedPermissions(db *gorm.DB) {
	perms := []model.Permission{
		{PermissionKey: "server:view", Module: "server", Action: "view", Description: strPtr("查看服务器")},
		{PermissionKey: "server:create", Module: "server", Action: "create", Description: strPtr("手动添加服务器")},
		{PermissionKey: "server:edit", Module: "server", Action: "edit", Description: strPtr("编辑服务器")},
		{PermissionKey: "server:delete", Module: "server", Action: "delete", Description: strPtr("删除服务器")},
		{PermissionKey: "task:view", Module: "task", Action: "view", Description: strPtr("查看任务")},
		{PermissionKey: "task:create", Module: "task", Action: "create", Description: strPtr("创建任务")},
		{PermissionKey: "task:edit", Module: "task", Action: "edit", Description: strPtr("编辑任务")},
		{PermissionKey: "task:delete", Module: "task", Action: "delete", Description: strPtr("删除任务")},
		{PermissionKey: "task:bind", Module: "task", Action: "bind", Description: strPtr("任务绑定/解绑")},
		{PermissionKey: "auth:view", Module: "auth", Action: "view", Description: strPtr("查看认证审批")},
		{PermissionKey: "auth:approve", Module: "auth", Action: "approve", Description: strPtr("审批/驳回/吊销")},
		{PermissionKey: "package:view", Module: "package", Action: "view", Description: strPtr("查看二进制包")},
		{PermissionKey: "package:upload", Module: "package", Action: "upload", Description: strPtr("上传二进制包")},
		{PermissionKey: "package:delete", Module: "package", Action: "delete", Description: strPtr("删除二进制包")},
		{PermissionKey: "monitor:view", Module: "monitor", Action: "view", Description: strPtr("查看监控数据")},
		{PermissionKey: "user:view", Module: "user", Action: "view", Description: strPtr("查看用户")},
		{PermissionKey: "user:create", Module: "user", Action: "create", Description: strPtr("创建用户")},
		{PermissionKey: "user:edit", Module: "user", Action: "edit", Description: strPtr("编辑用户")},
		{PermissionKey: "user:delete", Module: "user", Action: "delete", Description: strPtr("删除用户")},
		{PermissionKey: "role:view", Module: "role", Action: "view", Description: strPtr("查看角色")},
		{PermissionKey: "role:manage", Module: "role", Action: "manage", Description: strPtr("管理角色权限")},
		{PermissionKey: "audit:view", Module: "audit", Action: "view", Description: strPtr("查看审计日志")},
		{PermissionKey: "config:view", Module: "config", Action: "view", Description: strPtr("查看系统配置")},
		{PermissionKey: "config:edit", Module: "config", Action: "edit", Description: strPtr("修改系统配置")},
		{PermissionKey: "install:view", Module: "install", Action: "view", Description: strPtr("查看批量安装任务")},
		{PermissionKey: "install:manage", Module: "install", Action: "manage", Description: strPtr("创建/重试/删除批量安装任务")},
	}
	for _, p := range perms {
		var existing model.Permission
		if db.Where("permission_key = ?", p.PermissionKey).First(&existing).Error != nil {
			db.Create(&p)
		}
	}
}

func seedRolePermissions(db *gorm.DB) {
	// super_admin: 所有权限
	var superAdmin model.Role
	var allPerms []model.Permission
	db.Where("role_name = ?", "super_admin").First(&superAdmin)
	db.Find(&allPerms)
	if superAdmin.ID > 0 {
		for _, p := range allPerms {
			var existing model.RolePermission
			if db.Where("role_id = ? AND permission_id = ?", superAdmin.ID, p.ID).First(&existing).Error != nil {
				db.Create(&model.RolePermission{RoleID: superAdmin.ID, PermissionID: p.ID})
			}
		}
	}

	// admin: 除 user:delete, config:edit, auth:approve 之外
	var adminRole model.Role
	db.Where("role_name = ?", "admin").First(&adminRole)
	if adminRole.ID > 0 {
		var adminPerms []model.Permission
		db.Where("permission_key NOT IN ?", []string{"user:delete", "config:edit", "auth:approve"}).Find(&adminPerms)
		for _, p := range adminPerms {
			var existing model.RolePermission
			if db.Where("role_id = ? AND permission_id = ?", adminRole.ID, p.ID).First(&existing).Error != nil {
				db.Create(&model.RolePermission{RoleID: adminRole.ID, PermissionID: p.ID})
			}
		}
	}

	// viewer: 仅 view 权限
	var viewerRole model.Role
	db.Where("role_name = ?", "viewer").First(&viewerRole)
	if viewerRole.ID > 0 {
		var viewPerms []model.Permission
		db.Where("action = ?", "view").Find(&viewPerms)
		for _, p := range viewPerms {
			var existing model.RolePermission
			if db.Where("role_id = ? AND permission_id = ?", viewerRole.ID, p.ID).First(&existing).Error != nil {
				db.Create(&model.RolePermission{RoleID: viewerRole.ID, PermissionID: p.ID})
			}
		}
	}
}

func seedUserRoles(db *gorm.DB) {
	var adminUser model.User
	var superAdmin model.Role
	db.Where("username = ?", "admin").First(&adminUser)
	db.Where("role_name = ?", "super_admin").First(&superAdmin)
	if adminUser.ID > 0 && superAdmin.ID > 0 {
		var existing model.UserRole
		if db.Where("user_id = ? AND role_id = ?", adminUser.ID, superAdmin.ID).First(&existing).Error != nil {
			db.Create(&model.UserRole{UserID: adminUser.ID, RoleID: superAdmin.ID})
		}
	}
}

func seedServerGroup(db *gorm.DB) {
	var existing model.ServerGroup
	if db.Where("group_name = ?", "default").First(&existing).Error == nil {
		return
	}
	db.Create(&model.ServerGroup{GroupName: "default", Description: strPtr("默认服务器组")})
}

func seedBuiltinPackages(db *gorm.DB) {
	packages := []model.TaskPackage{
		{PackageName: "dsms_agent", Version: "1.0.0", Source: "builtin", OSArch: "linux-arm64", FilePath: "/opt/dsms/packages/builtin/dsms_agent-1.0.0-linux-arm64", SHA256: "", IsLatest: 1, Description: strPtr("内置默认任务程序（ARM64）")},
		{PackageName: "dsms_agent", Version: "1.0.0", Source: "builtin", OSArch: "linux-amd64", FilePath: "/opt/dsms/packages/builtin/dsms_agent-1.0.0-linux-amd64", SHA256: "", IsLatest: 1, Description: strPtr("内置默认任务程序（AMD64）")},
		{PackageName: "dsms_agent", Version: "1.0.0", Source: "builtin", OSArch: "windows-amd64", FilePath: "/opt/dsms/packages/builtin/dsms_agent-1.0.0-windows-amd64", SHA256: "", IsLatest: 1, Description: strPtr("内置默认任务程序（Windows）")},
	}
	for _, p := range packages {
		var existing model.TaskPackage
		if db.Where("package_name = ? AND os_arch = ?", p.PackageName, p.OSArch).First(&existing).Error != nil {
			db.Create(&p)
		}
	}
}

func seedSysConfigs(db *gorm.DB) {
	configs := []model.SysConfig{
		{ConfigKey: "monitor.sample_interval", ConfigValue: strPtr("15"), Description: strPtr("监控采样间隔（秒）")},
		{ConfigKey: "monitor.online_threshold", ConfigValue: strPtr("30"), Description: strPtr("在线判定超时（分钟）")},
		{ConfigKey: "task.max_per_server", ConfigValue: strPtr("1"), Description: strPtr("单设备最大任务数")},
		{ConfigKey: "task.default_timeout", ConfigValue: strPtr("3600"), Description: strPtr("任务默认超时（秒）")},
		{ConfigKey: "auth.session_timeout_minutes", ConfigValue: strPtr("120"), Description: strPtr("用户登录超时时间（分钟，1-10080，修改后对新登录生效）")},
	}
	for _, c := range configs {
		var existing model.SysConfig
		if db.Where("config_key = ?", c.ConfigKey).First(&existing).Error != nil {
			db.Create(&c)
		}
	}
}

func strPtr(s string) *string {
	return &s
}
