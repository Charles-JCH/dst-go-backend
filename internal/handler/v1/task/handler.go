package task

import (
	"game-panel/internal/handler"
	"game-panel/internal/model/request"
	"game-panel/internal/result"
	"game-panel/internal/service/task"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	taskService task.Service
}

func NewHandler(taskService task.Service) *Handler {
	return &Handler{taskService: taskService}
}

// List 按筛选条件分页查询任务。
func (h *Handler) List(c *gin.Context) {
	var req request.ListTaskReq
	if err := c.ShouldBindQuery(&req); err != nil {
		result.FailWithMsg(c, 400, "查询参数无效")
		return
	}

	resp, err := h.taskService.List(c.Request.Context(), handler.UserID(c), &req)
	if err != nil {
		result.Fail(c, err)
		return
	}

	result.Success(c, resp)
}

// GetByID 获取当前用户的任务详情。
func (h *Handler) GetByID(c *gin.Context) {
	taskID, ok := handler.PathID(c, "任务ID")
	if !ok {
		return
	}

	resp, err := h.taskService.GetByID(c.Request.Context(), handler.UserID(c), taskID)
	if err != nil {
		result.Fail(c, err)
		return
	}

	result.Success(c, resp)
}

// ListActive 按游标查询待执行和执行中的任务。
func (h *Handler) ListActive(c *gin.Context) {
	var req request.ListActiveTaskReq
	if err := c.ShouldBindQuery(&req); err != nil {
		result.FailWithMsg(c, 400, "查询参数无效")
		return
	}
	resp, err := h.taskService.ListActive(c.Request.Context(), handler.UserID(c), req.BeforeID)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}

// ListLogs 按日志 ID 分批读取任务输出。
func (h *Handler) ListLogs(c *gin.Context) {
	taskID, ok := handler.PathID(c, "任务ID")
	if !ok {
		return
	}
	var req request.ListTaskLogReq
	if err := c.ShouldBindQuery(&req); err != nil {
		result.FailWithMsg(c, 400, "查询参数无效")
		return
	}

	resp, err := h.taskService.ListLogs(c.Request.Context(), handler.UserID(c), taskID, &req)
	if err != nil {
		result.Fail(c, err)
		return
	}
	result.Success(c, resp)
}
