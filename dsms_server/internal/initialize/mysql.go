package initialize

import (
	"fmt"
	"log"
	"os"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	appConfig "dsms-server/internal/config"
	appLog "dsms-server/internal/pkg/logger"
)

var DB *gorm.DB

func InitMySQL(cfg appConfig.MySQLConfig) error {
	logLevel := logger.Warn
	if cfg.LogLevel == "info" {
		logLevel = logger.Info
	} else if cfg.LogLevel == "silent" {
		logLevel = logger.Silent
	} else if cfg.LogLevel == "error" {
		logLevel = logger.Error
	}

	db, err := gorm.Open(mysql.Open(cfg.DSN()), &gorm.Config{
		// Colorful=false：journald 会把 ANSI 颜色码渲染成 "[1B blob data]"
		// IgnoreRecordNotFoundError=true：未绑定服务器轮询 /client/task 时 First() 查不到绑定是正常路径
		Logger: logger.New(
			log.New(os.Stdout, "\r\n", log.LstdFlags),
			logger.Config{
				SlowThreshold:             200 * time.Millisecond,
				LogLevel:                  logLevel,
				IgnoreRecordNotFoundError: true,
				Colorful:                  false,
			},
		),
	})
	if err != nil {
		return fmt.Errorf("failed to connect MySQL: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("failed to get sql.DB: %w", err)
	}
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)

	DB = db
	if appLog.Logger != nil {
		appLog.Logger.Info("MySQL connected",
			zap.String("host", cfg.Host),
			zap.Int("port", cfg.Port),
			zap.String("database", cfg.Database),
		)
	} else {
		log.Printf("[MySQL] connected to %s:%d/%s", cfg.Host, cfg.Port, cfg.Database)
	}
	return nil
}

func CloseMySQL() {
	if DB != nil {
		sqlDB, _ := DB.DB()
		if sqlDB != nil {
			sqlDB.Close()
		}
	}
}
