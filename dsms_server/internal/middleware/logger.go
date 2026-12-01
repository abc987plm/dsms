package middleware

import (
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	appLog "dsms-server/internal/pkg/logger"
)

func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		query := c.Request.URL.RawQuery

		c.Next()

		if appLog.Logger == nil {
			return
		}

		latency := time.Since(start)
		fields := []zap.Field{
			zap.String("method", c.Request.Method),
			zap.String("path", path),
			zap.String("query", query),
			zap.Int("status", c.Writer.Status()),
			zap.Int64("latency_ms", latency.Milliseconds()),
			zap.String("client_ip", c.ClientIP()),
			zap.String("request_id", c.GetString("RequestID")),
		}

		if len(c.Errors) > 0 {
			for _, e := range c.Errors {
				appLog.Logger.Error("request error", append(fields, zap.String("error", e.Err.Error()))...)
			}
			return
		}

		if c.Writer.Status() >= 500 {
			appLog.Logger.Error("request completed", fields...)
		} else if c.Writer.Status() >= 400 {
			appLog.Logger.Warn("request completed", fields...)
		} else {
			appLog.Logger.Info("request completed", fields...)
		}
	}
}
