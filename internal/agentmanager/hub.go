package agentmanager

import (
	"fmt"
	"game-panel/internal/protocol"
	"github.com/gorilla/websocket"
	"sync"
	"time"
)

type agentConn struct {
	conn          *websocket.Conn
	mu            sync.Mutex
	lastCommandID string
	isClosed      bool
}

type Hub struct {
	conns         map[uint64]*agentConn
	mu            sync.RWMutex
	OnInterrupted func(serverID uint64, commandID string)
	OnOnline      func(serverID uint64)
	OnOffline     func(serverID uint64)
}

func NewHub() *Hub {
	return &Hub{
		conns: make(map[uint64]*agentConn),
	}
}

// Register 注册 Agent 连接并关闭同一服务器的旧连接。
func (h *Hub) Register(serverID uint64, conn *websocket.Conn) {
	h.mu.Lock()
	old := h.conns[serverID]
	h.conns[serverID] = &agentConn{conn: conn}
	h.mu.Unlock()

	if old != nil {
		h.closeAgent(serverID, old)
	}
	if h.OnOnline != nil {
		h.OnOnline(serverID)
	}
}

// Unregister 仅注销当前连接，避免旧连接触发下线。
func (h *Hub) Unregister(serverID uint64, conn *websocket.Conn) {
	h.mu.Lock()
	current := h.conns[serverID]
	if current == nil || current.conn != conn {
		h.mu.Unlock()
		return
	}
	delete(h.conns, serverID)
	h.mu.Unlock()

	h.closeAgent(serverID, current)
	h.offline(serverID)
}

// Send 向指定 Agent 串行发送消息并记录最近的命令 ID。
func (h *Hub) Send(serverID uint64, env protocol.Envelope) error {
	h.mu.RLock()
	agent, ok := h.conns[serverID]
	h.mu.RUnlock()

	if !ok {
		return fmt.Errorf("agent 离线 serverID=%d", serverID)
	}

	agent.mu.Lock()
	defer agent.mu.Unlock()

	if agent.isClosed {
		return fmt.Errorf("agent 连接已关闭 serverID=%d", serverID)
	}

	if err := agent.conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		_ = agent.conn.Close()
		return fmt.Errorf("agent 写超时设置失败: %w", err)
	}

	if env.Type == protocol.TypeCommand {
		agent.lastCommandID = env.ID
	}

	if err := agent.conn.WriteJSON(env); err != nil {
		_ = agent.conn.Close()
		return fmt.Errorf("命令发送失败，结果未知: %w", err)
	}

	return nil
}

// IsOnline 判断指定服务器的 Agent 是否在线。
func (h *Hub) IsOnline(serverID uint64) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()

	_, ok := h.conns[serverID]
	return ok
}

// Count 统计在线 Agent 数量。
func (h *Hub) Count() int {
	h.mu.RLock()
	defer h.mu.RUnlock()

	return len(h.conns)
}

// Disconnect 主动断开指定 Agent 并通知下线。
func (h *Hub) Disconnect(serverID uint64) {
	h.mu.Lock()
	agent := h.conns[serverID]
	delete(h.conns, serverID)
	h.mu.Unlock()

	if agent != nil {
		h.closeAgent(serverID, agent)
		h.offline(serverID)
	}
}

// closeAgent 关闭连接并报告最近一条命令的中断事件。
func (h *Hub) closeAgent(serverID uint64, agent *agentConn) {
	agent.mu.Lock()
	agent.isClosed = true
	_ = agent.conn.Close()

	id := agent.lastCommandID
	agent.mu.Unlock()
	if id != "" && h.OnInterrupted != nil {
		h.OnInterrupted(serverID, id)
	}
}

// offline 触发服务器下线回调。
func (h *Hub) offline(serverID uint64) {
	if h.OnOffline != nil {
		h.OnOffline(serverID)
	}
}
