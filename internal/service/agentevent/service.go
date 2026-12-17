package agentevent

import (
	"context"
	"errors"
	"game-panel/internal/model/entity"
	"game-panel/internal/model/response"
	"game-panel/internal/protocol"
	"game-panel/internal/repository"
	"game-panel/internal/repository/cache"
	serverrepo "game-panel/internal/repository/server"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	queryTimeout = 5 * time.Second
	maxCPU       = 4096
	maxOSName    = 128
)

var archPattern = regexp.MustCompile(`^[a-z0-9]{1,16}$`)

type Service interface {
	OnSysInfo(serverID uint64, info protocol.SysInfo)
	OnMetrics(serverID uint64, metrics protocol.Metrics)
	OnOnline(serverID uint64)
	OnOffline(serverID uint64)
	OnDisconnected(serverID uint64, err error)
}

type Notifier interface {
	Publish(userID uint64, eventType string, data any)
}

type service struct {
	serverRepo   serverrepo.Repository
	metricsCache cache.MetricsCache
	notifier     Notifier
	owners       sync.Map
}

func NewService(serverRepo serverrepo.Repository, metricsCache cache.MetricsCache, notifier Notifier) Service {
	return &service{serverRepo: serverRepo, metricsCache: metricsCache, notifier: notifier}
}

// OnSysInfo 校正并保存系统配置，推送给服务器所属用户。
func (s *service) OnSysInfo(serverID uint64, info protocol.SysInfo) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	fields := sanitizeSysInfo(info)
	err := s.serverRepo.UpdateSysInfo(ctx, serverID, fields)
	if errors.Is(err, repository.ErrNotFound) {
		return
	}
	if err != nil {
		slog.ErrorContext(ctx, "服务器配置保存失败", "serverID", serverID, "error", err)
		return
	}

	userID, ok := s.ownerID(ctx, serverID)
	if !ok {
		return
	}
	s.notifier.Publish(userID, response.EventSysInfo, response.SysInfoResp{
		ServerID: serverID,
		CPU:      fields.CPU,
		RAM:      fields.RAM,
		Disk:     fields.Disk,
		OSName:   fields.OSName,
		Arch:     fields.Arch,
	})
}

// OnMetrics 缓存并推送资源采样，缓存失败时仍推送实时数据。
func (s *service) OnMetrics(serverID uint64, metrics protocol.Metrics) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	userID, ok := s.ownerID(ctx, serverID)
	if !ok {
		return
	}
	m := sanitizeMetrics(metrics, time.Now())
	if err := s.metricsCache.Add(ctx, serverID, m); err != nil {
		slog.WarnContext(ctx, "资源使用情况保存失败", "serverID", serverID, "error", err)
	}
	s.notifier.Publish(userID, response.EventMetrics, response.ServerMetricsResp{
		ServerID:    serverID,
		MetricsResp: *response.ToMetricsResp(&m),
	})
}

// OnOnline 记录 Agent 上线并推送在线状态。
func (s *service) OnOnline(serverID uint64) {
	slog.Info("agent 上线", "serverID", serverID)
	s.publishStatus(serverID, true)
}

// OnOffline 推送 Agent 下线状态并清除归属缓存。
func (s *service) OnOffline(serverID uint64) {
	slog.Info("agent 下线", "serverID", serverID)
	s.publishStatus(serverID, false)
	s.owners.Delete(serverID)
}

// OnDisconnected 记录 Agent 断开连接的原因。
func (s *service) OnDisconnected(serverID uint64, err error) {
	if err == nil {
		slog.Info("agent 连接关闭", "serverID", serverID)
		return
	}
	slog.Warn("agent 连接异常断开", "serverID", serverID, "error", err)
}

// publishStatus 向服务器所属用户推送 Agent 在线状态。
func (s *service) publishStatus(serverID uint64, isOnline bool) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	userID, ok := s.ownerID(ctx, serverID)
	if !ok {
		return
	}
	s.notifier.Publish(userID, response.EventAgentStatus, response.AgentStatusResp{ServerID: serverID, IsOnline: isOnline})
}

// ownerID 查询并缓存在线服务器的所属用户，避免每次心跳查库。
func (s *service) ownerID(ctx context.Context, serverID uint64) (uint64, bool) {
	if userID, ok := s.owners.Load(serverID); ok {
		return userID.(uint64), true
	}
	server, err := s.serverRepo.FindByID(ctx, serverID)
	if errors.Is(err, repository.ErrNotFound) {
		return 0, false
	}
	if err != nil {
		slog.WarnContext(ctx, "服务器查询失败，跳过推送", "serverID", serverID, "error", err)
		return 0, false
	}
	s.owners.Store(serverID, server.UserID)
	return server.UserID, true
}

// sanitizeSysInfo 修正异常硬件参数并限制系统名称和架构字段的取值。
func sanitizeSysInfo(info protocol.SysInfo) serverrepo.SysInfoFields {
	fields := serverrepo.SysInfoFields{
		CPU:    info.CPU,
		RAM:    max(info.RAM, 0),
		Disk:   max(info.Disk, 0),
		OSName: strings.TrimSpace(strings.ToValidUTF8(info.OSName, "")),
		Arch:   info.Arch,
	}
	if fields.CPU < 0 || fields.CPU > maxCPU {
		fields.CPU = 0
	}
	if utf8.RuneCountInString(fields.OSName) > maxOSName {
		fields.OSName = string([]rune(fields.OSName)[:maxOSName])
	}
	if !archPattern.MatchString(fields.Arch) {
		fields.Arch = ""
	}
	return fields
}

// sanitizeMetrics 将 CPU 使用率限制在 0% 至 100%，其余指标下限为零。
func sanitizeMetrics(m protocol.Metrics, now time.Time) entity.ServerMetrics {
	return entity.ServerMetrics{
		Time:       now,
		CPUPercent: min(max(m.CPUPercent, 0), 100),
		RAMUsed:    max(m.RAMUsed, 0),
		DiskUsed:   max(m.DiskUsed, 0),
		Load1:      max(m.Load1, 0),
		NetRx:      max(m.NetRx, 0),
		NetTx:      max(m.NetTx, 0),
	}
}
