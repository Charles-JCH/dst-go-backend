package task

import (
	"context"
	"errors"
	"fmt"
	"game-panel/internal/apperr"
	"game-panel/internal/model/entity"
	"game-panel/internal/model/response"
	"game-panel/internal/repository"
	taskrepo "game-panel/internal/repository/task"
	"log/slog"
	"time"
)

const (
	writeTimeout     = 5 * time.Second
	maxFinishRetries = 3
	finalizeInterval = 30 * time.Second
)

// Create 在同一事务内准备业务数据并创建互斥任务，提交后推送。
func (s *service) Create(ctx context.Context, prepare func(context.Context) (*Spec, error)) (*entity.Task, error) {
	var task entity.Task
	err := s.txManager.ExecTx(ctx, func(txCtx context.Context) error {
		spec, err := prepare(txCtx)
		if err != nil {
			return err
		}
		key := activeKey(spec.ServerID)
		task = entity.Task{
			UserID:       spec.UserID,
			Name:         spec.TaskName,
			Type:         spec.TaskType,
			ResourceType: spec.ResourceType,
			ResourceID:   spec.ResourceID,
			Status:       entity.TaskStatusPending,
			Stage:        entity.TaskStageQueued,
			ActiveKey:    &key,
		}
		return s.taskRepo.Create(txCtx, &task)
	})
	var bizErr *apperr.BizError
	switch {
	case errors.As(err, &bizErr):
		return nil, bizErr
	case errors.Is(err, repository.ErrNotFound):
		return nil, apperr.NotFound("资源不存在")
	case errors.Is(err, repository.ErrDuplicate):
		return nil, apperr.Conflict("服务器正在执行其他操作，请稍后再试")
	case err != nil:
		return nil, apperr.Internal(ctx, "任务创建失败", err, "userID", task.UserID, "taskType", task.Type)
	}
	s.publish(&task)
	return &task, nil
}

// CheckIdle 在资源删除事务内检查服务器是否有活跃任务。
func (s *service) CheckIdle(ctx context.Context, userID, serverID uint64) error {
	isBusy, err := s.taskRepo.ExistsActive(ctx, userID, activeKey(serverID))
	if err != nil {
		return err
	}
	if isBusy {
		return apperr.Conflict("服务器上有任务正在执行，请稍后再试")
	}
	return nil
}

// Start 启动待执行任务，重复确认或排队时跳过。
func (s *service) Start(ctx context.Context, taskID uint64, stage string) (*entity.Task, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	task, err := s.taskRepo.Start(ctx, taskID, stage)
	if errors.Is(err, taskrepo.ErrStatusConflict) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.Internal(ctx, "任务启动失败", err, "taskID", taskID)
	}
	s.publish(task)
	return task, nil
}

// UpdateStage 更新运行阶段，记录阶段日志并推送任务进度。
func (s *service) UpdateStage(ctx context.Context, taskID uint64, stage, message string) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	task, err := s.taskRepo.UpdateStage(ctx, taskID, stage)
	if err != nil {
		if !errors.Is(err, taskrepo.ErrStatusConflict) {
			slog.WarnContext(ctx, "任务步骤更新失败", "taskID", taskID, "stage", stage, "error", err)
		}
		return
	}
	s.AppendLog(ctx, task, message)
	s.publish(task)
}

// Finish 将任务成功状态和业务变更一并提交，回滚后单独记录失败。
func (s *service) Finish(ctx context.Context, taskID uint64, failure string, onSuccess func(context.Context) error) {
	ctx = context.WithoutCancel(ctx)
	if failure != "" {
		s.fail(ctx, taskID, failure, 0)
		return
	}

	finishCtx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	var task *entity.Task
	err := s.txManager.ExecTx(finishCtx, func(txCtx context.Context) error {
		var err error
		task, err = s.taskRepo.Finish(txCtx, taskID, entity.TaskStatusSucceeded, "")
		if err != nil || onSuccess == nil {
			return err
		}
		return onSuccess(txCtx)
	})
	if errors.Is(err, taskrepo.ErrStatusConflict) {
		return
	}
	if err != nil {
		slog.ErrorContext(ctx, "任务结果保存失败", "taskID", taskID, "error", err)
		s.fail(ctx, taskID, "执行成功，但结果保存失败，请检查服务器状态", 0)
		return
	}
	s.publish(task)
}

// Recover 重启后仅恢复待安装任务，其余未完成任务标记为失败。
func (s *service) Recover(ctx context.Context, enqueueInstall func(uint64)) error {
	count, err := s.taskRepo.FailInterrupted(ctx, entity.TaskTypeAgentInstall, "平台重启，任务中断，请重试")
	if err != nil {
		return fmt.Errorf("中断任务清理失败: %w", err)
	}
	if count > 0 {
		slog.WarnContext(ctx, "中断任务已标记失败", "count", count)
	}

	const limit = 100
	var afterID uint64
	for {
		ids, err := s.taskRepo.ListPendingIDs(ctx, entity.TaskTypeAgentInstall, afterID, limit)
		if err != nil {
			return fmt.Errorf("待执行安装任务查询失败: %w", err)
		}
		for _, id := range ids {
			enqueueInstall(id)
			afterID = id
		}
		if len(ids) < limit {
			return nil
		}
	}
}

// RunFinalizer 只补写已收到终态的任务，不按运行时长推断任务是否结束。
func (s *service) RunFinalizer(ctx context.Context) {
	ticker := time.NewTicker(finalizeInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.flushFailures(ctx)
		}
	}
}

// fail 短时间内最多重试三次，仍然繁忙时交给统一的补偿流程。
func (s *service) fail(ctx context.Context, taskID uint64, message string, retries int) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	err := s.saveFailure(ctx, taskID, message)
	if err == nil {
		return
	}
	canRetry := errors.Is(err, repository.ErrBusy) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded
	if canRetry && retries < maxFinishRetries {
		time.AfterFunc(writeTimeout, func() {
			s.fail(context.Background(), taskID, message, retries+1)
		})
		return
	}
	if canRetry {
		s.pendingFailures.LoadOrStore(taskID, message)
	}
	slog.ErrorContext(ctx, "任务失败状态保存失败", "taskID", taskID, "retries", retries, "error", err)
}

// flushFailures 每轮共享一个写入时限。数据库仍忙时立即结束本轮。
func (s *service) flushFailures(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	s.pendingFailures.Range(func(key, value any) bool {
		if ctx.Err() != nil {
			return false
		}
		err := s.saveFailure(ctx, key.(uint64), value.(string))
		return !errors.Is(err, repository.ErrBusy)
	})
}

func (s *service) saveFailure(ctx context.Context, taskID uint64, message string) error {
	task, err := s.taskRepo.Finish(ctx, taskID, entity.TaskStatusFailed, message)
	if err != nil && !errors.Is(err, taskrepo.ErrStatusConflict) {
		return err
	}
	s.pendingFailures.Delete(taskID)
	if err == nil {
		s.publish(task)
	}
	return nil
}

// activeKey 生成同一服务器上安装和命令任务共用的互斥键。
func activeKey(serverID uint64) string {
	return fmt.Sprintf("agent_command:server:%d", serverID)
}

// publish 向任务所属用户推送已提交的任务状态。
func (s *service) publish(task *entity.Task) {
	s.notifier.Publish(task.UserID, response.EventTask, response.ToTaskResp(task))
}
