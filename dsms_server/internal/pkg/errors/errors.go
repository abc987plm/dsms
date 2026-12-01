package errors

const (
	CodeSuccess               = "SUCCESS"
	CodeInvalidParams         = "INVALID_PARAMS"
	CodeUnauthorized          = "UNAUTHORIZED"
	CodeForbidden             = "FORBIDDEN"
	CodeNotFound              = "NOT_FOUND"
	CodeConflict              = "CONFLICT"
	CodeRateLimited           = "RATE_LIMITED"
	CodeServerError           = "SERVER_ERROR"
	CodeDBError               = "DB_ERROR"
	CodePackageNotFound       = "PACKAGE_NOT_FOUND"
	CodeNotAuthorizedDownload = "NOT_AUTHORIZED_DOWNLOAD"
	CodeExpired               = "EXPIRED"
)

type AppError struct {
	Code    string
	Message string
	Err     error
}

func (e *AppError) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Message + " (" + e.Err.Error() + ")"
	}
	return e.Code + ": " + e.Message
}

func New(code, message string) *AppError {
	return &AppError{Code: code, Message: message}
}

func Wrap(code, message string, err error) *AppError {
	return &AppError{Code: code, Message: message, Err: err}
}

func InvalidParams(msg string) *AppError {
	return New(CodeInvalidParams, msg)
}

func Unauthorized(msg string) *AppError {
	return New(CodeUnauthorized, msg)
}

func Forbidden(msg string) *AppError {
	return New(CodeForbidden, msg)
}

func NotFound(msg string) *AppError {
	return New(CodeNotFound, msg)
}

func Conflict(msg string) *AppError {
	return New(CodeConflict, msg)
}

func ServerError(msg string) *AppError {
	return New(CodeServerError, msg)
}

func DBError(msg string, err error) *AppError {
	return Wrap(CodeDBError, msg, err)
}
