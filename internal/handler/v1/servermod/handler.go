package servermod

import (
	"game-panel/internal/handler"
	"game-panel/internal/model/request"
	"game-panel/internal/result"
	"game-panel/internal/service/servermod"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	modService servermod.Service
}

func NewHandler(modService servermod.Service) *Handler {
	return &Handler{modService: modService}
}

// Search 搜索指定游戏的创意工坊模组。
func (h *Handler) Search(c *gin.Context) {
	serverID, ok := handler.PathID(c, "服务器ID")
	if !ok {
		return
	}
	var req request.SearchModReq
	if err := c.ShouldBindQuery(&req); err != nil {
		result.FailWithMsg(c, 400, "查询参数无效")
		return
	}

	resp, err := h.modService.Search(c.Request.Context(), handler.UserID(c), serverID, c.Param("gameCode"), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// List 分页查询服务器已添加的模组。
func (h *Handler) List(c *gin.Context) {
	serverID, ok := handler.PathID(c, "服务器ID")
	if !ok {
		return
	}

	var req request.ListModReq
	if err := c.ShouldBindQuery(&req); err != nil {
		result.FailWithMsg(c, 400, "查询参数无效")
		return
	}
	resp, err := h.modService.List(c.Request.Context(), handler.UserID(c), serverID, c.Param("gameCode"), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// Add 将指定模组添加到服务器。
func (h *Handler) Add(c *gin.Context) {
	serverID, ok := handler.PathID(c, "服务器ID")
	if !ok {
		return
	}
	var req request.ModIDReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}

	resp, err := h.modService.Add(c.Request.Context(), handler.UserID(c), serverID, c.Param("gameCode"), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// Remove 从服务器的可选列表中移除模组。
func (h *Handler) Remove(c *gin.Context) {
	serverID, ok := handler.PathID(c, "服务器ID")
	if !ok {
		return
	}
	var req request.ModIDReq
	if err := c.ShouldBindUri(&req); err != nil {
		result.FailWithMsg(c, 400, "模组ID无效")
		return
	}
	err := h.modService.Remove(c.Request.Context(), handler.UserID(c), serverID, c.Param("gameCode"), req.ModID)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, nil)
}
