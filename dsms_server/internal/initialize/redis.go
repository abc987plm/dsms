package initialize

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	appConfig "dsms-server/internal/config"
	appLog "dsms-server/internal/pkg/logger"
)

var RDB *redis.Client

func InitRedis(cfg appConfig.RedisConfig) error {
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Addr(),
		Password: cfg.Password,
		DB:       cfg.DB,
		PoolSize: cfg.PoolSize,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := rdb.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("failed to connect Redis: %w", err)
	}

	RDB = rdb
	if appLog.Logger != nil {
		appLog.Logger.Info("Redis connected", zap.String("addr", cfg.Addr()), zap.Int("db", cfg.DB))
	} else {
		log.Printf("[Redis] connected to %s, db=%d", cfg.Addr(), cfg.DB)
	}
	return nil
}

func CloseRedis() {
	if RDB != nil {
		RDB.Close()
	}
}
