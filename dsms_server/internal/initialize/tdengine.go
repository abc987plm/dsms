package initialize

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	"go.uber.org/zap"

	appConfig "dsms-server/internal/config"
	appLog "dsms-server/internal/pkg/logger"
)

var TDengineDB *sql.DB

func InitTDengine(cfg appConfig.TDengineConfig) error {
	dsn := cfg.DSN()
	db, err := sql.Open("taosRestful", dsn)
	if err != nil {
		return fmt.Errorf("failed to open TDengine: %w", err)
	}

	// 带超时的 Ping，避免 REST 端点不可用时无限挂起
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return fmt.Errorf("failed to ping TDengine: %w", err)
	}

	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)

	TDengineDB = db
	if appLog.Logger != nil {
		appLog.Logger.Info("TDengine connected",
			zap.String("host", cfg.Host),
			zap.Int("port", cfg.Port),
			zap.String("database", cfg.Database),
		)
	} else {
		log.Printf("[TDengine] connected to %s:%d/%s", cfg.Host, cfg.Port, cfg.Database)
	}
	return nil
}

func CloseTDengine() {
	if TDengineDB != nil {
		TDengineDB.Close()
	}
}
