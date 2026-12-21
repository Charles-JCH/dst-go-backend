package task

import (
	"context"
	"errors"
	"game-panel/internal/apperr"
	"game-panel/internal/model/entity"
	"game-panel/internal/model/request"
	"game-panel/internal/model/response"
	"game-panel/internal/repository"
	taskrepo "game-panel/internal/repository/task"
	"sync"
)

type Service interface {
	GetByID(ctx context.Context, userID uint64, taskID uint64) (*response.TaskResp, error)
	List(ctx context.Context, userID uint64, req *request.ListTaskReq) (*response.TaskListResp, error)
	ListActive(ctx context.Context, userID, beforeID uint64) ([]response.TaskResp, error)
	ListLogs(ctx context.Context, userID uint64, taskID uint64, req *request.ListTaskLogReq) ([]response.TaskLogResp, error)

	Create(ctx context.Context, prepare func(context.Context) (*Spec, error)) (*entity.Task, error)
	CheckIdle(ctx context.Context, userID, serverID uint64) error
	Start(ctx context.Context, taskID uint64, stage string) (*entity.Task, error)
	UpdateStage(ctx context.Context, taskID uint64, stage, message string)
	AppendLog(ctx context.Context, task *entity.Task, content string)
	Finish(ctx context.Context, taskID uint64, failure string, onSuccess func(context.Context) error)
	Recover(ctx context.Context, enqueueInstall func(uint64)) error
	RunFinalizer(ctx context.Context)
}

type Notifier interface {
	Publish(userID uint64, eventType string, data any)
}

type Spec struct {
	UserID       uint64
	ServerID     uint64
	TaskType     string
	TaskName     string
	ResourceType string
	ResourceID   uint64
}

type service struct {
	taskRepo        taskrepo.Repository
	txManager       repository.Transaction
	notifier        Notifier
	pendingFailures sync.Map // taskID -> 仅待写入的失败原因，不保存执行回调
}

func NewService(taskRepo taskrepo.Repository, txManager repository.Transaction, notifier Notifier) Service {
	return &service{taskRepo: taskRepo, txManager: txManager, notifier: notifier}
}

// GetByID 查询当前用户的指定任务。
func (s *service) GetByID(ctx context.Context, userID uint64, taskID uint64) (*response.TaskResp, error) {
	task, err := s.taskRepo.GetByID(ctx, userID, taskID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.NotFound("任务不存在")
	}
	if err != nil {
		return nil, apperr.Internal(ctx, "任务查询失败", err, "userID", userID, "taskID", taskID)
	}
	return response.ToTaskResp(task), nil
}

// List 按关联资源、类型和状态分页查询用户任务。
func (s *service) List(ctx context.Context, userID uint64, req *request.ListTaskReq) (*response.TaskListResp, error) {
	if req.ResourceID != 0 && req.ResourceType == "" {
		return nil, apperr.BadRequest("指定资源ID时必须指定资源类型")
	}
	if !req.CreatedBefore.IsZero() && !req.CreatedFrom.Before(req.CreatedBefore) {
		return nil, apperr.BadRequest("任务创建时间范围无效")
	}

	query := taskrepo.ListQuery{
		Page:          req.Page,
		PageSize:      req.PageSize,
		Type:          req.Type,
		Status:        req.Status,
		ResourceType:  req.ResourceType,
		ResourceID:    req.ResourceID,
		CreatedFrom:   req.CreatedFrom,
		CreatedBefore: req.CreatedBefore,
	}

	tasks, total, err := s.taskRepo.List(ctx, userID, query)
	if err != nil {
		return nil, apperr.Internal(ctx, "任务列表查询失败", err, "userID", userID)
	}

	list := make([]response.TaskListItemResp, len(tasks))
	for i := range tasks {
		list[i] = response.TaskListItemResp{
			TaskResp:     *response.ToTaskResp(&tasks[i].Task),
			ResourceName: tasks[i].ResourceName,
		}
	}
	return &response.TaskListResp{
		List:     list,
		Total:    total,
		Page:     req.Page,
		PageSize: req.PageSize,
	}, nil
}

// ListActive 按游标分批查询用户的活跃任务。
func (s *service) ListActive(ctx context.Context, userID, beforeID uint64) ([]response.TaskResp, error) {
	tasks, err := s.taskRepo.ListActive(ctx, userID, beforeID)
	if err != nil {
		return nil, apperr.InternalWithLog(ctx, "进行中任务查询失败", "任务列表查询失败", err, "userID", userID)
	}
	return toTaskResps(tasks), nil
}

// toTaskResps 将任务记录批量转换为响应列表。
func toTaskResps(tasks []entity.Task) []response.TaskResp {
	list := make([]response.TaskResp, 0, len(tasks))
	for i := range tasks {
		list = append(list, *response.ToTaskResp(&tasks[i]))
	}
	return list
}
