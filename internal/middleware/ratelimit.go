package middleware

import (
	"game-panel/internal/platform/redis"
	"game-panel/internal/result"
	"github.com/gin-gonic/gin"
	"log/slog"
	"time"
)

// RateLimit 按客户端 IP 限制时间窗口内的请求次数。
func RateLimit(limiter redis.Limiter, limit int64, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := "ratelimit:ip:" + c.ClientIP()
		isAllowed, err := limiter.Allow(c.Request.Context(), key, limit, window)
		if err != nil {
			slog.ErrorContext(c.Request.Context(), "限流检查失败", "error", err)
			result.FailWithMsg(c, 503, "服务器繁忙")
			c.Abort()
			return
		}

		if !isAllowed {
			result.FailWithMsg(c, 429, "请求过于频繁，请稍后再试")
			c.Abort()
			return
		}

		c.Next()
	}
}
