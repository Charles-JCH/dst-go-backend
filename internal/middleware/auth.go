package middleware

import (
	"game-panel/internal/handler"
	"game-panel/internal/result"
	"game-panel/internal/service/auth"
	"github.com/gin-gonic/gin"
)

// Auth 校验访问令牌并将用户资料写入请求上下文。
func Auth(authService auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := handler.BearerToken(c)
		if !ok {
			result.FailWithMsg(c, 401, "登录凭证缺失或格式错误")
			c.Abort()
			return
		}

		user, err := authService.Authenticate(c.Request.Context(), token)
		if err != nil {
			result.Fail(c, err)
			c.Abort()
			return
		}

		c.Set(handler.UserKey, user)
		c.Next()
	}
}
