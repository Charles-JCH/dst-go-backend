package handler

import (
	"github.com/gin-gonic/gin"
	"strings"
)

// BearerToken 从请求头提取 Bearer 令牌。
func BearerToken(c *gin.Context) (string, bool) {
	parts := strings.Fields(c.GetHeader("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	return parts[1], true
}
