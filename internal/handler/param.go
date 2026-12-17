package handler

import (
	"game-panel/internal/model/response"
	"game-panel/internal/result"
	"github.com/gin-gonic/gin"
	"strconv"
)

const UserKey = "user"

// UserID 从已认证的请求上下文读取用户 ID。
func UserID(c *gin.Context) uint64 {
	return c.MustGet(UserKey).(*response.UserResp).ID
}

// PathID 解析路径中的正整数 ID，无效时返回 400。
func PathID(c *gin.Context, name string) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 63)
	if err != nil || id == 0 {
		result.FailWithMsg(c, 400, name+"无效")
		return 0, false
	}
	return id, true
}
