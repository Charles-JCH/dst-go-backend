package server

import (
	"game-panel/internal/handler"
	"game-panel/internal/model/request"
	"game-panel/internal/result"
	"game-panel/internal/service/gamedeploy"
	"game-panel/internal/service/server"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	serverService server.Service
	deployService gamedeploy.Service
}

func NewHandler(serverService server.Service, deployService gamedeploy.Service) *Handler {
	return &Handler{serverService: serverService, deployService: deployService}
}

// Create 添加服务器并返回服务器信息。
func (h *Handler) Create(c *gin.Context) {
	var req request.CreateServerReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}

	resp, err := h.serverService.Create(c.Request.Context(), handler.UserID(c), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// GetByID 获取当前用户的服务器详情。
func (h *Handler) GetByID(c *gin.Context) {
	serverID, ok := handler.PathID(c, "服务器ID")
	if !ok {
		return
	}

	resp, err := h.serverService.GetByID(c.Request.Context(), handler.UserID(c), serverID)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// List 分页查询当前用户的服务器。
func (h *Handler) List(c *gin.Context) {
	var req request.ListServerReq
	if err := c.ShouldBindQuery(&req); err != nil {
		result.FailWithMsg(c, 400, "分页参数无效")
		return
	}

	resp, err := h.serverService.List(c.Request.Context(), handler.UserID(c), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// Update 修改服务器名称或 SSH 密码。
func (h *Handler) Update(c *gin.Context) {
	serverID, ok := handler.PathID(c, "服务器ID")
	if !ok {
		return
	}

	var req request.UpdateServerReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}

	if err := h.serverService.Update(c.Request.Context(), handler.UserID(c), serverID, &req); err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, nil)
}

// Delete 删除当前用户的服务器记录。
func (h *Handler) Delete(c *gin.Context) {
	serverID, ok := handler.PathID(c, "服务器ID")
	if !ok {
		return
	}

	if err := h.serverService.Delete(c.Request.Context(), handler.UserID(c), serverID); err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, nil)
}

// InstallAgent 提交 Agent 安装或升级任务。
func (h *Handler) InstallAgent(c *gin.Context) {
	serverID, ok := handler.PathID(c, "服务器ID")
	if !ok {
		return
	}

	resp, err := h.serverService.InstallAgent(c.Request.Context(), handler.UserID(c), serverID)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// ListMetrics 查询服务器的历史资源采样。
func (h *Handler) ListMetrics(c *gin.Context) {
	serverID, ok := handler.PathID(c, "服务器ID")
	if !ok {
		return
	}

	resp, err := h.serverService.ListMetrics(c.Request.Context(), handler.UserID(c), serverID)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// DeployGame 提交游戏环境部署任务。
func (h *Handler) DeployGame(c *gin.Context) {
	serverID, ok := handler.PathID(c, "服务器ID")
	if !ok {
		return
	}
	var req request.DeployGameReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}

	resp, err := h.deployService.Deploy(c.Request.Context(), handler.UserID(c), serverID, &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// UpdateGame 提交游戏服务端更新检查任务。
func (h *Handler) UpdateGame(c *gin.Context) {
	serverID, ok := handler.PathID(c, "服务器ID")
	if !ok {
		return
	}
	var req request.UpdateGameReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}

	resp, err := h.deployService.Update(c.Request.Context(), handler.UserID(c), serverID, &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}
