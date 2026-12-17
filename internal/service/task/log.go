package task

import (
	"context"
	"errors"
	"game-panel/internal/apperr"
	"game-panel/internal/model/entity"
	"game-panel/internal/model/request"
	"game-panel/internal/model/response"
	"game-panel/internal/repository"
	"log/slog"
)

// ListLogs 校验任务归属后按游标读取日志。
func (s *service) ListLogs(ctx context.Context, userID uint64, taskID uint64, req *request.ListTaskLogReq) ([]response.TaskLogResp, error) {
	_, err := s.taskRepo.GetByID(ctx, userID, taskID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.NotFound("任务不存在")
	}
	if err != nil {
		return nil, apperr.InternalWithLog(ctx, "任务查询失败", "任务日志查询失败", err, "userID", userID, "taskID", taskID)
	}

	logs, err := s.taskRepo.ListLogs(ctx, taskID, req.AfterID, req.Limit)
	if err != nil {
		return nil, apperr.Internal(ctx, "任务日志查询失败", err, "userID", userID, "taskID", taskID)
	}
	list := make([]response.TaskLogResp, 0, len(logs))
	for i := range logs {
		list = append(list, *response.ToTaskLogResp(&logs[i]))
	}
	return list, nil
}

// AppendLog 保存任务日志，仅推送写入成功的记录。
func (s *service) AppendLog(ctx context.Context, task *entity.Task, content string) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	log := &entity.TaskLog{TaskID: task.ID, Content: content}
	if err := s.taskRepo.CreateLog(ctx, log); err != nil {
		slog.WarnContext(ctx, "任务日志保存失败", "taskID", task.ID, "error", err)
		return
	}
	s.notifier.Publish(task.UserID, response.EventTaskLog, response.ToTaskLogResp(log))
}
