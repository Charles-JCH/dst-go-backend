package gameenv

import (
	"context"
	"game-panel/internal/apperr"
	"game-panel/internal/model/response"
	"game-panel/internal/repository/gameenv"
)

type Service interface {
	List(ctx context.Context) ([]response.GameEnvResp, error)
}

type service struct {
	gameEnvRepo gameenv.Repository
}

func NewService(gameEnvRepo gameenv.Repository) Service {
	return &service{gameEnvRepo: gameEnvRepo}
}

// List 查询可部署的游戏环境并转换为响应列表。
func (s *service) List(ctx context.Context) ([]response.GameEnvResp, error) {
	envs, err := s.gameEnvRepo.List(ctx)
	if err != nil {
		return nil, apperr.Internal(ctx, "游戏环境查询失败", err)
	}
	list := make([]response.GameEnvResp, 0, len(envs))
	for _, env := range envs {
		list = append(list, response.GameEnvResp{Code: env.Code, Name: env.Name})
	}
	return list, nil
}
