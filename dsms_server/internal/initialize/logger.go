package initialize

import (
	"fmt"

	"go.uber.org/zap"

	appConfig "dsms-server/internal/config"
	appLog "dsms-server/internal/pkg/logger"
)

func InitLogger(cfg appConfig.LogConfig) error {
	err := appLog.Init(appLog.Config{
		Level:      cfg.Level,
		Dir:        cfg.Dir,
		Filename:   cfg.Filename,
		MaxSizeMB:  cfg.MaxSizeMB,
		MaxBackups: cfg.MaxBackups,
		MaxAgeDays: cfg.MaxAgeDays,
	})
	if err != nil {
		return fmt.Errorf("failed to init logger: %w", err)
	}

	appLog.Logger.Info("Logger initialized",
		zap.String("level", cfg.Level),
		zap.String("dir", cfg.Dir),
	)
	return nil
}
