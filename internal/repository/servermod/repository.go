package servermod

import (
	"context"
	"game-panel/internal/model/entity"
	repo "game-panel/internal/repository"
	"gorm.io/gorm"
)

type Repository interface {
	Create(ctx context.Context, mod *entity.ServerMod) error
	ListModIDs(ctx context.Context, userID, serverID uint64, gameCode string, page, pageSize int) ([]string, int64, error)
	FindAdded(ctx context.Context, userID, serverID uint64, gameCode string, ids []string) (map[string]bool, error)
	Delete(ctx context.Context, userID uint64, serverID uint64, gameCode string, modID string) error

	DeleteByServer(ctx context.Context, userID, serverID uint64) error
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// Create 建立服务器、游戏和模组之间的关联。
func (r *repository) Create(ctx context.Context, mod *entity.ServerMod) error {
	return repo.WrapError(r.getDB(ctx).Create(mod).Error)
}

// ListModIDs 按添加顺序分页查询服务器上的模组 ID。
func (r *repository) ListModIDs(ctx context.Context, userID, serverID uint64, gameCode string, page, pageSize int) ([]string, int64, error) {
	db := r.getDB(ctx).Model(&entity.ServerMod{}).Where("user_id = ? AND server_id = ? AND game_code = ?", userID, serverID, gameCode)
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, repo.WrapError(err)
	}
	ids := make([]string, 0, pageSize)
	err := db.Order("id ASC").Offset((page-1)*pageSize).Limit(pageSize).Pluck("mod_id", &ids).Error
	return ids, total, repo.WrapError(err)
}

// FindAdded 从候选模组中筛出服务器已添加的 ID。
func (r *repository) FindAdded(ctx context.Context, userID, serverID uint64, gameCode string, ids []string) (map[string]bool, error) {
	added := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return added, nil
	}
	var found []string
	err := r.getDB(ctx).Model(&entity.ServerMod{}).
		Where("user_id = ? AND server_id = ? AND game_code = ? AND mod_id IN ?", userID, serverID, gameCode, ids).
		Pluck("mod_id", &found).Error
	if err != nil {
		return nil, repo.WrapError(err)
	}
	for _, id := range found {
		added[id] = true
	}
	return added, nil
}

// Delete 删除服务器与指定游戏模组的关联。
func (r *repository) Delete(ctx context.Context, userID uint64, serverID uint64, gameCode string, modID string) error {
	result := r.getDB(ctx).
		Where("user_id = ? AND server_id = ? AND game_code = ? AND mod_id = ?", userID, serverID, gameCode, modID).
		Delete(&entity.ServerMod{})
	return repo.RequireAffected(result)
}

// DeleteByServer 删除服务器的全部模组关联。
func (r *repository) DeleteByServer(ctx context.Context, userID, serverID uint64) error {
	return repo.WrapError(r.getDB(ctx).Where("user_id = ? AND server_id = ?", userID, serverID).Delete(&entity.ServerMod{}).Error)
}

// getDB 优先使用当前事务，否则返回绑定上下文的数据库连接。
func (r *repository) getDB(ctx context.Context) *gorm.DB {
	return repo.GetDBFromCtx(ctx, r.db)
}
