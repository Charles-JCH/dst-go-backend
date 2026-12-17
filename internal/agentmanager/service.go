package agentmanager

import (
	"context"
	"encoding/json"
	"fmt"
	"game-panel/internal/protocol"
	"github.com/gorilla/websocket"
	"time"
)

const (
	readTimeout = 90 * time.Second
	readLimit   = 1024 * 1024
)

type Service struct {
	hub            *Hub
	OnAck          func(serverID uint64, id string, ack protocol.Ack)
	OnLog          func(serverID uint64, id string, line protocol.Log)
	OnResult       func(serverID uint64, id string, result protocol.Result)
	OnSysInfo      func(serverID uint64, info protocol.SysInfo)
	OnMetrics      func(serverID uint64, metrics protocol.Metrics)
	OnInterrupted  func(serverID uint64, id string, reason string)
	OnOnline       func(serverID uint64)
	OnOffline      func(serverID uint64)
	OnDisconnected func(serverID uint64, err error)
}

func NewService(hub *Hub) *Service {
	s := &Service{hub: hub}

	hub.OnInterrupted = func(serverID uint64, id string) {
		if s.OnInterrupted != nil {
			s.OnInterrupted(
				serverID,
				id,
				"agent 连接中断，结果未知",
			)
		}
	}
	hub.OnOnline = func(serverID uint64) {
		if s.OnOnline != nil {
			s.OnOnline(serverID)
		}
	}
	hub.OnOffline = func(serverID uint64) {
		if s.OnOffline != nil {
			s.OnOffline(serverID)
		}
	}
	return s
}

// Send 将命令和关联的任务 ID 发送给 Agent。
func (s *Service) Send(serverID uint64, commandID string, payload protocol.CmdPayload) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("命令序列化失败: %w", err)
	}
	return s.hub.Send(serverID, protocol.Envelope{ID: commandID, Type: protocol.TypeCommand, Payload: data})
}

// IsOnline 查询指定服务器的 Agent 在线状态。
func (s *Service) IsOnline(serverID uint64) bool {
	return s.hub.IsOnline(serverID)
}

// OnlineCount 返回当前在线的 Agent 数量。
func (s *Service) OnlineCount() int {
	return s.hub.Count()
}

// Disconnect 断开指定服务器的 Agent 连接。
func (s *Service) Disconnect(serverID uint64) {
	s.hub.Disconnect(serverID)
}

// Uninstall 发送卸载通知，无需等待 Agent 回传结果。
func (s *Service) Uninstall(serverID uint64) error {
	return s.hub.Send(serverID, protocol.Envelope{Type: protocol.TypeUninstall})
}

// HandleAck 转交 Agent 的命令确认消息。
func (s *Service) HandleAck(serverID uint64, id string, ack protocol.Ack) {
	if s.OnAck != nil {
		s.OnAck(serverID, id, ack)
	}
}

// HandleLog 转交命令执行日志。
func (s *Service) HandleLog(serverID uint64, id string, line protocol.Log) {
	if s.OnLog != nil {
		s.OnLog(serverID, id, line)
	}
}

// HandleResult 转交命令执行结果。
func (s *Service) HandleResult(serverID uint64, id string, result protocol.Result) {
	if s.OnResult != nil {
		s.OnResult(serverID, id, result)
	}
}

// HandleSysInfo 转交 Agent 上报的系统配置。
func (s *Service) HandleSysInfo(serverID uint64, info protocol.SysInfo) {
	if s.OnSysInfo != nil {
		s.OnSysInfo(serverID, info)
	}
}

// HandleMetrics 转交心跳中的资源采样。
func (s *Service) HandleMetrics(serverID uint64, metrics protocol.Metrics) {
	if s.OnMetrics != nil {
		s.OnMetrics(serverID, metrics)
	}
}

// Serve 管理 Agent 会话并在断开时通知业务层。
func (s *Service) Serve(ctx context.Context, serverID uint64, conn *websocket.Conn, verify func(ctx context.Context) error) {
	reason := s.serve(ctx, serverID, conn, verify)
	if s.OnDisconnected != nil {
		s.OnDisconnected(serverID, reason)
	}
}

// serve 注册后复核服务器是否存在，再接收 Agent 消息。
func (s *Service) serve(ctx context.Context, serverID uint64, conn *websocket.Conn, verify func(ctx context.Context) error) error {
	conn.SetReadLimit(readLimit)
	if err := conn.SetReadDeadline(time.Now().Add(readTimeout)); err != nil {
		return fmt.Errorf("读取超时设置失败: %w", err)
	}

	s.hub.Register(serverID, conn)
	defer s.hub.Unregister(serverID, conn)

	if err := verify(ctx); err != nil {
		_ = conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "agent authorization failed"),
			time.Now().Add(5*time.Second),
		)
		return fmt.Errorf("注册后校验失败: %w", err)
	}

	return s.readLoop(serverID, conn)
}

// readLoop 分发 Agent 消息，命令确认或结果解析失败时断开连接。
func (s *Service) readLoop(serverID uint64, conn *websocket.Conn) error {
	for {
		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				return nil
			}
			return fmt.Errorf("消息读取失败: %w", err)
		}

		if err := conn.SetReadDeadline(time.Now().Add(readTimeout)); err != nil {
			return fmt.Errorf("读取超时刷新失败: %w", err)
		}

		switch env.Type {
		case protocol.TypePing:
			var m protocol.Metrics
			if json.Unmarshal(env.Payload, &m) != nil {
				continue
			}
			s.HandleMetrics(serverID, m)
		case protocol.TypeAck:
			var ack protocol.Ack
			if err := json.Unmarshal(env.Payload, &ack); err != nil {
				return fmt.Errorf("命令确认解析失败 commandID=%s: %w", env.ID, err)
			}
			s.HandleAck(serverID, env.ID, ack)
		case protocol.TypeLog:
			var l protocol.Log
			if json.Unmarshal(env.Payload, &l) != nil {
				continue
			}
			s.HandleLog(serverID, env.ID, l)
		case protocol.TypeResult:
			var res protocol.Result
			if err := json.Unmarshal(env.Payload, &res); err != nil {
				return fmt.Errorf("执行结果解析失败 commandID=%s: %w", env.ID, err)
			}
			s.HandleResult(serverID, env.ID, res)
		case protocol.TypeSysInfo:
			var info protocol.SysInfo
			if json.Unmarshal(env.Payload, &info) != nil {
				continue
			}
			s.HandleSysInfo(serverID, info)
		}
	}
}
