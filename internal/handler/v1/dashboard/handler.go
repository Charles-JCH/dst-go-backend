package dashboard

import (
	"game-panel/internal/handler"
	"game-panel/internal/result"
	"game-panel/internal/service/dashboard"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	service dashboard.Service
}

func NewHandler(service dashboard.Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) Overview(c *gin.Context) {
	resp, err := h.service.Overview(c.Request.Context(), handler.UserID(c))
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}
