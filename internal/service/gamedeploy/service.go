package gamedeploy

import (
	"context"
	"errors"
	"game-panel/internal/apperr"
	"game-panel/internal/model/entity"
	"game-panel/internal/model/request"
	"game-panel/internal/model/response"
	"game-panel/internal/protocol"
	"game-panel/internal/repository"
	gameenvrepo "game-panel/internal/repository/gameenv"
	serverrepo "game-panel/internal/repository/server"
	"game-panel/internal/service/agentcommand"
	taskservice "game-panel/internal/service/task"
	"slices"
)

var actions = map[string]struct{ deploy, update string }{
	entity.GameCodeDst: {protocol.ActionDeploy, protocol.ActionUpdate},
}

type Service interface {
	Deploy(ctx context.Context, userID uint64, serverID uint64, req *request.DeployGameReq) (*response.TaskResp, error)
	Update(ctx context.Context, userID uint64, serverID uint64, req *request.UpdateGameReq) (*response.TaskResp, error)
}

type service struct {
	serverRepo  serverrepo.Repository
	gameEnvRepo gameenvrepo.Repository
	commands    agentcommand.Service
}

func NewService(serverRepo serverrepo.Repository, gameEnvRepo gameenvrepo.Repository, commands agentcommand.Service) Service {
	return &service{serverRepo: serverRepo, gameEnvRepo: gameEnvRepo, commands: commands}
}

// Deploy 下发游戏部署任务，成功后登记服务器的游戏环境。
func (s *service) Deploy(ctx context.Context, userID, serverID uint64, req *request.DeployGameReq) (*response.TaskResp, error) {
	return s.dispatch(ctx, userID, serverID, req.GameCode, entity.TaskTypeGameDeploy)
}

// Update 为已部署的游戏提交服务端更新检查任务。
func (s *service) Update(ctx context.Context, userID, serverID uint64, req *request.UpdateGameReq) (*response.TaskResp, error) {
	return s.dispatch(ctx, userID, serverID, req.GameCode, entity.TaskTypeGameUpdate)
}

// dispatch 按服务器部署状态校验操作并选择对应的 Agent 命令。
func (s *service) dispatch(ctx context.Context, userID, serverID uint64, code, taskType string) (*response.TaskResp, error) {
	task, err := s.commands.Dispatch(ctx, agentcommand.Command{
		Spec: taskservice.Spec{
			UserID:       userID,
			ServerID:     serverID,
			TaskType:     taskType,
			ResourceType: entity.TaskResourceServer,
			ResourceID:   serverID,
		},
		Prepare: func(ctx context.Context, cmd *agentcommand.Command) error {
			server, err := s.serverRepo.GetByID(ctx, userID, serverID)
			if err != nil {
				return err
			}
			action, ok := actions[code]
			if !ok {
				return apperr.BadRequest("不支持该游戏")
			}
			index := slices.IndexFunc(server.GameEnv, func(e entity.GameEnvRef) bool { return e.Code == code })
			if taskType == entity.TaskTypeGameUpdate {
				if index < 0 {
					return apperr.Conflict("该游戏尚未部署")
				}
				cmd.TaskName = "检查更新" + server.GameEnv[index].Name
				cmd.Payload.Action = action.update
				return nil
			}
			if index >= 0 {
				return apperr.Conflict("该游戏已部署")
			}
			env, err := s.gameEnvRepo.FindByCode(ctx, code)
			if errors.Is(err, repository.ErrNotFound) {
				return apperr.BadRequest("不支持部署该游戏")
			}
			if err != nil {
				return err
			}
			cmd.TaskName = "部署" + env.Name
			cmd.Payload.Action = action.deploy
			ref := entity.GameEnvRef{Code: env.Code, Name: env.Name}
			cmd.OnSuccess = func(ctx context.Context, _ *entity.Task, _ protocol.Result) error {
				return s.serverRepo.AddGameEnv(ctx, serverID, ref)
			}
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	return response.ToTaskResp(task), nil
}
