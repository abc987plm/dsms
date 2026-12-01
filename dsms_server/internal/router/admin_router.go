package router

import (
	"github.com/gin-gonic/gin"

	"dsms-server/internal/container"
	adminCtrl "dsms-server/internal/controller/admin"
	"dsms-server/internal/middleware"
)

func RegisterAdminRoutes(r *gin.RouterGroup, c *container.Container) {
	admin := r.Group("/admin")
	admin.Use(middleware.RequestID())
	admin.Use(middleware.Recovery())
	admin.Use(middleware.CORS())
	// 审计中间件：自动记录所有写操作（含登录尝试，密码字段已脱敏）
	admin.Use(middleware.Audit(c.AuditDAO))
	// 全局管理 API 限流（按 IP，防滥用）
	admin.Use(middleware.AdminRateLimit(c.Cache, c.RateLimit.AdminAPIPerMin))

	// Health (public)
	admin.GET("/health", adminCtrl.Health)

	// Auth: public routes (no JWT required)
	authPub := admin.Group("/auth")
	authPub.Use(middleware.LoginRateLimit(c.Cache, 30)) // 登录接口独立限流（30次/分/IP）
	{
		authPub.POST("/login", c.AdminAuthCtrl.Login)
		authPub.POST("/refresh", c.AdminAuthCtrl.RefreshToken)
	}

	// Auth: protected routes (JWT required)
	authProt := admin.Group("/auth")
	authProt.Use(middleware.JWTAuth(c.JWTMgr, c.Cache))
	{
		authProt.POST("/logout", c.AdminAuthCtrl.Logout)
		// 修改自己的密码（无需特定权限，所有登录用户可用）
		authProt.POST("/change-password", c.AdminAuthCtrl.ChangePassword)
		authProt.GET("/approvals",
			middleware.RequirePermissions("auth:view"),
			c.AdminAuthCtrl.ListApprovals)
		authProt.POST("/approve",
			middleware.RequirePermissions("auth:approve"),
			c.AdminAuthCtrl.Approve)
		authProt.POST("/approve-batch",
			middleware.RequirePermissions("auth:approve"),
			c.AdminAuthCtrl.ApproveBatch)
		authProt.POST("/reject",
			middleware.RequirePermissions("auth:approve"),
			c.AdminAuthCtrl.Reject)
		authProt.POST("/reject-batch",
			middleware.RequirePermissions("auth:approve"),
			c.AdminAuthCtrl.RejectBatch)
		authProt.POST("/revoke",
			middleware.RequirePermissions("auth:approve"),
			c.AdminAuthCtrl.Revoke)
	}

	// ===== ST03: Server management (JWT + RBAC) =====
	servers := admin.Group("/servers")
	servers.Use(middleware.JWTAuth(c.JWTMgr, c.Cache))
	{
		servers.GET("",
			middleware.RequirePermissions("server:view"),
			c.AdminServerCtrl.ListServers)
		servers.GET("/groups/list",
			middleware.RequirePermissions("server:view"),
			c.AdminServerCtrl.ListGroups)
		servers.POST("/groups/create",
			middleware.RequirePermissions("server:edit"),
			c.AdminServerCtrl.CreateGroup)
		servers.PUT("/groups/:id",
			middleware.RequirePermissions("server:edit"),
			c.AdminServerCtrl.UpdateGroup)
		servers.DELETE("/groups/:id",
			middleware.RequirePermissions("server:delete"),
			c.AdminServerCtrl.DeleteGroup)
		servers.POST("",
			middleware.RequirePermissions("server:create"),
			c.AdminServerCtrl.CreateServer)
		servers.POST("/group-batch",
			middleware.RequirePermissions("server:edit"),
			c.AdminServerCtrl.BatchSetGroup)
		servers.GET("/:server_id",
			middleware.RequirePermissions("server:view"),
			c.AdminServerCtrl.GetServer)
		servers.PUT("/:server_id",
			middleware.RequirePermissions("server:edit"),
			c.AdminServerCtrl.UpdateServer)
		servers.DELETE("/:server_id",
			middleware.RequirePermissions("server:delete"),
			c.AdminServerCtrl.DeleteServer)
	}

	// ===== ST03: Task management (JWT + RBAC) =====
	tasks := admin.Group("/tasks")
	tasks.Use(middleware.JWTAuth(c.JWTMgr, c.Cache))
	{
		tasks.GET("",
			middleware.RequirePermissions("task:view"),
			c.AdminTaskCtrl.ListTasks)
		tasks.GET("/:task_id",
			middleware.RequirePermissions("task:view"),
			c.AdminTaskCtrl.GetTask)
		tasks.POST("",
			middleware.RequirePermissions("task:create"),
			c.AdminTaskCtrl.CreateTask)
		tasks.PUT("/:task_id",
			middleware.RequirePermissions("task:edit"),
			c.AdminTaskCtrl.UpdateTask)
		tasks.DELETE("/:task_id",
			middleware.RequirePermissions("task:delete"),
			c.AdminTaskCtrl.DeleteTask)
		tasks.POST("/:task_id/bind",
			middleware.RequirePermissions("task:bind"),
			c.AdminTaskCtrl.BindTask)
		tasks.POST("/:task_id/unbind",
			middleware.RequirePermissions("task:bind"),
			c.AdminTaskCtrl.UnbindTask)
		tasks.POST("/:task_id/pause",
			middleware.RequirePermissions("task:edit"),
			c.AdminTaskCtrl.PauseTask)
		tasks.POST("/:task_id/resume",
			middleware.RequirePermissions("task:edit"),
			c.AdminTaskCtrl.ResumeTask)
	}

	// ===== ST03: Package management (JWT + RBAC) =====
	packages := admin.Group("/packages")
	packages.Use(middleware.JWTAuth(c.JWTMgr, c.Cache))
	{
		packages.GET("",
			middleware.RequirePermissions("package:view"),
			c.AdminPackageCtrl.ListPackages)
		packages.GET("/:id",
			middleware.RequirePermissions("package:view"),
			c.AdminPackageCtrl.GetPackage)
		packages.POST("/upload",
			middleware.RequirePermissions("package:upload"),
			c.AdminPackageCtrl.UploadPackage)
		packages.DELETE("/:id",
			middleware.RequirePermissions("package:delete"),
			c.AdminPackageCtrl.DeletePackage)
	}

	// ===== ST04: Monitor (JWT + RBAC) =====
	monitor := admin.Group("/monitor")
	monitor.Use(middleware.JWTAuth(c.JWTMgr, c.Cache))
	{
		monitor.GET("/overview",
			middleware.RequirePermissions("monitor:view"),
			c.AdminMonitorCtrl.Overview)
		monitor.GET("/realtime",
			middleware.RequirePermissions("monitor:view"),
			c.AdminMonitorCtrl.RealtimeList)
		monitor.GET("/load-events",
			middleware.RequirePermissions("monitor:view"),
			c.AdminMonitorCtrl.LoadEvents)
		monitor.GET("/servers/:server_id/trend",
			middleware.RequirePermissions("monitor:view"),
			c.AdminMonitorCtrl.ServerTrend)
		monitor.GET("/groups/:group_id/trend",
			middleware.RequirePermissions("monitor:view"),
			c.AdminMonitorCtrl.GroupTrend)
		monitor.GET("/alerts",
			middleware.RequirePermissions("monitor:view"),
			c.AdminMonitorCtrl.ListAlerts)
		monitor.POST("/alerts/:id/ack",
			middleware.RequirePermissions("monitor:view"),
			c.AdminMonitorCtrl.AckAlert)
		monitor.GET("/task-executions",
			middleware.RequirePermissions("monitor:view"),
			c.AdminMonitorCtrl.TaskExecutions)
	}

	// ===== ST04: User management (JWT + RBAC) =====
	users := admin.Group("/users")
	users.Use(middleware.JWTAuth(c.JWTMgr, c.Cache))
	{
		users.GET("",
			middleware.RequirePermissions("user:view"),
			c.AdminUserCtrl.ListUsers)
		users.POST("",
			middleware.RequirePermissions("user:create"),
			c.AdminUserCtrl.CreateUser)
		users.PUT("/:id",
			middleware.RequirePermissions("user:edit"),
			c.AdminUserCtrl.UpdateUser)
		users.POST("/:id/reset-password",
			middleware.RequirePermissions("user:edit"),
			c.AdminUserCtrl.ResetPassword)
		users.DELETE("/:id",
			middleware.RequirePermissions("user:delete"),
			c.AdminUserCtrl.DeleteUser)
	}

	// ===== ST04: Role & permission management (JWT + RBAC) =====
	roles := admin.Group("/roles")
	roles.Use(middleware.JWTAuth(c.JWTMgr, c.Cache))
	{
		roles.GET("",
			middleware.RequirePermissions("role:view"),
			c.AdminRoleCtrl.ListRoles)
		roles.GET("/permissions",
			middleware.RequirePermissions("role:view"),
			c.AdminRoleCtrl.ListPermissions)
		roles.GET("/:id",
			middleware.RequirePermissions("role:view"),
			c.AdminRoleCtrl.GetRole)
		roles.POST("",
			middleware.RequirePermissions("role:manage"),
			c.AdminRoleCtrl.CreateRole)
		roles.PUT("/:id",
			middleware.RequirePermissions("role:manage"),
			c.AdminRoleCtrl.UpdateRole)
		roles.DELETE("/:id",
			middleware.RequirePermissions("role:manage"),
			c.AdminRoleCtrl.DeleteRole)
	}

	// ===== ST04: Audit log (JWT + RBAC) =====
	audit := admin.Group("/audit")
	audit.Use(middleware.JWTAuth(c.JWTMgr, c.Cache))
	{
		audit.GET("/logs",
			middleware.RequirePermissions("audit:view"),
			c.AdminAuditCtrl.ListLogs)
	}

	// ===== ST04: System config (JWT + RBAC) =====
	configs := admin.Group("/configs")
	configs.Use(middleware.JWTAuth(c.JWTMgr, c.Cache))
	{
		configs.GET("",
			middleware.RequirePermissions("config:view"),
			c.AdminConfigCtrl.ListConfigs)
		configs.PUT("/:key",
			middleware.RequirePermissions("config:edit"),
			c.AdminConfigCtrl.UpdateConfig)
		configs.DELETE("/:key",
			middleware.RequirePermissions("config:edit"),
			c.AdminConfigCtrl.DeleteConfig)
		// Branding image upload
		configs.POST("/branding/upload",
			middleware.RequirePermissions("config:edit"),
			c.AdminBrandingCtrl.UploadImage)
	}

	// ===== 批量安装客户端 (JWT + RBAC) =====
	installs := admin.Group("/installs")
	installs.Use(middleware.JWTAuth(c.JWTMgr, c.Cache))
	{
		// 下载 CSV 导入模板（含 BOM + 示例行）
		installs.GET("/template",
			middleware.RequirePermissions("install:view"),
			c.AdminBatchInstallCtrl.DownloadTemplate)
		// 解析导入文件（multipart 上传，仅返回预览，不含密码明文）
		installs.POST("/parse",
			middleware.RequirePermissions("install:manage"),
			c.AdminBatchInstallCtrl.ParseImportFile)
		// 创建并启动安装任务
		installs.POST("",
			middleware.RequirePermissions("install:manage"),
			c.AdminBatchInstallCtrl.CreateJob)
		// 任务分页列表
		installs.GET("",
			middleware.RequirePermissions("install:view"),
			c.AdminBatchInstallCtrl.ListJobs)
		// 任务详情 + 目标分页（?page&size&status）
		installs.GET("/:id",
			middleware.RequirePermissions("install:view"),
			c.AdminBatchInstallCtrl.GetJob)
		// 单个目标安装日志
		installs.GET("/:id/targets/:tid/log",
			middleware.RequirePermissions("install:view"),
			c.AdminBatchInstallCtrl.GetTargetLog)
		// 重试失败目标
		installs.POST("/:id/targets/:tid/retry",
			middleware.RequirePermissions("install:manage"),
			c.AdminBatchInstallCtrl.RetryTarget)
		// 删除任务（仅终态）
		installs.DELETE("/:id",
			middleware.RequirePermissions("install:manage"),
			c.AdminBatchInstallCtrl.DeleteJob)
	}
}
