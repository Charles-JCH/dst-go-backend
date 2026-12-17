package user

import (
	"context"
	"errors"
	"game-panel/internal/model/entity"
	repo "game-panel/internal/repository"
	"gorm.io/gorm"
)

var ErrTokenVersionConflict = errors.New("用户令牌版本已变更")

type Repository interface {
	Create(ctx context.Context, user *entity.User) error
	GetByID(ctx context.Context, userID uint64) (*entity.User, error)
	GetByUsername(ctx context.Context, username string) (*entity.User, error)
	GetByPhone(ctx context.Context, phone string) (*entity.User, error)
	UpdatePassword(ctx context.Context, userID uint64, passwordHash string, tokenVersion uint64) error
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// Create 写入用户记录。
func (r *repository) Create(ctx context.Context, user *entity.User) error {
	return repo.WrapError(r.getDB(ctx).Create(user).Error)
}

// GetByID 按用户 ID 查询账号。
func (r *repository) GetByID(ctx context.Context, userID uint64) (*entity.User, error) {
	return repo.First[entity.User](r.getDB(ctx), "id = ?", userID)
}

// GetByUsername 按用户名查询账号。
func (r *repository) GetByUsername(ctx context.Context, username string) (*entity.User, error) {
	return repo.First[entity.User](r.getDB(ctx), "username = ?", username)
}

// GetByPhone 按手机号查询账号。
func (r *repository) GetByPhone(ctx context.Context, phone string) (*entity.User, error) {
	return repo.First[entity.User](r.getDB(ctx), "phone = ?", phone)
}

// UpdatePassword 按令牌版本更新密码并递增版本，防止重复重置。
func (r *repository) UpdatePassword(ctx context.Context, userID uint64, passwordHash string, tokenVersion uint64) error {
	result := r.getDB(ctx).
		Model(&entity.User{}).
		Where("id = ? AND token_version = ?", userID, tokenVersion).
		Updates(map[string]any{
			"password":      passwordHash,
			"token_version": gorm.Expr("token_version + 1"),
		})
	if result.Error != nil {
		return repo.WrapError(result.Error)
	}
	if result.RowsAffected > 0 {
		return nil
	}
	_, err := r.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	return ErrTokenVersionConflict
}

// getDB 优先使用当前事务，否则返回绑定上下文的数据库连接。
func (r *repository) getDB(ctx context.Context) *gorm.DB {
	return repo.GetDBFromCtx(ctx, r.db)
}
