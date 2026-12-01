package middleware

import (
	"net"
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	appLog "dsms-server/internal/pkg/logger"
	"dsms-server/internal/pkg/response"
)

func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				var brokenPipe bool
				if ne, ok := err.(*net.OpError); ok {
					brokenPipe = true
					_ = ne
				}

				stack := string(debug.Stack())
				if appLog.Logger != nil {
					if brokenPipe {
						appLog.Logger.Error("broken pipe", zap.Any("error", err))
					} else {
						appLog.Logger.Error("panic recovered",
							zap.Any("error", err),
							zap.String("stack", stack),
						)
					}
				}

				if brokenPipe {
					c.Abort()
					return
				}

				response.FailMessage(c, "SERVER_ERROR", "internal server error", http.StatusInternalServerError)
			}
		}()
		c.Next()
	}
}
