package agentauth

import (
	"context"
	"errors"
	"game-panel/internal/apperr"
	"game-panel/internal/platform/jwt"
	"game-panel/internal/repository"
	serverrepo "game-panel/internal/repository/server"
)

type Service interface {
	Authenticate(ctx context.Context, token string) (uint64, error)
	CheckServer(ctx context.Context, serverID uint64) error
}

type service struct {
	tokens     jwt.TokenManager
	serverRepo serverrepo.Repository
}

func NewService(tokens jwt.TokenManager, serverRepo serverrepo.Repository) Service {
	return &service{
		tokens:     tokens,
		serverRepo: serverRepo,
	}
}

// Authenticate 验证 Agent 令牌签名和当前版本，返回服务器 ID。
func (s *service) Authenticate(ctx context.Context, token string) (uint64, error) {
	serverID, version, err := s.tokens.ParseAgentToken(token)
	if err != nil {
		return 0, apperr.Unauthorized("agent token 无效")
	}
	current, err := s.serverRepo.AgentTokenVersion(ctx, serverID)
	if errors.Is(err, repository.ErrNotFound) {
		return 0, apperr.Unauthorized("agent token 已失效")
	}
	if err != nil {
		return 0, apperr.InternalWithLog(ctx, "agent 服务器查询失败", "agent 认证服务不可用", err, "serverID", serverID)
	}
	if current != version {
		return 0, apperr.Unauthorized("agent token 已失效")
	}
	return serverID, nil
}

// CheckServer 连接注册后再次确认服务器仍存在。
func (s *service) CheckServer(ctx context.Context, serverID uint64) error {
	_, err := s.serverRepo.AgentTokenVersion(ctx, serverID)
	if errors.Is(err, repository.ErrNotFound) {
		return apperr.Unauthorized("agent 对应的服务器不存在")
	}
	if err != nil {
		return apperr.InternalWithLog(ctx, "agent 服务器查询失败", "agent 认证服务不可用", err, "serverID", serverID)
	}
	return nil
}
