package dst

import (
	"context"
	"encoding/json"
	"game-panel/internal/model/entity"
	repo "game-panel/internal/repository"
	"gorm.io/gorm"
)

type Repository interface {
	CreateInit(ctx context.Context, init *entity.DstInit) error
	GetInit(ctx context.Context, userID, taskID uint64) (*entity.DstInit, error)
	DeleteInit(ctx context.Context, userID, serverID uint64, slot int) error
	DeleteServerInits(ctx context.Context, userID, serverID uint64) error
	MarkWorldApplied(ctx context.Context, userID, dstID, version uint64) error
	Create(ctx context.Context, dst *entity.Dst) error
	GetByID(ctx context.Context, userID uint64, dstID uint64) (*entity.Dst, error)
	List(ctx context.Context, userID uint64, serverID uint64, page int, pageSize int) ([]ListItem, int64, error)
	ListByServer(ctx context.Context, userID uint64, serverID uint64) ([]entity.Dst, error)
	Update(ctx context.Context, userID uint64, dstID uint64, fields UpdateFields) error
	UpdateStatus(ctx context.Context, userID uint64, dstID uint64, status int) error
	UpdateWorld(ctx context.Context, userID uint64, dstID uint64, fields WorldFields) error
	Delete(ctx context.Context, userID uint64, dstID uint64) error
}

type ListItem struct {
	entity.Dst
	ServerName string
}

type UpdateFields struct {
	Name         string
	Description  *string
	MaxPlayers   int
	Mods         *[]string
	Password     *string
	ClusterToken *string
}

type WorldFields struct {
	MasterOverrides *map[string]string
	CavesOverrides  *map[string]string
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// CreateInit 保存槽位初始化成功后的任务记录。
func (r *repository) CreateInit(ctx context.Context, init *entity.DstInit) error {
	return repo.WrapError(r.getDB(ctx).Create(init).Error)
}

// GetInit 按用户和任务 ID 查询初始化记录。
func (r *repository) GetInit(ctx context.Context, userID, taskID uint64) (*entity.DstInit, error) {
	return repo.First[entity.DstInit](r.getDB(ctx), "user_id = ? AND task_id = ?", userID, taskID)
}

// DeleteInit 删除指定槽位的初始化记录。
func (r *repository) DeleteInit(ctx context.Context, userID, serverID uint64, slot int) error {
	return repo.WrapError(r.getDB(ctx).Where("user_id = ? AND server_id = ? AND slot = ?", userID, serverID, slot).Delete(&entity.DstInit{}).Error)
}

// DeleteServerInits 删除服务器下所有槽位的初始化记录。
func (r *repository) DeleteServerInits(ctx context.Context, userID, serverID uint64) error {
	return repo.WrapError(r.getDB(ctx).Where("user_id = ? AND server_id = ?", userID, serverID).Delete(&entity.DstInit{}).Error)
}

// Create 写入新存档记录。
func (r *repository) Create(ctx context.Context, dst *entity.Dst) error {
	return repo.WrapError(r.getDB(ctx).Create(dst).Error)
}

// GetByID 按用户和存档 ID 查询存档。
func (r *repository) GetByID(ctx context.Context, userID uint64, dstID uint64) (*entity.Dst, error) {
	return repo.First[entity.Dst](r.getDB(ctx), "id = ? AND user_id = ?", dstID, userID)
}

// List 分页查询用户存档并关联服务器名称。
func (r *repository) List(ctx context.Context, userID uint64, serverID uint64, page int, pageSize int) ([]ListItem, int64, error) {
	db := r.getDB(ctx).Model(&entity.Dst{}).Where("dst.user_id = ?", userID)
	if serverID != 0 {
		db = db.Where("dst.server_id = ?", serverID)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, repo.WrapError(err)
	}
	var dsts []ListItem
	if err := db.Select("dst.*, server.name AS server_name").
		Joins("JOIN server ON server.id = dst.server_id AND server.user_id = dst.user_id").
		Order("dst.server_id ASC, dst.slot ASC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&dsts).Error; err != nil {
		return nil, 0, repo.WrapError(err)
	}
	return dsts, total, nil
}

// ListByServer 按槽位顺序查询服务器各存档的模组列表。
func (r *repository) ListByServer(ctx context.Context, userID uint64, serverID uint64) ([]entity.Dst, error) {
	dsts := make([]entity.Dst, 0)
	err := r.getDB(ctx).Select("slot", "mods").
		Where("user_id = ? AND server_id = ?", userID, serverID).
		Order("slot ASC").
		Find(&dsts).Error
	return dsts, repo.WrapError(err)
}

// Update 更新存档的指定配置字段。
func (r *repository) Update(ctx context.Context, userID uint64, dstID uint64, fields UpdateFields) error {
	updates := map[string]any{
		"name":        fields.Name,
		"max_players": fields.MaxPlayers,
	}
	if fields.Description != nil {
		updates["description"] = *fields.Description
	}
	if fields.Mods != nil {
		mods := *fields.Mods
		if mods == nil {
			mods = []string{}
		}
		modsJSON, err := json.Marshal(mods)
		if err != nil {
			return err
		}
		updates["mods"] = string(modsJSON)
	}
	if fields.Password != nil {
		updates["password"] = *fields.Password
	}
	if fields.ClusterToken != nil {
		updates["cluster_token"] = *fields.ClusterToken
	}
	result := r.getDB(ctx).
		Model(&entity.Dst{}).
		Where("id = ? AND user_id = ?", dstID, userID).
		Updates(updates)
	return repo.RequireAffected(result)
}

// UpdateStatus 更新用户存档的运行状态。
func (r *repository) UpdateStatus(ctx context.Context, userID uint64, dstID uint64, status int) error {
	result := r.getDB(ctx).
		Model(&entity.Dst{}).
		Where("id = ? AND user_id = ?", dstID, userID).
		Update("status", status)
	return repo.RequireAffected(result)
}

// UpdateWorld 保存分片设置，递增世界版本并标记为待应用。
func (r *repository) UpdateWorld(ctx context.Context, userID uint64, dstID uint64, fields WorldFields) error {
	updates := map[string]any{}
	for column, overrides := range map[string]*map[string]string{
		"master_overrides": fields.MasterOverrides,
		"caves_overrides":  fields.CavesOverrides,
	} {
		if overrides == nil {
			continue
		}
		value := *overrides
		if value == nil {
			value = map[string]string{}
		}
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		updates[column] = string(data)
	}
	updates["is_world_pending"] = true
	updates["world_version"] = gorm.Expr("world_version + 1")
	result := r.getDB(ctx).
		Model(&entity.Dst{}).
		Where("id = ? AND user_id = ?", dstID, userID).
		Updates(updates)
	return repo.RequireAffected(result)
}

// MarkWorldApplied 仅清除与下发版本匹配的待应用标记。
func (r *repository) MarkWorldApplied(ctx context.Context, userID, dstID, version uint64) error {
	return repo.WrapError(r.getDB(ctx).Model(&entity.Dst{}).
		Where("user_id = ? AND id = ? AND world_version = ? AND is_world_pending = ?", userID, dstID, version, true).
		Update("is_world_pending", false).Error)
}

// Delete 删除当前用户的指定存档记录。
func (r *repository) Delete(ctx context.Context, userID uint64, dstID uint64) error {
	result := r.getDB(ctx).
		Where("id = ? AND user_id = ?", dstID, userID).
		Delete(&entity.Dst{})
	return repo.RequireAffected(result)
}

// getDB 优先使用当前事务，否则返回绑定上下文的数据库连接。
func (r *repository) getDB(ctx context.Context) *gorm.DB {
	return repo.GetDBFromCtx(ctx, r.db)
}
