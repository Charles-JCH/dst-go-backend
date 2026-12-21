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

var (
	globalIPv6 = netip.MustParsePrefix("2000::/3")
	// IsGlobalUnicast 和 IsPrivate 未排除的共享、文档、测试和协议专用网段。
	specialNetworks = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
	}
)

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

// Create 先验证 SSH，再在同一事务内写入服务器和安装任务，提交后入队。
func (s *service) Create(ctx context.Context, userID uint64, req *request.CreateServerReq) (*response.ServerResp, error) {
	addr, err := netip.ParseAddr(req.IP)
	if err != nil || addr.Zone() != "" {
		return nil, apperr.BadRequest("服务器IP无效")
	}
	addr = addr.Unmap()
	if !isPublicIP(addr) {
		return nil, apperr.BadRequest("请填写服务器的公网 IP")
	}
	server := &entity.Server{
		Name:     strings.TrimSpace(req.Name),
		IP:       addr.String(),
		Port:     req.Port,
		Username: req.Username,
		GameEnv:  []entity.GameEnvRef{},
		UserID:   userID,
	}
	if err := s.setSSHCredentials(ctx, server, req.Password); err != nil {
		return nil, err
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

// Update 只在重新填写 SSH 密码时验证连接，并一起更新密码和主机公钥。
func (s *service) Update(ctx context.Context, userID uint64, serverID uint64, req *request.UpdateServerReq) error {
	fields := serverrepo.UpdateFields{Name: strings.TrimSpace(req.Name)}
	if req.Password != nil {
		server, err := s.serverRepo.GetByID(ctx, userID, serverID)
		if errors.Is(err, repository.ErrNotFound) {
			return apperr.NotFound("服务器不存在")
		}
		if err != nil {
			return apperr.InternalWithLog(ctx, "服务器查询失败", "服务器更新失败", err, "userID", userID, "serverID", serverID)
		}
		// 重装系统后可通过重新填写密码绑定新主机公钥。
		server.SSHHostKey = ""
		if err := s.setSSHCredentials(ctx, server, *req.Password); err != nil {
			return err
		}
		fields.Password = &server.Password
		fields.SSHHostKey = &server.SSHHostKey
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

// isPublicIP 仅用于新增服务器，已有服务器仍使用原地址。
func isPublicIP(addr netip.Addr) bool {
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || (addr.Is6() && !globalIPv6.Contains(addr)) {
		return false
	}
	for _, network := range specialNetworks {
		if network.Contains(addr) {
			return false
		}
	}
	return true
}

// setSSHCredentials 仅在验证通过后设置密码密文和主机公钥。
func (s *service) setSSHCredentials(ctx context.Context, server *entity.Server, password string) error {
	hostKey, err := s.installer.CheckConnection(ctx, server, password)
	if err != nil {
		return err
	}
	encrypted, err := s.encryptor.Encrypt(password)
	if err != nil {
		return apperr.InternalWithLog(ctx, "SSH 密码加密失败", "服务器保存失败", err, "userID", server.UserID)
	}
	server.Password = encrypted
	server.SSHHostKey = hostKey
	return nil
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
