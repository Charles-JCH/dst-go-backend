package server

import (
	"context"
	"errors"
	"game-panel/internal/apperr"
	"game-panel/internal/model/entity"
	"game-panel/internal/model/request"
	"game-panel/internal/model/response"
	"game-panel/internal/platform/crypto"
	"game-panel/internal/repository"
	"game-panel/internal/repository/cache"
	dstrepo "game-panel/internal/repository/dst"
	serverrepo "game-panel/internal/repository/server"
	servermodrepo "game-panel/internal/repository/servermod"
	"game-panel/internal/service/agentinstall"
	taskservice "game-panel/internal/service/task"
	"log/slog"
	"net/netip"
	"strings"
	"time"
)

const metricsFreshness = 2 * time.Minute

type Service interface {
	Create(ctx context.Context, userID uint64, req *request.CreateServerReq) (*response.ServerResp, error)
	GetByID(ctx context.Context, userID uint64, serverID uint64) (*response.ServerResp, error)
	List(ctx context.Context, userID uint64, req *request.ListServerReq) (*response.ServerListResp, error)
	Update(ctx context.Context, userID uint64, serverID uint64, req *request.UpdateServerReq) error
	Delete(ctx context.Context, userID uint64, serverID uint64) error
	InstallAgent(ctx context.Context, userID uint64, serverID uint64) (*response.TaskResp, error)
	ListMetrics(ctx context.Context, userID uint64, serverID uint64) (*response.MetricsListResp, error)
}

type AgentConn interface {
	IsOnline(serverID uint64) bool
	Uninstall(serverID uint64) error
	Disconnect(serverID uint64)
}

type service struct {
	dstRepo       dstrepo.Repository
	serverRepo    serverrepo.Repository
	serverModRepo servermodrepo.Repository
	tasks         taskservice.Service
	metricsCache  cache.MetricsCache
	txManager     repository.Transaction
	encryptor     crypto.Encryptor
	installer     agentinstall.Service
	agent         AgentConn
}

func NewService(
	dstRepo dstrepo.Repository,
	serverRepo serverrepo.Repository,
	serverModRepo servermodrepo.Repository,
	tasks taskservice.Service,
	metricsCache cache.MetricsCache,
	txManager repository.Transaction,
	encryptor crypto.Encryptor,
	installer agentinstall.Service,
	agent AgentConn,
) Service {
	return &service{
		dstRepo:       dstRepo,
		serverRepo:    serverRepo,
		serverModRepo: serverModRepo,
		tasks:         tasks,
		metricsCache:  metricsCache,
		txManager:     txManager,
		encryptor:     encryptor,
		installer:     installer,
		agent:         agent,
	}
}

// Create 同一事务内写入服务器和安装任务，提交后再入队。
func (s *service) Create(ctx context.Context, userID uint64, req *request.CreateServerReq) (*response.ServerResp, error) {
	name := strings.TrimSpace(req.Name)

	addr, err := netip.ParseAddr(req.IP)
	if err != nil || addr.Zone() != "" {
		return nil, apperr.BadRequest("服务器IP无效")
	}
	ip := addr.Unmap().String()

	password, err := s.encryptor.Encrypt(req.Password)
	if err != nil {
		return nil, apperr.InternalWithLog(ctx, "SSH密码加密失败", "服务器创建失败", err)
	}
	server := &entity.Server{
		Name:     name,
		IP:       ip,
		Port:     req.Port,
		Username: req.Username,
		Password: password,
		GameEnv:  []entity.GameEnvRef{},
		UserID:   userID,
	}

	installTask, err := s.tasks.Create(ctx, func(txCtx context.Context) (*taskservice.Spec, error) {
		err := s.serverRepo.Create(txCtx, server)
		if errors.Is(err, repository.ErrDuplicate) {
			return nil, apperr.Conflict("该IP和SSH端口的服务器已存在")
		}
		if err != nil {
			return nil, err
		}
		return newInstallTask(userID, server.ID), nil
	})
	if err != nil {
		return nil, err
	}
	s.installer.Enqueue(installTask.ID)
	return &s.toResps(ctx, []entity.Server{*server})[0], nil
}

// GetByID 查询用户的服务器详情及最新资源用量。
func (s *service) GetByID(ctx context.Context, userID uint64, serverID uint64) (*response.ServerResp, error) {
	server, err := s.serverRepo.GetByID(ctx, userID, serverID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.NotFound("服务器不存在")
	}
	if err != nil {
		return nil, apperr.Internal(ctx, "服务器查询失败", err, "userID", userID, "serverID", serverID)
	}
	return &s.toResps(ctx, []entity.Server{*server})[0], nil
}

// List 分页查询服务器并补充在线状态和资源用量。
func (s *service) List(ctx context.Context, userID uint64, req *request.ListServerReq) (*response.ServerListResp, error) {
	servers, total, err := s.serverRepo.List(ctx, userID, req.Page, req.PageSize)
	if err != nil {
		return nil, apperr.Internal(ctx, "服务器列表查询失败", err, "userID", userID)
	}
	return &response.ServerListResp{
		List:     s.toResps(ctx, servers),
		Total:    total,
		Page:     req.Page,
		PageSize: req.PageSize,
	}, nil
}

// Update 更新服务器信息，重设 SSH 密码时清除原主机公钥。
func (s *service) Update(ctx context.Context, userID uint64, serverID uint64, req *request.UpdateServerReq) error {
	name := strings.TrimSpace(req.Name)

	fields := serverrepo.UpdateFields{Name: name}
	if req.Password != nil {
		password, err := s.encryptor.Encrypt(*req.Password)
		if err != nil {
			return apperr.InternalWithLog(ctx, "SSH密码加密失败", "服务器更新失败", err, "userID", userID, "serverID", serverID)
		}
		empty := ""
		fields.Password = &password
		fields.SSHHostKey = &empty
	}

	err := s.serverRepo.Update(ctx, userID, serverID, fields)
	if errors.Is(err, repository.ErrNotFound) {
		return apperr.NotFound("服务器不存在")
	}
	if err != nil {
		return apperr.Internal(ctx, "服务器更新失败", err, "userID", userID, "serverID", serverID)
	}
	return nil
}

// Delete 删除空闲且无存档的服务器，提交后通知在线 Agent 卸载。
func (s *service) Delete(ctx context.Context, userID uint64, serverID uint64) error {
	err := s.txManager.ExecTx(ctx, func(txCtx context.Context) error {
		if err := s.tasks.CheckIdle(txCtx, userID, serverID); err != nil {
			return err
		}
		if err := s.serverRepo.Delete(txCtx, userID, serverID); err != nil {
			return err
		}
		if err := s.dstRepo.DeleteServerInits(txCtx, userID, serverID); err != nil {
			return err
		}
		return s.serverModRepo.DeleteByServer(txCtx, userID, serverID)
	})
	var bizErr *apperr.BizError
	if errors.As(err, &bizErr) {
		return bizErr
	}
	if errors.Is(err, serverrepo.ErrServerHasDst) {
		return apperr.Conflict("服务器下仍有存档，请先删除存档")
	}
	if errors.Is(err, repository.ErrNotFound) {
		return apperr.NotFound("服务器不存在")
	}
	if err != nil {
		return apperr.Internal(ctx, "服务器删除失败", err, "userID", userID, "serverID", serverID)
	}

	if s.agent.IsOnline(serverID) {
		if err := s.agent.Uninstall(serverID); err != nil {
			slog.WarnContext(ctx, "Agent 卸载通知发送失败", "serverID", serverID, "error", err)
		}
	}
	s.agent.Disconnect(serverID)
	if err := s.metricsCache.Delete(ctx, serverID); err != nil {
		slog.WarnContext(ctx, "资源使用情况清理失败", "serverID", serverID, "error", err)
	}
	return nil
}

// InstallAgent 为用户的服务器安排 Agent 安装或升级任务。
func (s *service) InstallAgent(ctx context.Context, userID uint64, serverID uint64) (*response.TaskResp, error) {
	installTask, err := s.tasks.Create(ctx, func(txCtx context.Context) (*taskservice.Spec, error) {
		_, err := s.serverRepo.GetByID(txCtx, userID, serverID)
		if errors.Is(err, repository.ErrNotFound) {
			return nil, apperr.NotFound("服务器不存在")
		}
		if err != nil {
			return nil, err
		}
		spec := newInstallTask(userID, serverID)
		if s.agent.IsOnline(serverID) {
			spec.TaskName = "更新 Agent"
		}
		return spec, nil
	})
	if err != nil {
		return nil, err
	}
	s.installer.Enqueue(installTask.ID)
	return response.ToTaskResp(installTask), nil
}

// ListMetrics 校验服务器归属后查询保留期内的历史采样。
func (s *service) ListMetrics(ctx context.Context, userID uint64, serverID uint64) (*response.MetricsListResp, error) {
	_, err := s.serverRepo.GetByID(ctx, userID, serverID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.NotFound("服务器不存在")
	}
	if err != nil {
		return nil, apperr.InternalWithLog(ctx, "服务器查询失败", "资源使用情况查询失败", err, "userID", userID, "serverID", serverID)
	}

	metrics, err := s.metricsCache.List(ctx, serverID, time.Now().Add(-cache.MetricsRetention))
	if err != nil {
		return nil, apperr.Internal(ctx, "资源使用情况查询失败", err, "serverID", serverID)
	}
	list := make([]response.MetricsResp, 0, len(metrics))
	for i := range metrics {
		list = append(list, *response.ToMetricsResp(&metrics[i]))
	}
	return &response.MetricsListResp{List: list}, nil
}

func newInstallTask(userID, serverID uint64) *taskservice.Spec {
	return &taskservice.Spec{
		UserID:       userID,
		ServerID:     serverID,
		TaskName:     "安装 Agent",
		TaskType:     entity.TaskTypeAgentInstall,
		ResourceType: entity.TaskResourceServer,
		ResourceID:   serverID,
	}
}

// toResps 批量组装服务器响应，仅为在线服务器附加有效采样。
func (s *service) toResps(ctx context.Context, servers []entity.Server) []response.ServerResp {
	onlineIDs := make([]uint64, 0, len(servers))
	for i := range servers {
		if s.agent.IsOnline(servers[i].ID) {
			onlineIDs = append(onlineIDs, servers[i].ID)
		}
	}
	latest, err := s.metricsCache.Latest(ctx, onlineIDs)
	if err != nil {
		slog.WarnContext(ctx, "资源使用情况查询失败", "error", err)
	}

	list := make([]response.ServerResp, 0, len(servers))
	for i := range servers {
		var metrics *entity.ServerMetrics
		if m, ok := latest[servers[i].ID]; ok && time.Since(m.Time) <= metricsFreshness {
			metrics = &m
		}
		list = append(list, *response.ToServerResp(&servers[i], s.agent.IsOnline(servers[i].ID), metrics))
	}
	return list
}
