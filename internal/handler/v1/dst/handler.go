package dst

import (
	"game-panel/internal/handler"
	"game-panel/internal/model/request"
	"game-panel/internal/result"
	"game-panel/internal/service/dst"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	dstService dst.Service
}

func NewHandler(dstService dst.Service) *Handler {
	return &Handler{dstService: dstService}
}

// Init 提交存档槽位初始化任务。
func (h *Handler) Init(c *gin.Context) {
	var req request.InitDstReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}

	resp, err := h.dstService.Init(c.Request.Context(), handler.UserID(c), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// Create 根据初始化任务提交存档创建请求。
func (h *Handler) Create(c *gin.Context) {
	var req request.CreateDstReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}

	resp, err := h.dstService.Create(c.Request.Context(), handler.UserID(c), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// GetByID 获取当前用户的存档详情。
func (h *Handler) GetByID(c *gin.Context) {
	dstID, ok := handler.PathID(c, "存档ID")
	if !ok {
		return
	}

	resp, err := h.dstService.GetByID(c.Request.Context(), handler.UserID(c), dstID)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// List 分页查询存档，支持按服务器筛选。
func (h *Handler) List(c *gin.Context) {
	var req request.ListDstReq
	if err := c.ShouldBindQuery(&req); err != nil {
		result.FailWithMsg(c, 400, "查询参数无效")
		return
	}

	resp, err := h.dstService.List(c.Request.Context(), handler.UserID(c), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// Update 提交存档配置更新任务。
func (h *Handler) Update(c *gin.Context) {
	dstID, ok := handler.PathID(c, "存档ID")
	if !ok {
		return
	}

	var req request.UpdateDstReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}

	resp, err := h.dstService.Update(c.Request.Context(), handler.UserID(c), dstID, &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// WorldOptions 返回地面和洞穴的可选世界设置。
func (h *Handler) WorldOptions(c *gin.Context) {
	result.Success(c, h.dstService.WorldOptions(c.Request.Context()))
}

// SaveWorld 将指定分片的世界设置保存到平台。
func (h *Handler) SaveWorld(c *gin.Context) {
	dstID, ok := handler.PathID(c, "存档ID")
	if !ok {
		return
	}

	var req request.SaveDstWorldReq
	if err := c.ShouldBindJSON(&req); err != nil {
		result.FailWithMsg(c, 400, "请求参数无效")
		return
	}

	resp, err := h.dstService.SaveWorld(c.Request.Context(), handler.UserID(c), dstID, &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// ApplyWorld 提交任务，将已保存的世界设置写入服务器。
func (h *Handler) ApplyWorld(c *gin.Context) {
	dstID, ok := handler.PathID(c, "存档ID")
	if !ok {
		return
	}

	resp, err := h.dstService.ApplyWorld(c.Request.Context(), handler.UserID(c), dstID)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// Start 提交存档启动任务。
func (h *Handler) Start(c *gin.Context) {
	dstID, ok := handler.PathID(c, "存档ID")
	if !ok {
		return
	}

	resp, err := h.dstService.Start(c.Request.Context(), handler.UserID(c), dstID)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// Stop 提交存档停止任务。
func (h *Handler) Stop(c *gin.Context) {
	dstID, ok := handler.PathID(c, "存档ID")
	if !ok {
		return
	}

	resp, err := h.dstService.Stop(c.Request.Context(), handler.UserID(c), dstID)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// Status 提交存档运行状态查询任务。
func (h *Handler) Status(c *gin.Context) {
	dstID, ok := handler.PathID(c, "存档ID")
	if !ok {
		return
	}

	resp, err := h.dstService.Status(c.Request.Context(), handler.UserID(c), dstID)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// Delete 删除存档，仅删除平台记录时不返回任务。
func (h *Handler) Delete(c *gin.Context) {
	dstID, ok := handler.PathID(c, "存档ID")
	if !ok {
		return
	}

	var req request.DeleteDstReq
	if err := c.ShouldBindQuery(&req); err != nil {
		result.FailWithMsg(c, 400, "查询参数无效")
		return
	}

	resp, err := h.dstService.Delete(c.Request.Context(), handler.UserID(c), dstID, &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}
