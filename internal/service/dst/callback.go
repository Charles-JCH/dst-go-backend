package dst

import (
	"context"
	"errors"
	"game-panel/internal/model/entity"
	"game-panel/internal/protocol"
	"game-panel/internal/repository"
	"game-panel/internal/service/agentcommand"
	"log/slog"
)

// statusUpdater 创建命令成功后更新存档运行状态的回调。
func (s *service) statusUpdater(status int) agentcommand.SucceededHandler {
	return func(ctx context.Context, task *entity.Task, _ protocol.Result) error {
		if err := s.dstRepo.UpdateStatus(ctx, task.UserID, task.ResourceID, status); err != nil {
			return err
		}
		slog.InfoContext(ctx, "存档状态已更新", "dstID", task.ResourceID, "status", status, "taskID", task.ID)
		return nil
	}
}

// onStatusChecked 根据脚本退出码同步服务器上的实际运行状态。
func (s *service) onStatusChecked(ctx context.Context, task *entity.Task, result protocol.Result) error {
	status := entity.DstStatusStopped
	if result.ExitCode == exitCodeRunning {
		status = entity.DstStatusRunning
	}
	return s.statusUpdater(status)(ctx, task, result)
}

// onDeleted 远程清理成功后删除存档记录，已删除时视为成功。
func (s *service) onDeleted(ctx context.Context, task *entity.Task, _ protocol.Result) error {
	err := s.dstRepo.Delete(ctx, task.UserID, task.ResourceID)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return err
	}
	slog.InfoContext(ctx, "存档删除完成", "userID", task.UserID, "dstID", task.ResourceID, "taskID", task.ID)
	return nil
}
