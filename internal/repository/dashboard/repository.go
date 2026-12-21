package dashboard

import (
	"context"
	"game-panel/internal/model/entity"
	repo "game-panel/internal/repository"
	"gorm.io/gorm"
	"time"
)

type Repository interface {
	Counts(ctx context.Context, userID uint64, from, before time.Time) (Counts, error)
	ListServerIDs(ctx context.Context, userID, afterID uint64, limit int) ([]uint64, error)
}

type Counts struct {
	DstCount         int64
	RunningDstCount  int64
	PendingTaskCount int64
	RunningTaskCount int64
	FailedTaskCount  int64
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// Counts 统计用户存档、当前任务和指定时间段内创建的失败任务。
func (r *repository) Counts(ctx context.Context, userID uint64, from, before time.Time) (Counts, error) {
	var counts Counts
	err := r.db.WithContext(ctx).Raw(`
		SELECT
			(SELECT COUNT(*) FROM dst WHERE user_id = ?) AS dst_count,
			(SELECT COUNT(*) FROM dst WHERE user_id = ? AND status = ?) AS running_dst_count,
			COUNT(CASE WHEN status = ? THEN 1 END) AS pending_task_count,
			COUNT(CASE WHEN status = ? THEN 1 END) AS running_task_count,
			COUNT(CASE WHEN status = ? AND created_at >= ? AND created_at < ? THEN 1 END) AS failed_task_count
		FROM task WHERE user_id = ?`,
		userID, userID, entity.DstStatusRunning, entity.TaskStatusPending, entity.TaskStatusRunning,
		entity.TaskStatusFailed, from, before, userID).Scan(&counts).Error
	return counts, repo.WrapError(err)
}

// ListServerIDs 仅按游标读取判断在线状态所需的服务器 ID。
func (r *repository) ListServerIDs(ctx context.Context, userID, afterID uint64, limit int) ([]uint64, error) {
	ids := make([]uint64, 0, limit)
	err := r.db.WithContext(ctx).Model(&entity.Server{}).
		Where("user_id = ? AND id > ?", userID, afterID).Order("id").Limit(limit).Pluck("id", &ids).Error
	return ids, repo.WrapError(err)
}
