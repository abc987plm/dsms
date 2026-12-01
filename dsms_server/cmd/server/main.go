package main

// DSMS 分布式统一调度管理系统 —— 服务端 API 文档
//
//	@title          DSMS API
//	@version        1.0.0
//	@description    分布式统一调度管理系统（DSMS）服务端 OpenAPI 文档。
//	@description    ｜ **认证方式**：调用受保护接口需在请求头携带 `Authorization: Bearer <access_token>`（登录接口返回）。
//	@description    ｜ **数据范围**：`group_ids` 为当前用户可见的服务器组范围，`[-1]` 表示全量（内置角色），空表示无任何组数据（最小权限）。
//	@termsOfService http://swagger.io/terms/
//
//	@contact.name   DSMS Team
//	@contact.email  dev@dsms.local
//
//	@license.name   Apache 2.0
//	@license.url    http://www.apache.org/licenses/LICENSE-2.0.html
//
//	@host           localhost:8080
//	@BasePath       /api/v1
//	@schemes        https http
//
//	@securityDefinitions.apikey BearerAuth
//	@in                         header
//	@name                       Authorization
//	@description                登录后获取的 JWT：`Bearer <access_token>`
import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	// TDengine driver — registers "taosRestful" sql driver via init() (REST, 纯 Go)
	_ "github.com/taosdata/driver-go/v3/taosRestful"
	"go.uber.org/zap"

	"dsms-server/internal/config"
	"dsms-server/internal/container"
	"dsms-server/internal/initialize"
	appLog "dsms-server/internal/pkg/logger"
	"dsms-server/internal/router"
)

// version 通过 -ldflags "-X main.version=..." 注入
var version = "dev"

func main() {
	configPath := flag.String("config", "", "path to config.yaml")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("dsms-server %s\n", version)
		os.Exit(0)
	}

	// 1. Load config
	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// 2. Init logger (first, so subsequent steps can log)
	if err := initialize.InitLogger(cfg.Log); err != nil {
		log.Fatalf("Failed to init logger: %v", err)
	}
	defer appLog.Sync()

	// 3. Init MySQL
	if err := initialize.InitMySQL(cfg.MySQL); err != nil {
		appLog.Logger.Fatal("Failed to init MySQL", zap.Error(err))
	}
	defer initialize.CloseMySQL()

	// 4. Init TDengine (non-fatal: system can run without monitoring)
	if err := initialize.InitTDengine(cfg.TDengine); err != nil {
		appLog.Logger.Warn("Failed to init TDengine, monitoring disabled", zap.Error(err))
	}
	defer initialize.CloseTDengine()

	// 5. Init Redis
	if err := initialize.InitRedis(cfg.Redis); err != nil {
		appLog.Logger.Fatal("Failed to init Redis", zap.Error(err))
	}
	defer initialize.CloseRedis()

	// 6. Run migrations (AutoMigrate + seed data)
	if err := initialize.RunMigrations(cfg.Storage); err != nil {
		appLog.Logger.Warn("Migration warning", zap.Error(err))
	}

	// 7. Create DI container
	c := container.New(cfg)

	// 8. Setup router
	r := router.Setup(cfg.Server, c)

	// 9. Start HTTP server
	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	srv := &http.Server{
		Addr:         addr,
		Handler:      r,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
	}

	go func() {
		if cfg.Server.TLS.Enabled {
			if cfg.Server.TLS.CertFile == "" || cfg.Server.TLS.KeyFile == "" {
				appLog.Logger.Fatal("TLS enabled but cert_file/key_file not configured",
					zap.String("cert_file", cfg.Server.TLS.CertFile),
					zap.String("key_file", cfg.Server.TLS.KeyFile))
			}
			appLog.Logger.Info("DSMS Server starting with TLS",
				zap.String("addr", addr),
				zap.String("cert", cfg.Server.TLS.CertFile),
				zap.String("key", cfg.Server.TLS.KeyFile),
			)
			if err := srv.ListenAndServeTLS(cfg.Server.TLS.CertFile, cfg.Server.TLS.KeyFile); err != nil && err != http.ErrServerClosed {
				appLog.Logger.Fatal("Server failed", zap.Error(err))
			}
		} else {
			appLog.Logger.Info("DSMS Server starting", zap.String("addr", addr))
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				appLog.Logger.Fatal("Server failed", zap.Error(err))
			}
		}
	}()

	// 10. Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	appLog.Logger.Info("Shutting down server...")
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		appLog.Logger.Fatal("Server forced to shutdown", zap.Error(err))
	}

	appLog.Logger.Info("Server exited gracefully")
}
