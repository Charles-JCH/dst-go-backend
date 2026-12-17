package dst

import (
	"context"
	"errors"
	"game-panel/internal/apperr"
	"game-panel/internal/model/entity"
	"game-panel/internal/repository"
	"slices"
)

// checkMods 校验存档所选模组是否均已添加到该服务器。
func (s *service) checkMods(ctx context.Context, userID, serverID uint64, mods []string) error {
	if len(mods) == 0 {
		return nil
	}
	added, err := s.serverModRepo.FindAdded(ctx, userID, serverID, entity.GameCodeDst, mods)
	if err != nil {
		return err
	}
	for _, id := range mods {
		if !added[id] {
			return apperr.BadRequest("模组还没有添加到该服务器")
		}
	}
	return nil
}

// checkSlot 检查服务器归属、游戏部署状态和槽位占用情况。
func (s *service) checkSlot(ctx context.Context, userID uint64, serverID uint64, slot int) error {
	server, err := s.serverRepo.GetByID(ctx, userID, serverID)
	if errors.Is(err, repository.ErrNotFound) {
		return apperr.NotFound("服务器不存在")
	}
	if err != nil {
		return apperr.Internal(ctx, "服务器查询失败", err, "userID", userID, "serverID", serverID)
	}
	if !slices.ContainsFunc(server.GameEnv, func(e entity.GameEnvRef) bool { return e.Code == entity.GameCodeDst }) {
		return apperr.Conflict("该服务器未部署饥荒联机版，请先部署")
	}

	dsts, err := s.dstRepo.ListByServer(ctx, userID, serverID)
	if err != nil {
		return apperr.InternalWithLog(ctx, "存档列表查询失败", "存档查询失败", err, "userID", userID, "serverID", serverID)
	}
	if slices.ContainsFunc(dsts, func(d entity.Dst) bool { return d.Slot == slot }) {
		return apperr.Conflict("该服务器的存档槽位已被占用")
	}
	return nil
}
