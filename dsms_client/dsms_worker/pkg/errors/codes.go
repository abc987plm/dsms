// Package errors 定义客户端错误码（架构 12.1 节）
package errors

import "fmt"

// 错误码（架构 12.1 节）
const (
	// IPC
	IPCErrConnect  = -100
	IPCErrTimeout  = -101
	IPCErrMethod   = -102
	IPCErrResource = -103
	IPCErrProcess  = -104
	IPCErrMetrics  = -105
	IPCErrNotSupported = -106 // 操作不支持当前平台（pause/resume on Windows）
	IPCErrPipeConnect = -107  // Named Pipe 连接失败
	IPCErrJobObject   = -108  // Job Object 操作失败

	// Config
	ConfigErrParse   = -200
	ConfigErrInvalid = -201
	ConfigErrWrite   = -202

	// Auth
	AuthErrRegister = -300
	AuthErrRejected = -301
	AuthErrRevoked  = -302

	// Task
	TaskErrStart    = -400
	TaskErrCrash    = -401
	TaskErrAvalanche = -402
	TaskErrDuration = -403

	// HTTP
	HTTPErrUnauthorized = 401
	HTTPErrForbidden    = 403
	HTTPErrNotFound     = 404
	HTTPErrTooMany      = 429
)

// ClientError 客户端错误
type ClientError struct {
	Code int
	Msg  string
}

func (e *ClientError) Error() string {
	return fmt.Sprintf("[%d] %s", e.Code, e.Msg)
}

func New(code int, msg string) *ClientError {
	return &ClientError{Code: code, Msg: msg}
}

func Wrap(code int, msg string, err error) *ClientError {
	return &ClientError{Code: code, Msg: fmt.Sprintf("%s: %v", msg, err)}
}

// IsCode 判断错误码
func IsCode(err error, code int) bool {
	if ce, ok := err.(*ClientError); ok {
		return ce.Code == code
	}
	return false
}