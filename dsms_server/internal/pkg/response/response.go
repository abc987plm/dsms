package response

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/pkg/errors"
)

type Response struct {
	Code      string      `json:"code"`
	Message   string      `json:"message"`
	Data      interface{} `json:"data,omitempty"`
	RequestID string      `json:"request_id"`
}

type PageData struct {
	Items    interface{} `json:"items"`
	Total    int64       `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"page_size"`
}

func getRequestID(c *gin.Context) string {
	if rid, exists := c.Get("RequestID"); exists {
		if s, ok := rid.(string); ok {
			return s
		}
	}
	return ""
}

func Success(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, Response{
		Code:      errors.CodeSuccess,
		Message:   "ok",
		Data:      data,
		RequestID: getRequestID(c),
	})
	c.Abort()
}

func SuccessMessage(c *gin.Context, message string) {
	c.JSON(http.StatusOK, Response{
		Code:      errors.CodeSuccess,
		Message:   message,
		RequestID: getRequestID(c),
	})
	c.Abort()
}

func SuccessPage(c *gin.Context, items interface{}, total int64, page, pageSize int) {
	c.JSON(http.StatusOK, Response{
		Code:    errors.CodeSuccess,
		Message: "ok",
		Data: PageData{
			Items:    items,
			Total:    total,
			Page:     page,
			PageSize: pageSize,
		},
		RequestID: getRequestID(c),
	})
	c.Abort()
}

func Fail(c *gin.Context, err error) {
	appErr, ok := err.(*errors.AppError)
	if !ok {
		// 非 AppError（如 DAO 层原始错误）：统一映射为服务器内部错误
		appErr = errors.ServerError("服务器内部错误")
		if err != nil {
			appErr = errors.Wrap(errors.CodeServerError, err.Error(), err)
		}
	}
	httpStatus := errHTTPStatus(appErr)
	c.AbortWithStatusJSON(httpStatus, Response{
		Code:      appErr.Code,
		Message:   appErr.Message,
		RequestID: getRequestID(c),
	})
}

func FailMessage(c *gin.Context, code string, message string, httpStatus int) {
	c.AbortWithStatusJSON(httpStatus, Response{
		Code:      code,
		Message:   message,
		RequestID: getRequestID(c),
	})
}

func errHTTPStatus(err *errors.AppError) int {
	switch err.Code {
	case errors.CodeUnauthorized:
		return http.StatusUnauthorized
	case errors.CodeForbidden:
		return http.StatusForbidden
	case errors.CodeNotFound:
		return http.StatusNotFound
	case errors.CodeConflict:
		return http.StatusConflict
	case errors.CodeRateLimited:
		return http.StatusTooManyRequests
	case errors.CodeExpired:
		return http.StatusGone
	case errors.CodeInvalidParams:
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
