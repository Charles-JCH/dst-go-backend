package apperr

import (
	"context"
	"log/slog"
	"runtime"
	"time"
)

type BizError struct {
	Code    int
	Message string
}

// Error 返回业务错误的对外文案。
func (e *BizError) Error() string {
	return e.Message
}

func NewBizError(code int, message string) *BizError {
	return &BizError{Code: code, Message: message}
}

// BadRequest 返回请求参数错误（400）。
func BadRequest(message string) *BizError { return NewBizError(400, message) }

// Unauthorized 返回身份认证失败（401）。
func Unauthorized(message string) *BizError { return NewBizError(401, message) }

// Forbidden 返回访问被拒绝（403）。
func Forbidden(message string) *BizError { return NewBizError(403, message) }

// NotFound 返回资源不存在错误（404）。
func NotFound(message string) *BizError { return NewBizError(404, message) }

// Conflict 返回资源冲突（409）。
func Conflict(message string) *BizError { return NewBizError(409, message) }

// TooManyRequests 返回请求超限错误（429）。
func TooManyRequests(message string) *BizError { return NewBizError(429, message) }

// Unavailable 返回服务不可用（503）。
func Unavailable(message string) *BizError { return NewBizError(503, message) }

// Internal 记录内部错误并使用同一文案返回 500。
func Internal(ctx context.Context, message string, err error, attrs ...any) *BizError {
	return internal(ctx, message, message, err, attrs)
}

// InternalWithLog 记录内部错误并以独立的对外文案返回 500。
func InternalWithLog(ctx context.Context, logMessage string, message string, err error, attrs ...any) *BizError {
	return internal(ctx, logMessage, message, err, attrs)
}

// internal 将错误日志定位到业务调用处并构造 500 错误。
func internal(ctx context.Context, logMessage string, message string, err error, attrs []any) *BizError {
	logger := slog.Default()
	if logger.Enabled(ctx, slog.LevelError) {
		var pcs [1]uintptr
		runtime.Callers(3, pcs[:])
		record := slog.NewRecord(time.Now(), slog.LevelError, logMessage, pcs[0])
		record.Add(append(attrs, "error", err)...)
		_ = logger.Handler().Handle(ctx, record)
	}
	return NewBizError(500, message)
}
