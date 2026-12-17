package result

import (
	"errors"
	"game-panel/internal/apperr"
	"game-panel/internal/platform/logger"
	"net/http"

	"github.com/gin-gonic/gin"
)

type Response struct {
	Code    int    `json:"code"`
	Msg     string `json:"msg"`
	Data    any    `json:"data"`
	TraceID string `json:"traceID,omitempty"`
}

// Success 返回包含业务数据的成功响应。
func Success(c *gin.Context, data any) {
	jsonResponse(c, http.StatusOK, http.StatusOK, "成功", data)
}

// Fail 返回业务错误，未识别的错误统一返回 500。
func Fail(c *gin.Context, err error) {
	var bizErr *apperr.BizError
	if errors.As(err, &bizErr) {
		FailWithMsg(c, bizErr.Code, bizErr.Message)
		return
	}
	FailWithMsg(c, 500, "服务器内部错误")
}

// FailWithMsg 按指定状态码和文案返回失败响应。
func FailWithMsg(c *gin.Context, code int, msg string) {
	jsonResponse(c, code, code, msg, nil)
}

// jsonResponse 输出包含业务码、数据和追踪 ID 的 JSON 响应。
func jsonResponse(c *gin.Context, httpStatus int, code int, msg string, data any) {
	traceID := logger.GetTraceID(c.Request.Context())
	c.JSON(httpStatus, Response{
		Code:    code,
		Msg:     msg,
		Data:    data,
		TraceID: traceID,
	})
}
