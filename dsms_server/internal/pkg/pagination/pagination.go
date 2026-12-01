package pagination

import (
	"strconv"

	"github.com/gin-gonic/gin"
)

const (
	DefaultPage     = 1
	DefaultPageSize = 50
	MaxPageSize     = 200
)

type Params struct {
	Page     int
	PageSize int
	Offset   int
}

func Parse(c *gin.Context) Params {
	page, _ := strconv.Atoi(c.Query("page"))
	if page < 1 {
		page = DefaultPage
	}

	pageSize, _ := strconv.Atoi(c.Query("page_size"))
	if pageSize < 1 || pageSize > MaxPageSize {
		pageSize = DefaultPageSize
	}

	return Params{
		Page:     page,
		PageSize: pageSize,
		Offset:   (page - 1) * pageSize,
	}
}
