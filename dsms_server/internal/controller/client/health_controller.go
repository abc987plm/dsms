package client

import (
	"github.com/gin-gonic/gin"

	"dsms-server/internal/pkg/response"
)

// Health godoc
// @Summary Health check (client)
// @Tags client
// @Produce json
// @Success 200 {object} response.Response
// @Router /api/v1/client/health [get]
func ClientHealth(c *gin.Context) {
	response.Success(c, gin.H{"status": "ok"})
}
