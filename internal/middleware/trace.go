package middleware

import (
	"game-panel/internal/platform/logger"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"regexp"
)

var traceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Trace 校验或生成追踪 ID，写入请求上下文和响应头。
func Trace() gin.HandlerFunc {
	return func(c *gin.Context) {
		traceID := c.GetHeader(logger.TraceHeaderKey)
		if !traceIDPattern.MatchString(traceID) {
			traceID = uuid.NewString()
		}

		ctx := logger.WithTraceID(c.Request.Context(), traceID)
		c.Request = c.Request.WithContext(ctx)

		c.Header(logger.TraceHeaderKey, traceID)
		c.Next()
	}
}
