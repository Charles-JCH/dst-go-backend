package task

import (
	"context"
	"errors"
	"game-panel/internal/model/entity"
	repo "game-panel/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

var ErrStatusConflict = errors.New("任务状态已变更")

type Repository interface {
	Create(ctx context.Context, task *entity.Task) error
	GetByID(ctx context.Context, userID uint64, taskID uint64) (*entity.Task, error)
	List(ctx context.Context, userID uint64, query ListQuery) ([]ListItem, int64, error)
	ListActive(ctx context.Context, userID, beforeID uint64) ([]entity.Task, error)
	ExistsActive(ctx context.Context, userID uint64, activeKey string) (bool, error)

	ListPendingIDs(ctx context.Context, taskType string, afterID uint64, limit int) ([]uint64, error)
	Start(ctx context.Context, taskID uint64, stage string) (*entity.Task, error)
	UpdateStage(ctx context.Context, taskID uint64, stage string) (*entity.Task, error)
	Finish(ctx context.Context, taskID uint64, status string, errorMessage string) (*entity.Task, error)
	FailInterrupted(ctx context.Context, resumableType, errorMessage string) (int64, error)

	CreateLog(ctx context.Context, log *entity.TaskLog) error
	ListLogs(ctx context.Context, taskID uint64, afterID uint64, limit int) ([]entity.TaskLog, error)
}

type ListQuery struct {
	Page          int
	PageSize      int
	Type          string
	Status        string
	ResourceType  string
	ResourceID    uint64
	CreatedFrom   time.Time
	CreatedBefore time.Time
}

type ListItem struct {
	entity.Task
	ResourceName string
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// Create 写入任务，唯一键保证每台服务器最多一个活跃任务。
func (r *repository) Create(ctx context.Context, task *entity.Task) error {
	return repo.WrapError(r.getDB(ctx).Create(task).Error)
}

// GetByID 按用户和任务 ID 查询任务。
func (r *repository) GetByID(ctx context.Context, userID uint64, taskID uint64) (*entity.Task, error) {
	return repo.First[entity.Task](r.getDB(ctx), "id = ? AND user_id = ?", taskID, userID)
}

// List 按用户、任务类型、状态和关联资源分页查询任务。
func (r *repository) List(ctx context.Context, userID uint64, query ListQuery) ([]ListItem, int64, error) {
	db := r.getDB(ctx).
		Model(&entity.Task{}).
		Where("task.user_id = ?", userID)

	if query.Type != "" {
		db = db.Where("task.type = ?", query.Type)
	}
	if query.Status != "" {
		db = db.Where("task.status = ?", query.Status)
	}
	if query.ResourceType != "" {
		db = db.Where("resource_type = ?", query.ResourceType)
	}
	if query.ResourceID != 0 {
		db = db.Where("resource_id = ?", query.ResourceID)
	}
	if !query.CreatedFrom.IsZero() {
		db = db.Where("task.created_at >= ?", query.CreatedFrom.Local())
	}
	if !query.CreatedBefore.IsZero() {
		db = db.Where("task.created_at < ?", query.CreatedBefore.Local())
	}

	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, repo.WrapError(err)
	}

	// 仅关联当前用户的资源，资源删除后仍保留历史任务。
	var tasks []ListItem
	err := db.
		Select("task.*, COALESCE(server.name, dst.name, '') AS resource_name").
		Joins("LEFT JOIN server ON task.resource_type = ? AND server.id = task.resource_id AND server.user_id = task.user_id", entity.TaskResourceServer).
		Joins("LEFT JOIN dst ON task.resource_type = ? AND dst.id = task.resource_id AND dst.user_id = task.user_id", entity.TaskResourceDst).
		Order("task.id DESC").
		Offset((query.Page - 1) * query.PageSize).
		Limit(query.PageSize).
		Find(&tasks).Error

	if err != nil {
		return nil, 0, repo.WrapError(err)
	}

	return tasks, total, nil
}

// ListActive 按 ID 倒序分批查询用户的活跃任务。
func (r *repository) ListActive(ctx context.Context, userID, beforeID uint64) ([]entity.Task, error) {
	db := r.getDB(ctx).Where("user_id = ? AND status IN ?", userID, []string{entity.TaskStatusPending, entity.TaskStatusRunning})
	if beforeID > 0 {
		db = db.Where("id < ?", beforeID)
	}
	var tasks []entity.Task
	err := db.Order("id DESC").Limit(100).Find(&tasks).Error
	return tasks, repo.WrapError(err)
}

// ExistsActive 判断用户是否有占用指定互斥键的任务。
func (r *repository) ExistsActive(ctx context.Context, userID uint64, activeKey string) (bool, error) {
	var count int64
	err := r.getDB(ctx).Model(&entity.Task{}).Where("user_id = ? AND active_key = ?", userID, activeKey).Count(&count).Error
	return count > 0, repo.WrapError(err)
}

// ListPendingIDs 按 ID 升序分批查询指定类型的待执行任务 ID。
func (r *repository) ListPendingIDs(ctx context.Context, taskType string, afterID uint64, limit int) ([]uint64, error) {
	var ids []uint64
	err := r.getDB(ctx).Model(&entity.Task{}).
		Where("type = ? AND status = ? AND id > ?", taskType, entity.TaskStatusPending, afterID).
		Order("id ASC").Limit(limit).Pluck("id", &ids).Error
	return ids, repo.WrapError(err)
}

// Start 将待执行任务置为运行中并记录开始时间。
func (r *repository) Start(ctx context.Context, taskID uint64, stage string) (*entity.Task, error) {
	return r.transit(ctx, taskID, []string{entity.TaskStatusPending}, map[string]any{
		"status":     entity.TaskStatusRunning,
		"stage":      stage,
		"started_at": time.Now(),
	})
}

// UpdateStage 仅更新运行中任务的执行阶段。
func (r *repository) UpdateStage(ctx context.Context, taskID uint64, stage string) (*entity.Task, error) {
	return r.transit(ctx, taskID, []string{entity.TaskStatusRunning}, map[string]any{"stage": stage})
}

// Finish 结束待执行或运行中的任务，释放互斥键。
func (r *repository) Finish(ctx context.Context, taskID uint64, status string, errorMessage string) (*entity.Task, error) {
	return r.transit(ctx, taskID, []string{entity.TaskStatusPending, entity.TaskStatusRunning}, finishFields(status, errorMessage))
}

// FailInterrupted 将运行中和不可恢复的待执行任务标记为失败。
func (r *repository) FailInterrupted(ctx context.Context, resumableType, errorMessage string) (int64, error) {
	result := r.getDB(ctx).Model(&entity.Task{}).
		Where("status = ? OR (status = ? AND type <> ?)", entity.TaskStatusRunning, entity.TaskStatusPending, resumableType).
		Updates(finishFields(entity.TaskStatusFailed, errorMessage))
	return result.RowsAffected, repo.WrapError(result.Error)
}

// CreateLog 追加一条任务日志。
func (r *repository) CreateLog(ctx context.Context, log *entity.TaskLog) error {
	return repo.WrapError(r.getDB(ctx).Create(log).Error)
}

// ListLogs 按 ID 升序读取游标之后的任务日志。
func (r *repository) ListLogs(ctx context.Context, taskID uint64, afterID uint64, limit int) ([]entity.TaskLog, error) {
	var logs []entity.TaskLog
	err := r.getDB(ctx).
		Where("task_id = ? AND id > ?", taskID, afterID).
		Order("id ASC").
		Limit(limit).
		Find(&logs).Error
	return logs, repo.WrapError(err)
}

// getDB 优先使用当前事务，否则返回绑定上下文的数据库连接。
func (r *repository) getDB(ctx context.Context) *gorm.DB {
	return repo.GetDBFromCtx(ctx, r.db)
}

// finishFields 生成任务终态更新字段并将互斥键置空。
func finishFields(status, errorMessage string) map[string]any {
	return map[string]any{
		"status":        status,
		"error_message": errorMessage,
		"active_key":    nil,
		"finished_at":   time.Now(),
	}
}

// transit 按原状态条件更新并返回任务，未命中时报告状态冲突。
func (r *repository) transit(ctx context.Context, taskID uint64, from []string, updates map[string]any) (*entity.Task, error) {
	var task entity.Task
	result := r.getDB(ctx).Model(&task).Clauses(clause.Returning{}).
		Where("id = ? AND status IN ?", taskID, from).
		Updates(updates)
	if result.Error != nil {
		return nil, repo.WrapError(result.Error)
	}
	if result.RowsAffected == 0 {
		return nil, ErrStatusConflict
	}
	return &task, nil
}
