package middleware

import (
	"game-panel/internal/result"
	"github.com/gin-gonic/gin"
	"log/slog"
	"runtime/debug"
)

// Recovery 捕获请求处理异常，记录堆栈并返回系统错误。
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				stack := string(debug.Stack())

				slog.ErrorContext(
					c.Request.Context(),
					"请求处理异常",
					slog.Any("error", err),
					slog.String("stack", stack),
				)

				result.FailWithMsg(c, 500, "服务器内部错误")
				c.Abort()
			}
		}()
		c.Next()
	}
}
