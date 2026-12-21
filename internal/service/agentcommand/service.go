package agentcommand

import (
	"context"
	"game-panel/internal/apperr"
	"game-panel/internal/model/entity"
	"game-panel/internal/protocol"
	"game-panel/internal/service/task"
	"log/slog"
	"strconv"
	"sync"
)

type Service interface {
	Dispatch(ctx context.Context, cmd Command) (*entity.Task, error)
	OnAck(serverID uint64, commandID string, ack protocol.Ack)
	OnLog(serverID uint64, commandID string, line protocol.Log)
	OnResult(serverID uint64, commandID string, result protocol.Result)
	OnInterrupted(serverID uint64, commandID string, reason string)
}

type Command struct {
	task.Spec
	Payload   protocol.CmdPayload
	Prepare   func(context.Context, *Command) error
	OnSuccess SucceededHandler
}

type SucceededHandler func(ctx context.Context, task *entity.Task, result protocol.Result) error

type AgentSender interface {
	IsOnline(serverID uint64) bool
	Send(serverID uint64, commandID string, payload protocol.CmdPayload) error
}

type service struct {
	tasks   task.Service
	agent   AgentSender
	running sync.Map
}

type runningCommand struct {
	*entity.Task
	handle SucceededHandler
}

type commandKey struct {
	serverID uint64
	id       string
}

func NewService(tasks task.Service, agent AgentSender) Service {
	return &service{tasks: tasks, agent: agent}
}

// Dispatch 在事务内创建命令任务，提交后向在线 Agent 下发。
func (s *service) Dispatch(ctx context.Context, cmd Command) (*entity.Task, error) {
	t, err := s.tasks.Create(ctx, func(txCtx context.Context) (*task.Spec, error) {
		if cmd.Prepare != nil {
			if err := cmd.Prepare(txCtx, &cmd); err != nil {
				return nil, err
			}
		}
		if !s.agent.IsOnline(cmd.ServerID) {
			return nil, apperr.Conflict("Agent 离线，请先重新连接")
		}
		return &cmd.Spec, nil
	})
	if err != nil {
		return nil, err
	}

	key := commandKey{cmd.ServerID, strconv.FormatUint(t.ID, 10)}
	s.running.Store(key, &runningCommand{t, cmd.OnSuccess})
	if err := s.agent.Send(cmd.ServerID, key.id, cmd.Payload); err != nil {
		slog.WarnContext(ctx, "命令下发失败", "serverID", cmd.ServerID, "taskID", t.ID, "error", err)
		s.finish(key, nil, "命令下发失败，Agent 可能已离线")
		return nil, apperr.Conflict("命令下发失败，Agent 可能已离线，请稍后再试")
	}
	slog.InfoContext(ctx, "命令已下发", "userID", cmd.UserID, "serverID", cmd.ServerID, "taskID", t.ID, "taskType", cmd.TaskType, "action", cmd.Payload.Action)
	return t, nil
}

// OnAck 根据 Agent 确认结果启动任务或记录拒绝原因。
func (s *service) OnAck(serverID uint64, commandID string, ack protocol.Ack) {
	key := commandKey{serverID, commandID}
	if !ack.IsAccepted {
		message := "Agent 拒绝执行命令"
		switch ack.Reason {
		case protocol.RejectBusy, protocol.RejectInvalidPayload, protocol.RejectRecordUnavailable,
			protocol.RejectInvalidCommandID, protocol.RejectExpiredCommand:
			message = "Agent 拒绝执行：" + ack.Reason
		}
		s.finish(key, nil, message)
		return
	}
	if t := s.lookup(key); t != nil {
		s.tasks.Start(context.Background(), t.ID, entity.TaskStageExecuting)
	}
}

// OnLog 将活跃命令的输出追加到任务日志。
func (s *service) OnLog(serverID uint64, commandID string, line protocol.Log) {
	if t := s.lookup(commandKey{serverID, commandID}); t != nil {
		s.tasks.AppendLog(context.Background(), t.Task, line.Content)
	}
}

// OnResult 按 Agent 回传结果结束任务，成功时执行关联回调。
func (s *service) OnResult(serverID uint64, commandID string, result protocol.Result) {
	key := commandKey{serverID, commandID}
	if !result.IsSuccess {
		s.finish(key, nil, "命令执行失败，请查看任务日志")
		return
	}
	s.finish(key, &result, "")
}

// OnInterrupted 将连接中断且结果未知的命令标记为失败。
func (s *service) OnInterrupted(serverID uint64, commandID string, _ string) {
	s.finish(commandKey{serverID, commandID}, nil, "Agent 连接中断，执行结果未知")
}

// lookup 按服务器和命令 ID 查找尚未结束的命令。
func (s *service) lookup(key commandKey) *runningCommand {
	v, _ := s.running.Load(key)
	t, _ := v.(*runningCommand)
	return t
}

// finish 原子取出命令，仅首个终态事件可触发任务收尾。
func (s *service) finish(key commandKey, result *protocol.Result, message string) {
	value, ok := s.running.LoadAndDelete(key)
	if !ok {
		return
	}
	cmd := value.(*runningCommand)
	var onSuccess func(context.Context) error
	if result != nil && cmd.handle != nil {
		onSuccess = func(ctx context.Context) error {
			return cmd.handle(ctx, cmd.Task, *result)
		}
	}
	s.tasks.Finish(context.Background(), cmd.ID, message, onSuccess)
}
