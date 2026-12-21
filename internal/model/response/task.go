package response

import (
	"game-panel/internal/model/entity"
	"time"
)

type TaskResp struct {
	ID           uint64     `json:"id"`
	Name         string     `json:"name"`
	Type         string     `json:"type"`
	Status       string     `json:"status"`
	Stage        string     `json:"stage"`
	ResourceType string     `json:"resourceType"`
	ResourceID   uint64     `json:"resourceID"`
	ErrorMessage string     `json:"errorMessage"`
	StartedAt    *time.Time `json:"startedAt"`
	FinishedAt   *time.Time `json:"finishedAt"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

type TaskListItemResp struct {
	TaskResp
	ResourceName string `json:"resourceName"`
}

type TaskListResp struct {
	List     []TaskListItemResp `json:"list"`
	Total    int64              `json:"total"`
	Page     int                `json:"page"`
	PageSize int                `json:"pageSize"`
}

type TaskLogResp struct {
	ID        uint64    `json:"id"`
	TaskID    uint64    `json:"taskID"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"createdAt"`
}

// ToTaskResp 组装任务状态、执行进度和起止时间。
func ToTaskResp(task *entity.Task) *TaskResp {
	return &TaskResp{
		ID:           task.ID,
		Name:         task.Name,
		Type:         task.Type,
		Status:       task.Status,
		Stage:        task.Stage,
		ResourceType: task.ResourceType,
		ResourceID:   task.ResourceID,
		ErrorMessage: task.ErrorMessage,
		StartedAt:    task.StartedAt,
		FinishedAt:   task.FinishedAt,
		CreatedAt:    task.CreatedAt,
		UpdatedAt:    task.UpdatedAt,
	}
}

// ToTaskLogResp 组装单条任务日志响应。
func ToTaskLogResp(log *entity.TaskLog) *TaskLogResp {
	return &TaskLogResp{
		ID:        log.ID,
		TaskID:    log.TaskID,
		Content:   log.Content,
		CreatedAt: log.CreatedAt,
	}
}
