package servermod

import (
	"context"
	"errors"
	"game-panel/internal/apperr"
	"game-panel/internal/model/entity"
	"game-panel/internal/model/request"
	"game-panel/internal/model/response"
	"game-panel/internal/platform/steam"
	"game-panel/internal/repository"
	"game-panel/internal/repository/cache"
	dstrepo "game-panel/internal/repository/dst"
	serverrepo "game-panel/internal/repository/server"
	servermodrepo "game-panel/internal/repository/servermod"
	taskservice "game-panel/internal/service/task"
	"log/slog"
	"slices"
	"strings"
)

const workshopItemURL = "https://steamcommunity.com/sharedfiles/filedetails/?id="

var serverModTags = []string{"server_only_mod", "all_clients_require_mod"}

var gameApps = map[string]uint32{
	entity.GameCodeDst: 322330,
}

type Service interface {
	Search(ctx context.Context, userID uint64, serverID uint64, gameCode string, req *request.SearchModReq) (*response.ModSearchResp, error)
	List(ctx context.Context, userID uint64, serverID uint64, gameCode string, req *request.ListModReq) (*response.ModListResp, error)
	Add(ctx context.Context, userID uint64, serverID uint64, gameCode string, req *request.ModIDReq) (*response.ModResp, error)
	Remove(ctx context.Context, userID uint64, serverID uint64, gameCode string, modID string) error
}

type service struct {
	txManager     repository.Transaction
	tasks         taskservice.Service
	serverRepo    serverrepo.Repository
	serverModRepo servermodrepo.Repository
	dstRepo       dstrepo.Repository
	steam         steam.Client
	modCache      cache.ModCache
}

func NewService(serverRepo serverrepo.Repository, serverModRepo servermodrepo.Repository, dstRepo dstrepo.Repository, tasks taskservice.Service, txManager repository.Transaction, steamClient steam.Client, modCache cache.ModCache) Service {
	return &service{
		txManager:     txManager,
		tasks:         tasks,
		serverRepo:    serverRepo,
		serverModRepo: serverModRepo,
		dstRepo:       dstRepo,
		steam:         steamClient,
		modCache:      modCache,
	}
}

// Search 搜索创意工坊并标记当前服务器已添加的模组。
func (s *service) Search(ctx context.Context, userID uint64, serverID uint64, gameCode string, req *request.SearchModReq) (*response.ModSearchResp, error) {
	appID, err := s.checkServer(ctx, userID, serverID, gameCode)
	if err != nil {
		return nil, err
	}
	result, err := s.steam.SearchMods(ctx, appID, steam.SearchQuery{
		Text:         strings.TrimSpace(req.Keyword),
		Sort:         req.Sort,
		Cursor:       req.Cursor,
		Size:         req.PageSize,
		RequiredTags: serverModTags,
	})
	if err != nil {
		return nil, unavailable(ctx, "创意工坊模组搜索失败", err, "userID", userID, "serverID", serverID)
	}
	ids := make([]string, 0, len(result.Mods))
	for _, mod := range result.Mods {
		ids = append(ids, mod.ID)
	}
	added, err := s.serverModRepo.FindAdded(ctx, userID, serverID, gameCode, ids)
	if err != nil {
		return nil, apperr.InternalWithLog(ctx, "已添加模组查询失败", "模组搜索失败", err, "userID", userID, "serverID", serverID)
	}

	list := make([]response.ModResp, 0, len(result.Mods))
	for _, mod := range result.Mods {
		list = append(list, newModResp(modInfo(mod), added[mod.ID], true))
	}
	return &response.ModSearchResp{List: list, Total: result.Total, NextCursor: result.NextCursor}, nil
}

// List 分页查询服务器模组，Steam 不可用时保留模组 ID。
func (s *service) List(ctx context.Context, userID uint64, serverID uint64, gameCode string, req *request.ListModReq) (*response.ModListResp, error) {
	appID, err := s.checkServer(ctx, userID, serverID, gameCode)
	if err != nil {
		return nil, err
	}
	modIDs, total, err := s.serverModRepo.ListModIDs(ctx, userID, serverID, gameCode, req.Page, req.PageSize)
	if err != nil {
		return nil, apperr.InternalWithLog(ctx, "已添加模组查询失败", "模组查询失败", err, "userID", userID, "serverID", serverID)
	}

	infos, removed := s.modInfos(ctx, appID, gameCode, modIDs)
	list := make([]response.ModResp, 0, len(modIDs))
	for _, modID := range modIDs {
		info, ok := infos[modID]
		if !ok {
			info = entity.ModInfo{ModID: modID}
		}
		list = append(list, newModResp(info, true, !removed[modID]))
	}
	return &response.ModListResp{List: list, Total: total, Page: req.Page, PageSize: req.PageSize}, nil
}

// Add 核实游戏归属和模组类型后登记模组，重复添加视为成功。
func (s *service) Add(ctx context.Context, userID uint64, serverID uint64, gameCode string, req *request.ModIDReq) (*response.ModResp, error) {
	appID, err := s.checkServer(ctx, userID, serverID, gameCode)
	if err != nil {
		return nil, err
	}

	id := req.ModID
	added, err := s.serverModRepo.FindAdded(ctx, userID, serverID, gameCode, []string{id})
	if err != nil {
		return nil, apperr.Internal(ctx, "已添加模组查询失败", err, "serverID", serverID)
	}
	if added[id] {
		infos, removed := s.modInfos(ctx, appID, gameCode, []string{id})
		info := infos[id]
		info.ModID = id
		resp := newModResp(info, true, !removed[id])
		return &resp, nil
	}

	mods, err := s.steam.GetMods(ctx, []string{id})
	if err != nil {
		return nil, unavailable(ctx, "创意工坊模组校验失败", err, "userID", userID, "serverID", serverID, "modID", req.ModID)
	}
	if len(mods) != 1 || mods[0].ID != id || !isServerMod(mods[0], appID) {
		return nil, apperr.BadRequest("模组不存在或不支持在该游戏服务器上启用")
	}
	info := modInfo(mods[0])

	err = s.txManager.ExecTx(ctx, func(txCtx context.Context) error {
		if _, err := s.serverRepo.GetByID(txCtx, userID, serverID); err != nil {
			return err
		}
		return s.serverModRepo.Create(txCtx, &entity.ServerMod{
			ServerID: serverID,
			GameCode: gameCode,
			ModID:    id,
			UserID:   userID,
		})
	})
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.NotFound("服务器不存在")
	}
	if err != nil && !errors.Is(err, repository.ErrDuplicate) {
		return nil, apperr.Internal(ctx, "模组添加失败", err, "userID", userID, "serverID", serverID, "modID", id)
	}

	s.cacheInfos(ctx, gameCode, []entity.ModInfo{info})
	resp := newModResp(info, true, true)
	return &resp, nil
}

// Remove 仅在服务器空闲且无存档引用时移除模组，已移除时跳过。
func (s *service) Remove(ctx context.Context, userID uint64, serverID uint64, gameCode string, modID string) error {
	if _, ok := gameApps[gameCode]; !ok {
		return apperr.BadRequest("不支持该游戏的模组")
	}

	err := s.txManager.ExecTx(ctx, func(txCtx context.Context) error {
		if _, err := s.serverRepo.GetByID(txCtx, userID, serverID); err != nil {
			return err
		}
		added, err := s.serverModRepo.FindAdded(txCtx, userID, serverID, gameCode, []string{modID})
		if err != nil || !added[modID] {
			return err
		}
		if err := s.tasks.CheckIdle(txCtx, userID, serverID); err != nil {
			return err
		}
		dsts, err := s.dstRepo.ListByServer(txCtx, userID, serverID)
		if err != nil {
			return err
		}
		for _, dst := range dsts {
			if slices.Contains(dst.Mods, modID) {
				return apperr.Conflict("模组正在被存档「" + dst.Name + "」使用，请先在存档中取消选择")
			}
		}
		return s.serverModRepo.Delete(txCtx, userID, serverID, gameCode, modID)
	})
	var bizErr *apperr.BizError
	if errors.As(err, &bizErr) {
		return bizErr
	}
	if errors.Is(err, repository.ErrNotFound) {
		return apperr.NotFound("服务器不存在")
	}
	if err != nil {
		return apperr.Internal(ctx, "模组移除失败", err, "userID", userID, "serverID", serverID, "modID", modID)
	}
	return nil
}

// checkServer 校验游戏支持情况和服务器归属，返回 Steam 应用 ID。
func (s *service) checkServer(ctx context.Context, userID uint64, serverID uint64, gameCode string) (uint32, error) {
	appID, ok := gameApps[gameCode]
	if !ok {
		return 0, apperr.BadRequest("不支持该游戏的模组")
	}
	_, err := s.serverRepo.GetByID(ctx, userID, serverID)
	if errors.Is(err, repository.ErrNotFound) {
		return 0, apperr.NotFound("服务器不存在")
	}
	if err != nil {
		return 0, apperr.InternalWithLog(ctx, "服务器查询失败", "模组查询失败", err, "userID", userID, "serverID", serverID)
	}
	return appID, nil
}

// modInfos 从缓存和 Steam 补全模组信息，查询失败时不标记下架。
func (s *service) modInfos(ctx context.Context, appID uint32, gameCode string, modIDs []string) (map[string]entity.ModInfo, map[string]bool) {
	infos, err := s.modCache.GetMany(ctx, gameCode, modIDs)
	if err != nil {
		slog.WarnContext(ctx, "模组信息缓存读取失败", "gameCode", gameCode, "error", err)
		infos = make(map[string]entity.ModInfo)
	}
	missing := make([]string, 0)
	for _, modID := range modIDs {
		if _, ok := infos[modID]; !ok {
			missing = append(missing, modID)
		}
	}
	if len(missing) == 0 {
		return infos, nil
	}

	mods, err := s.steam.GetMods(ctx, missing)
	if err != nil {
		slog.WarnContext(ctx, "模组信息获取失败", "gameCode", gameCode, "error", err)
		return infos, nil
	}
	fetched := make([]entity.ModInfo, 0, len(mods))
	for _, mod := range mods {
		if !isServerMod(mod, appID) {
			continue
		}
		info := modInfo(mod)
		infos[mod.ID] = info
		fetched = append(fetched, info)
	}
	s.cacheInfos(ctx, gameCode, fetched)

	removed := make(map[string]bool)
	for _, modID := range missing {
		if _, ok := infos[modID]; !ok {
			removed[modID] = true
		}
	}
	return infos, removed
}

// cacheInfos 缓存模组详情，写入失败时仅记录警告。
func (s *service) cacheInfos(ctx context.Context, gameCode string, infos []entity.ModInfo) {
	if err := s.modCache.SetMany(ctx, gameCode, infos); err != nil {
		slog.WarnContext(ctx, "模组信息缓存写入失败", "gameCode", gameCode, "error", err)
	}
}

func isServerMod(mod steam.Mod, appID uint32) bool {
	return mod.AppID == appID && mod.FileType == steam.FileTypeItem &&
		slices.ContainsFunc(serverModTags, func(tag string) bool { return slices.Contains(mod.Tags, tag) })
}

func modInfo(mod steam.Mod) entity.ModInfo {
	return entity.ModInfo{ModID: mod.ID, Name: mod.Title, Img: mod.PreviewURL}
}

func newModResp(info entity.ModInfo, isAdded bool, isAvailable bool) response.ModResp {
	return response.ModResp{
		ModID:       info.ModID,
		ModName:     info.Name,
		Img:         info.Img,
		URL:         workshopItemURL + info.ModID,
		IsAdded:     isAdded,
		IsAvailable: isAvailable,
	}
}

// unavailable 记录创意工坊错误并返回统一的服务不可用提示。
func unavailable(ctx context.Context, logMessage string, err error, attrs ...any) *apperr.BizError {
	slog.ErrorContext(ctx, logMessage, append(attrs, "error", err)...)
	return apperr.Unavailable("创意工坊暂时不可用，请稍后再试")
}
