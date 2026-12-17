package dst

import (
	"context"
	"errors"
	"fmt"
	"game-panel/internal/apperr"
	"game-panel/internal/model/entity"
	"game-panel/internal/model/request"
	"game-panel/internal/model/response"
	"game-panel/internal/platform/crypto"
	"game-panel/internal/protocol"
	"game-panel/internal/repository"
	dstrepo "game-panel/internal/repository/dst"
	serverrepo "game-panel/internal/repository/server"
	servermodrepo "game-panel/internal/repository/servermod"
	"game-panel/internal/service/agentcommand"
	taskservice "game-panel/internal/service/task"
	"log/slog"
	"maps"
	"slices"
	"strings"
)

const exitCodeRunning = 0

type Service interface {
	Init(ctx context.Context, userID uint64, req *request.InitDstReq) (*response.TaskResp, error)
	Create(ctx context.Context, userID uint64, req *request.CreateDstReq) (*response.TaskResp, error)
	GetByID(ctx context.Context, userID uint64, dstID uint64) (*response.DstResp, error)
	List(ctx context.Context, userID uint64, req *request.ListDstReq) (*response.DstListResp, error)
	Update(ctx context.Context, userID uint64, dstID uint64, req *request.UpdateDstReq) (*response.TaskResp, error)
	WorldOptions(ctx context.Context) *response.WorldOptionsResp
	SaveWorld(ctx context.Context, userID uint64, dstID uint64, req *request.SaveDstWorldReq) (*response.DstResp, error)
	ApplyWorld(ctx context.Context, userID uint64, dstID uint64) (*response.TaskResp, error)
	Start(ctx context.Context, userID uint64, dstID uint64) (*response.TaskResp, error)
	Stop(ctx context.Context, userID uint64, dstID uint64) (*response.TaskResp, error)
	Status(ctx context.Context, userID uint64, dstID uint64) (*response.TaskResp, error)
	Delete(ctx context.Context, userID uint64, dstID uint64, req *request.DeleteDstReq) (*response.TaskResp, error)
}

type AgentStatus interface {
	IsOnline(serverID uint64) bool
}

type service struct {
	dstRepo       dstrepo.Repository
	serverRepo    serverrepo.Repository
	serverModRepo servermodrepo.Repository
	tasks         taskservice.Service
	txManager     repository.Transaction
	agent         AgentStatus
	encryptor     crypto.Encryptor
	commands      agentcommand.Service
}

func NewService(dstRepo dstrepo.Repository, serverRepo serverrepo.Repository, serverModRepo servermodrepo.Repository, tasks taskservice.Service, txManager repository.Transaction, agent AgentStatus, encryptor crypto.Encryptor, commands agentcommand.Service) Service {
	return &service{
		dstRepo:       dstRepo,
		serverRepo:    serverRepo,
		serverModRepo: serverModRepo,
		tasks:         tasks,
		txManager:     txManager,
		agent:         agent,
		encryptor:     encryptor,
		commands:      commands,
	}
}

// Init 初始化空闲槽位，清空目录前先作废旧初始化记录。
func (s *service) Init(ctx context.Context, userID uint64, req *request.InitDstReq) (*response.TaskResp, error) {
	token := strings.TrimSpace(req.ClusterToken)
	encrypted, err := s.encryptor.Encrypt(token)
	if err != nil {
		return nil, apperr.InternalWithLog(ctx, "科雷令牌加密失败", "存档初始化失败", err, "userID", userID)
	}
	return s.dispatch(ctx, agentcommand.Command{
		Spec: taskservice.Spec{
			UserID:       userID,
			ServerID:     req.ServerID,
			TaskType:     entity.TaskTypeDstInit,
			TaskName:     fmt.Sprintf("初始化存档（槽位 %d）", req.Slot),
			ResourceType: entity.TaskResourceServer,
			ResourceID:   req.ServerID,
		},
		Payload: protocol.CmdPayload{Action: protocol.ActionInit, Slot: req.Slot, ClusterToken: token},
		Prepare: func(ctx context.Context, _ *agentcommand.Command) error {
			if err := s.checkSlot(ctx, userID, req.ServerID, req.Slot); err != nil {
				return err
			}
			return s.dstRepo.DeleteInit(ctx, userID, req.ServerID, req.Slot)
		},
		OnSuccess: func(ctx context.Context, task *entity.Task, _ protocol.Result) error {
			return s.dstRepo.CreateInit(ctx, &entity.DstInit{
				UserID:       userID,
				ServerID:     req.ServerID,
				Slot:         req.Slot,
				TaskID:       task.ID,
				ClusterToken: encrypted,
			})
		},
	})
}

// Create 根据初始化记录写入配置，成功后保存存档并消费该记录。
func (s *service) Create(ctx context.Context, userID uint64, req *request.CreateDstReq) (*response.TaskResp, error) {
	return s.dispatch(ctx, agentcommand.Command{
		Spec: taskservice.Spec{
			UserID:       userID,
			TaskType:     entity.TaskTypeDstCreate,
			ResourceType: entity.TaskResourceServer,
		},
		Prepare: func(ctx context.Context, cmd *agentcommand.Command) error {
			init, err := s.dstRepo.GetInit(ctx, userID, req.InitTaskID)
			if errors.Is(err, repository.ErrNotFound) {
				return apperr.NotFound("有效的初始化记录不存在，请重新初始化")
			}
			if err != nil {
				return err
			}
			token, err := s.encryptor.Decrypt(init.ClusterToken)
			if err != nil {
				return err
			}
			if err := s.checkMods(ctx, userID, init.ServerID, req.Mods); err != nil {
				return err
			}
			dst := &entity.Dst{
				UserID:       userID,
				ServerID:     init.ServerID,
				Slot:         init.Slot,
				ClusterToken: init.ClusterToken,
				Name:         strings.TrimSpace(req.Name),
				Description:  req.Description,
				Password:     req.Password,
				MaxPlayers:   req.MaxPlayers,
				Mods:         req.Mods,
			}
			cmd.ServerID, cmd.ResourceID = dst.ServerID, dst.ServerID
			cmd.TaskName = fmt.Sprintf("创建存档（槽位 %d）", dst.Slot)
			cmd.OnSuccess = func(ctx context.Context, _ *entity.Task, _ protocol.Result) error {
				if err := s.dstRepo.Create(ctx, dst); err != nil {
					return err
				}
				return s.dstRepo.DeleteInit(ctx, userID, dst.ServerID, dst.Slot)
			}
			return s.prepareConfig(ctx, cmd, dst, token)
		},
	})
}

// GetByID 查询用户的存档详情。
func (s *service) GetByID(ctx context.Context, userID uint64, dstID uint64) (*response.DstResp, error) {
	dst, err := s.dstRepo.GetByID(ctx, userID, dstID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.NotFound("存档不存在")
	}
	if err != nil {
		return nil, apperr.Internal(ctx, "存档查询失败", err, "userID", userID, "dstID", dstID)
	}
	return response.ToDstResp(dst), nil
}

// List 分页查询存档并附加服务器名称和在线状态。
func (s *service) List(ctx context.Context, userID uint64, req *request.ListDstReq) (*response.DstListResp, error) {
	if req.ServerID != 0 {
		_, err := s.serverRepo.GetByID(ctx, userID, req.ServerID)
		if errors.Is(err, repository.ErrNotFound) {
			return nil, apperr.NotFound("服务器不存在")
		}
		if err != nil {
			return nil, apperr.Internal(ctx, "服务器查询失败", err, "userID", userID, "serverID", req.ServerID)
		}
	}

	dsts, total, err := s.dstRepo.List(ctx, userID, req.ServerID, req.Page, req.PageSize)
	if err != nil {
		return nil, apperr.Internal(ctx, "存档列表查询失败", err, "userID", userID, "serverID", req.ServerID)
	}

	list := make([]response.DstListItemResp, len(dsts))
	for i, item := range dsts {
		list[i] = response.DstListItemResp{DstResp: response.ToDstResp(&item.Dst), ServerName: item.ServerName, IsAgentOnline: s.agent.IsOnline(item.ServerID)}
	}
	return &response.DstListResp{
		List:     list,
		Total:    total,
		Page:     req.Page,
		PageSize: req.PageSize,
	}, nil
}

// Update 下发存档配置，远程写入成功后再更新平台记录。
func (s *service) Update(ctx context.Context, userID uint64, dstID uint64, req *request.UpdateDstReq) (*response.TaskResp, error) {
	return s.dispatch(ctx, agentcommand.Command{
		Spec: taskservice.Spec{
			UserID:       userID,
			TaskType:     entity.TaskTypeDstUpdate,
			ResourceType: entity.TaskResourceDst,
			ResourceID:   dstID,
		},
		Prepare: func(ctx context.Context, cmd *agentcommand.Command) error {
			dst, err := s.dstRepo.GetByID(ctx, userID, dstID)
			if err != nil {
				return err
			}
			cmd.ServerID = dst.ServerID
			cmd.TaskName = fmt.Sprintf("更新存档配置（槽位 %d）", dst.Slot)
			dst.Name, dst.MaxPlayers = strings.TrimSpace(req.Name), req.MaxPlayers
			fields := dstrepo.UpdateFields{Name: dst.Name, MaxPlayers: dst.MaxPlayers}
			if req.Description != nil && *req.Description != dst.Description {
				dst.Description = *req.Description
				fields.Description = req.Description
			}
			if req.Password != nil && *req.Password != dst.Password {
				dst.Password = *req.Password
				fields.Password = req.Password
			}
			if req.Mods != nil && !slices.Equal(*req.Mods, dst.Mods) {
				if err := s.checkMods(ctx, userID, dst.ServerID, *req.Mods); err != nil {
					return err
				}
				dst.Mods = *req.Mods
				fields.Mods = req.Mods
			}
			var token string
			if req.ClusterToken != nil {
				token = strings.TrimSpace(*req.ClusterToken)
				encrypted, err := s.encryptor.Encrypt(token)
				if err != nil {
					return err
				}
				fields.ClusterToken = &encrypted
			} else {
				token, err = s.encryptor.Decrypt(dst.ClusterToken)
				if err != nil {
					return err
				}
			}
			cmd.OnSuccess = func(ctx context.Context, _ *entity.Task, _ protocol.Result) error {
				return s.dstRepo.Update(ctx, userID, dstID, fields)
			}
			return s.prepareConfig(ctx, cmd, dst, token)
		},
	})
}

// WorldOptions 返回地面和洞穴的世界设置目录。
func (s *service) WorldOptions(_ context.Context) *response.WorldOptionsResp {
	return &response.WorldOptionsResp{
		Master: worldCatalog[shardMaster].Options,
		Caves:  worldCatalog[shardCaves].Options,
	}
}

// SaveWorld 仅保存变化的分片设置，重复提交时保留原待应用状态。
func (s *service) SaveWorld(ctx context.Context, userID uint64, dstID uint64, req *request.SaveDstWorldReq) (*response.DstResp, error) {
	overrides, err := normalizeOverrides(req.Shard, req.Overrides)
	if err != nil {
		return nil, apperr.BadRequest("世界设置无效")
	}

	dst, err := s.dstRepo.GetByID(ctx, userID, dstID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.NotFound("存档不存在")
	}
	if err != nil {
		return nil, apperr.InternalWithLog(ctx, "存档查询失败", "世界设置保存失败", err, "userID", userID, "dstID", dstID)
	}

	current := &dst.MasterOverrides
	if req.Shard == shardCaves {
		current = &dst.CavesOverrides
	}
	if maps.Equal(*current, overrides) {
		return response.ToDstResp(dst), nil
	}

	fields := dstrepo.WorldFields{}
	if req.Shard == shardCaves {
		fields.CavesOverrides = &overrides
	} else {
		fields.MasterOverrides = &overrides
	}
	if err := s.dstRepo.UpdateWorld(ctx, userID, dstID, fields); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, apperr.NotFound("存档不存在")
		}
		return nil, apperr.Internal(ctx, "世界设置保存失败", err, "userID", userID, "dstID", dstID)
	}
	*current = overrides
	dst.IsWorldPending = true
	slog.InfoContext(ctx, "世界设置已保存", "userID", userID, "dstID", dstID, "shard", req.Shard)
	return response.ToDstResp(dst), nil
}

// ApplyWorld 下发已保存的世界设置，仅确认本次下发的版本。
func (s *service) ApplyWorld(ctx context.Context, userID uint64, dstID uint64) (*response.TaskResp, error) {
	return s.dispatch(ctx, agentcommand.Command{
		Spec: taskservice.Spec{
			UserID:       userID,
			TaskType:     entity.TaskTypeDstWorld,
			ResourceType: entity.TaskResourceDst,
			ResourceID:   dstID,
		},
		Prepare: func(ctx context.Context, cmd *agentcommand.Command) error {
			dst, err := s.dstRepo.GetByID(ctx, userID, dstID)
			if err != nil {
				return err
			}
			files, err := renderWorldFiles(dst.MasterOverrides, dst.CavesOverrides)
			if err != nil {
				return err
			}
			cmd.ServerID = dst.ServerID
			cmd.TaskName = fmt.Sprintf("应用世界设置「%s」", dst.Name)
			cmd.Payload = protocol.CmdPayload{Action: protocol.ActionConfig, Slot: dst.Slot, Files: files}
			cmd.OnSuccess = func(ctx context.Context, _ *entity.Task, _ protocol.Result) error {
				return s.dstRepo.MarkWorldApplied(ctx, userID, dstID, dst.WorldVersion)
			}
			return nil
		},
	})
}

// Start 启动存档，成功后标记为运行中。
func (s *service) Start(ctx context.Context, userID uint64, dstID uint64) (*response.TaskResp, error) {
	return s.dispatchControl(ctx, userID, dstID, protocol.ActionStart, entity.TaskTypeDstStart, "启动存档", s.statusUpdater(entity.DstStatusRunning))
}

// Stop 停止存档，成功后标记为已停止。
func (s *service) Stop(ctx context.Context, userID uint64, dstID uint64) (*response.TaskResp, error) {
	return s.dispatchControl(ctx, userID, dstID, protocol.ActionStop, entity.TaskTypeDstStop, "停止存档", s.statusUpdater(entity.DstStatusStopped))
}

// Status 查询存档实际运行状态并同步平台记录。
func (s *service) Status(ctx context.Context, userID uint64, dstID uint64) (*response.TaskResp, error) {
	return s.dispatchControl(ctx, userID, dstID, protocol.ActionStatus, entity.TaskTypeDstStatus, "查看存档状态", s.onStatusChecked)
}

// Delete 默认先清理远程文件，仅删除记录时须确认服务器空闲。
func (s *service) Delete(ctx context.Context, userID uint64, dstID uint64, req *request.DeleteDstReq) (*response.TaskResp, error) {
	if !req.IsRecordOnly {
		return s.dispatchControl(ctx, userID, dstID, protocol.ActionDelete, entity.TaskTypeDstDelete, "删除存档", s.onDeleted)
	}

	err := s.txManager.ExecTx(ctx, func(txCtx context.Context) error {
		dst, err := s.dstRepo.GetByID(txCtx, userID, dstID)
		if err != nil {
			return err
		}
		if err := s.tasks.CheckIdle(txCtx, userID, dst.ServerID); err != nil {
			return err
		}
		return s.dstRepo.Delete(txCtx, userID, dstID)
	})
	var bizErr *apperr.BizError
	if errors.As(err, &bizErr) {
		return nil, bizErr
	}
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.NotFound("存档不存在")
	}
	if err != nil {
		return nil, apperr.Internal(ctx, "存档删除失败", err, "userID", userID, "dstID", dstID)
	}
	slog.InfoContext(ctx, "存档记录已删除，服务器上的文件未清理", "userID", userID, "dstID", dstID)
	return nil, nil
}

// dispatchControl 按存档槽位构造控制命令并绑定成功回调。
func (s *service) dispatchControl(ctx context.Context, userID, dstID uint64, action, taskType, verb string, onSuccess agentcommand.SucceededHandler) (*response.TaskResp, error) {
	return s.dispatch(ctx, agentcommand.Command{
		Spec: taskservice.Spec{
			UserID:       userID,
			TaskType:     taskType,
			ResourceType: entity.TaskResourceDst,
			ResourceID:   dstID,
		},
		OnSuccess: onSuccess,
		Prepare: func(ctx context.Context, cmd *agentcommand.Command) error {
			dst, err := s.dstRepo.GetByID(ctx, userID, dstID)
			if err != nil {
				return err
			}
			cmd.ServerID = dst.ServerID
			cmd.TaskName = fmt.Sprintf("%s「%s」", verb, dst.Name)
			cmd.Payload = protocol.CmdPayload{Action: action, Slot: dst.Slot}
			return nil
		},
	})
}

// dispatch 下发 Agent 命令并返回任务信息。
func (s *service) dispatch(ctx context.Context, cmd agentcommand.Command) (*response.TaskResp, error) {
	task, err := s.commands.Dispatch(ctx, cmd)
	if err != nil {
		return nil, err
	}
	return response.ToTaskResp(task), nil
}

// prepareConfig 合并各槽位的模组生成配置，当前槽位以本次提交为准。
func (s *service) prepareConfig(ctx context.Context, cmd *agentcommand.Command, dst *entity.Dst, token string) error {
	dsts, err := s.dstRepo.ListByServer(ctx, dst.UserID, dst.ServerID)
	if err != nil {
		return err
	}
	mods := slices.Clone(dst.Mods)
	for _, other := range dsts {
		if other.Slot != dst.Slot {
			mods = append(mods, other.Mods...)
		}
	}
	files, err := renderConfig(dst, token, mods)
	if err != nil {
		return err
	}
	cmd.Payload = protocol.CmdPayload{Action: protocol.ActionConfig, Slot: dst.Slot, Files: files}
	return nil
}
