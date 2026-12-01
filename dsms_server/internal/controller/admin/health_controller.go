package admin

import (
	"github.com/gin-gonic/gin"

	"dsms-server/internal/pkg/response"
)

// Health godoc
// @Summary Health check (admin)
// @Tags admin
// @Produce json
// @Success 200 {object} response.Response
// @Router /api/v1/admin/health [get]
func Health(c *gin.Context) {
	response.Success(c, gin.H{"status": "ok"})
}
