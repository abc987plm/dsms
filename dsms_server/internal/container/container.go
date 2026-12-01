package container

import (
	appConfig "dsms-server/internal/config"
	"dsms-server/internal/controller/admin"
	"dsms-server/internal/controller/client"
	"dsms-server/internal/dao/cache"
	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/dao/tsdb"
	"dsms-server/internal/initialize"
	appJWT "dsms-server/internal/pkg/jwt"
	"dsms-server/internal/service"
)

// Container 依赖注入容器，持有所有 DAO、Service、Controller 实例
type Container struct {
	// DAOs
	UserDAO    *mysql.UserDAO
	AuthDAO    *mysql.AuthDAO
	ServerDAO  *mysql.ServerDAO
	TaskDAO    *mysql.TaskDAO
	PackageDAO *mysql.PackageDAO
	AuditDAO   *mysql.AuditDAO
	ConfigDAO  *mysql.ConfigDAO
	AlertDAO   *mysql.AlertDAO
	InstallDAO *mysql.InstallDAO
	TSDB       *tsdb.DAO
	Cache      *cache.RedisCache

	// JWT Manager
	JWTMgr *appJWT.Manager

	// 安全策略与限流配置（供中间件/服务使用）
	Security  appConfig.SecurityConfig
	RateLimit appConfig.RateLimitConfig

	// Services
	AuthSvc         *service.AuthService
	ServerSvc       *service.ServerService
	TaskSvc         *service.TaskService
	PackageSvc      *service.PackageService
	ClientSvc       *service.ClientService
	AuditSvc        *service.AuditService
	UserSvc         *service.UserService
	ConfigSvc       *service.ConfigService
	MonitorSvc      *service.MonitorService
	BrandingSvc     *service.BrandingService
	InstallSvc      *service.InstallService
	BatchInstallSvc *service.BatchInstallService

	// Controllers (Admin)
	AdminAuthCtrl         *admin.AuthController
	AdminServerCtrl       *admin.ServerController
	AdminTaskCtrl         *admin.TaskController
	AdminPackageCtrl      *admin.PackageController
	AdminAuditCtrl        *admin.AuditController
	AdminUserCtrl         *admin.UserController
	AdminRoleCtrl         *admin.RoleController
	AdminConfigCtrl       *admin.ConfigController
	AdminMonitorCtrl      *admin.MonitorController
	AdminBrandingCtrl     *admin.BrandingController
	AdminInstallCtrl      *admin.InstallController
	AdminBatchInstallCtrl *admin.BatchInstallController

	// Controllers (Client)
	ClientAuthCtrl    *client.AuthController
	ClientTaskCtrl    *client.TaskController
	ClientStatusCtrl  *client.StatusController
	ClientPackageCtrl *client.PackageController
}

// New 创建并初始化容器
// 依赖 initialize.DB / initialize.RDB / initialize.TDengineDB 已在 main.go 中初始化
func New(cfg *appConfig.Config) *Container {
	// JWT Manager
	jwtMgr := appJWT.NewManager(
		cfg.JWT.Secret,
		cfg.JWT.AccessTTL,
		cfg.JWT.RefreshTTL,
		cfg.JWT.Issuer,
	)

	// DAOs
	userDAO := mysql.NewUserDAO(initialize.DB)
	authDAO := mysql.NewAuthDAO(initialize.DB)
	serverDAO := mysql.NewServerDAO(initialize.DB)
	taskDAO := mysql.NewTaskDAO(initialize.DB)
	packageDAO := mysql.NewPackageDAO(initialize.DB)
	auditDAO := mysql.NewAuditDAO(initialize.DB)
	configDAO := mysql.NewConfigDAO(initialize.DB)
	alertDAO := mysql.NewAlertDAO(initialize.DB)
	installDAO := mysql.NewInstallDAO(initialize.DB)
	rc := cache.NewRedisCache(initialize.RDB)
	td := tsdb.NewDAO(initialize.TDengineDB)

	// Services
	authSvc := service.NewAuthService(userDAO, authDAO, serverDAO, configDAO, installDAO, rc, jwtMgr, initialize.DB, cfg.Security)
	serverSvc := service.NewServerService(serverDAO, taskDAO, rc, initialize.DB)
	taskSvc := service.NewTaskService(taskDAO, serverDAO, rc, initialize.DB)
	packageSvc := service.NewPackageService(packageDAO, cfg.Storage.PackageDir, cfg.Storage.MaxUploadSizeMB)
	clientSvc := service.NewClientService(serverDAO, taskDAO, packageDAO, rc, td, initialize.DB)
	auditSvc := service.NewAuditService(auditDAO)
	userSvc := service.NewUserService(userDAO, initialize.DB, cfg.Security.PasswordPolicy)
	configSvc := service.NewConfigService(configDAO, initialize.DB)
	monitorSvc := service.NewMonitorService(serverDAO, taskDAO, alertDAO, rc, td)
	brandingSvc := service.NewBrandingService()
	installSvc := service.NewInstallService("static/client/packages")
	batchInstallSvc := service.NewBatchInstallService(installDAO, rc, cfg.Install, cfg.JWT.Secret)

	// Controllers
	adminAuthCtrl := admin.NewAuthController(authSvc)
	adminServerCtrl := admin.NewServerController(serverSvc)
	adminTaskCtrl := admin.NewTaskController(taskSvc)
	adminPackageCtrl := admin.NewPackageController(packageSvc)
	adminAuditCtrl := admin.NewAuditController(auditSvc)
	adminUserCtrl := admin.NewUserController(userSvc)
	adminRoleCtrl := admin.NewRoleController(userSvc)
	adminConfigCtrl := admin.NewConfigController(configSvc)
	adminMonitorCtrl := admin.NewMonitorController(monitorSvc)
	adminBrandingCtrl := admin.NewBrandingController(brandingSvc)
	adminInstallCtrl := admin.NewInstallController(installSvc, cfg.Install.ServerURL)
	adminBatchInstallCtrl := admin.NewBatchInstallController(batchInstallSvc, cfg.Storage.MaxUploadSizeMB, cfg.Install.ServerURL)

	clientAuthCtrl := client.NewAuthController(authSvc)
	clientTaskCtrl := client.NewTaskController(clientSvc)
	clientStatusCtrl := client.NewStatusController(clientSvc)
	clientPackageCtrl := client.NewPackageController(clientSvc)

	return &Container{
		UserDAO:               userDAO,
		AuthDAO:               authDAO,
		ServerDAO:             serverDAO,
		TaskDAO:               taskDAO,
		PackageDAO:            packageDAO,
		AuditDAO:              auditDAO,
		ConfigDAO:             configDAO,
		AlertDAO:              alertDAO,
		InstallDAO:            installDAO,
		TSDB:                  td,
		Cache:                 rc,
		JWTMgr:                jwtMgr,
		Security:              cfg.Security,
		RateLimit:             cfg.RateLimit,
		AuthSvc:               authSvc,
		ServerSvc:             serverSvc,
		TaskSvc:               taskSvc,
		PackageSvc:            packageSvc,
		ClientSvc:             clientSvc,
		AuditSvc:              auditSvc,
		UserSvc:               userSvc,
		ConfigSvc:             configSvc,
		MonitorSvc:            monitorSvc,
		BrandingSvc:           brandingSvc,
		InstallSvc:            installSvc,
		BatchInstallSvc:       batchInstallSvc,
		AdminAuthCtrl:         adminAuthCtrl,
		AdminServerCtrl:       adminServerCtrl,
		AdminTaskCtrl:         adminTaskCtrl,
		AdminPackageCtrl:      adminPackageCtrl,
		AdminAuditCtrl:        adminAuditCtrl,
		AdminUserCtrl:         adminUserCtrl,
		AdminRoleCtrl:         adminRoleCtrl,
		AdminConfigCtrl:       adminConfigCtrl,
		AdminMonitorCtrl:      adminMonitorCtrl,
		AdminBrandingCtrl:     adminBrandingCtrl,
		AdminInstallCtrl:      adminInstallCtrl,
		AdminBatchInstallCtrl: adminBatchInstallCtrl,
		ClientAuthCtrl:        clientAuthCtrl,
		ClientTaskCtrl:        clientTaskCtrl,
		ClientStatusCtrl:      clientStatusCtrl,
		ClientPackageCtrl:     clientPackageCtrl,
	}
}
