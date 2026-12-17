package gameenv

import (
	"context"
	"game-panel/internal/model/entity"
	repo "game-panel/internal/repository"
	"gorm.io/gorm"
)

type Repository interface {
	List(ctx context.Context) ([]entity.GameEnv, error)
	FindByCode(ctx context.Context, code string) (*entity.GameEnv, error)
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// List 按 ID 升序查询游戏环境。
func (r *repository) List(ctx context.Context) ([]entity.GameEnv, error) {
	var envs []entity.GameEnv
	err := repo.GetDBFromCtx(ctx, r.db).Order("id ASC").Find(&envs).Error
	return envs, repo.WrapError(err)
}

// FindByCode 按游戏编码查找部署环境。
func (r *repository) FindByCode(ctx context.Context, code string) (*entity.GameEnv, error) {
	return repo.First[entity.GameEnv](repo.GetDBFromCtx(ctx, r.db), "code = ?", code)
}
