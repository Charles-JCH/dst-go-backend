package server

import (
	"context"
	"errors"
	"game-panel/internal/model/entity"
	repo "game-panel/internal/repository"
	"gorm.io/gorm"
)

var ErrServerHasDst = errors.New("服务器仍有关联存档")

type Repository interface {
	Create(ctx context.Context, server *entity.Server) error
	GetByID(ctx context.Context, userID uint64, serverID uint64) (*entity.Server, error)
	List(ctx context.Context, userID uint64, page int, pageSize int) ([]entity.Server, int64, error)
	Update(ctx context.Context, userID uint64, serverID uint64, fields UpdateFields) error
	Delete(ctx context.Context, userID uint64, serverID uint64) error

	FindByID(ctx context.Context, serverID uint64) (*entity.Server, error)
	AgentTokenVersion(ctx context.Context, serverID uint64) (uint64, error)
	SetSSHHostKey(ctx context.Context, serverID uint64, hostKey string) error
	IncrAgentTokenVersion(ctx context.Context, serverID uint64) (uint64, error)
	UpdateSysInfo(ctx context.Context, serverID uint64, fields SysInfoFields) error
	AddGameEnv(ctx context.Context, serverID uint64, env entity.GameEnvRef) error
}

type UpdateFields struct {
	Name       string
	Password   *string
	SSHHostKey *string
}

type SysInfoFields struct {
	CPU    int
	RAM    int64
	Disk   int64
	OSName string
	Arch   string
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// Create 写入服务器记录。
func (r *repository) Create(ctx context.Context, server *entity.Server) error {
	return repo.WrapError(r.getDB(ctx).Create(server).Error)
}

// GetByID 按用户和服务器 ID 查询服务器。
func (r *repository) GetByID(ctx context.Context, userID uint64, serverID uint64) (*entity.Server, error) {
	return repo.First[entity.Server](r.getDB(ctx), "id = ? AND user_id = ?", serverID, userID)
}

// List 分页查询用户的服务器。
func (r *repository) List(ctx context.Context, userID uint64, page int, pageSize int) ([]entity.Server, int64, error) {
	db := r.getDB(ctx).
		Model(&entity.Server{}).
		Where("user_id = ?", userID)
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, repo.WrapError(err)
	}
	var servers []entity.Server
	err := db.
		Order("id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&servers).Error
	return servers, total, repo.WrapError(err)
}

// Update 更新服务器名称、SSH 密码或主机公钥。
func (r *repository) Update(ctx context.Context, userID uint64, serverID uint64, fields UpdateFields) error {
	updates := map[string]any{"name": fields.Name}
	if fields.Password != nil {
		updates["password"] = *fields.Password
	}
	if fields.SSHHostKey != nil {
		updates["ssh_host_key"] = *fields.SSHHostKey
	}
	result := r.getDB(ctx).
		Model(&entity.Server{}).
		Where("id = ? AND user_id = ?", serverID, userID).
		Updates(updates)
	return repo.RequireAffected(result)
}

// Delete 仅删除无关联存档的服务器，区分记录缺失和存档占用。
func (r *repository) Delete(ctx context.Context, userID uint64, serverID uint64) error {
	db := r.getDB(ctx)
	dsts := db.Model(&entity.Dst{}).
		Select("1").
		Where("server_id = ?", serverID)
	result := db.
		Where("id = ? AND user_id = ?", serverID, userID).
		Where("NOT EXISTS (?)", dsts).
		Delete(&entity.Server{})
	if result.Error != nil {
		return repo.WrapError(result.Error)
	}
	if result.RowsAffected > 0 {
		return nil
	}
	_, err := r.GetByID(ctx, userID, serverID)
	if err != nil {
		return err
	}
	return ErrServerHasDst
}

// FindByID 按服务器 ID 查询内部任务所需的服务器信息。
func (r *repository) FindByID(ctx context.Context, serverID uint64) (*entity.Server, error) {
	return repo.First[entity.Server](r.getDB(ctx), "id = ?", serverID)
}

// AgentTokenVersion 读取服务器当前的 Agent 令牌版本。
func (r *repository) AgentTokenVersion(ctx context.Context, serverID uint64) (uint64, error) {
	server, err := repo.First[entity.Server](r.getDB(ctx).Select("agent_token_version"), "id = ?", serverID)
	if err != nil {
		return 0, err
	}
	return server.AgentTokenVersion, nil
}

// SetSSHHostKey 仅在尚未记录时写入 SSH 主机公钥。
func (r *repository) SetSSHHostKey(ctx context.Context, serverID uint64, hostKey string) error {
	return repo.WrapError(r.getDB(ctx).
		Model(&entity.Server{}).
		Where("id = ? AND (ssh_host_key IS NULL OR ssh_host_key = '')", serverID).
		Update("ssh_host_key", hostKey).Error)
}

// IncrAgentTokenVersion 递增并返回令牌版本，使旧 Agent 令牌失效。
func (r *repository) IncrAgentTokenVersion(ctx context.Context, serverID uint64) (uint64, error) {
	result := r.getDB(ctx).
		Model(&entity.Server{}).
		Where("id = ?", serverID).
		Update("agent_token_version", gorm.Expr("agent_token_version + 1"))
	if result.Error != nil {
		return 0, repo.WrapError(result.Error)
	}
	if result.RowsAffected == 0 {
		return 0, repo.ErrNotFound
	}
	return r.AgentTokenVersion(ctx, serverID)
}

// UpdateSysInfo 写入 Agent 上报的系统配置，保留用户修改时间。
func (r *repository) UpdateSysInfo(ctx context.Context, serverID uint64, fields SysInfoFields) error {
	result := r.getDB(ctx).
		Model(&entity.Server{}).
		Where("id = ?", serverID).
		UpdateColumns(map[string]any{
			"cpu":     fields.CPU,
			"ram":     fields.RAM,
			"disk":    fields.Disk,
			"os_name": fields.OSName,
			"arch":    fields.Arch,
		})
	return repo.RequireAffected(result)
}

// AddGameEnv 将游戏加入已部署列表，已存在时跳过。
func (r *repository) AddGameEnv(ctx context.Context, serverID uint64, env entity.GameEnvRef) error {
	server, err := r.FindByID(ctx, serverID)
	if err != nil {
		return err
	}
	for _, e := range server.GameEnv {
		if e.Code == env.Code {
			return nil
		}
	}
	return repo.WrapError(r.getDB(ctx).
		Model(&entity.Server{}).
		Where("id = ?", serverID).
		Select("game_env").
		UpdateColumns(&entity.Server{GameEnv: append(server.GameEnv, env)}).Error)
}

// getDB 优先使用当前事务，否则返回绑定上下文的数据库连接。
func (r *repository) getDB(ctx context.Context) *gorm.DB {
	return repo.GetDBFromCtx(ctx, r.db)
}
