package realtime

import (
	"github.com/gorilla/websocket"
	"sync"
	"time"
)

const sendBuffer = 256

const (
	pingInterval = 30 * time.Second
	readTimeout  = 70 * time.Second
	writeTimeout = 10 * time.Second
)

type Event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

type Hub struct {
	mu      sync.RWMutex
	clients map[uint64]map[*client]struct{}
}

type client struct {
	conn      *websocket.Conn
	send      chan Event
	done      chan struct{}
	closeOnce sync.Once
}

func NewHub() *Hub {
	return &Hub{clients: make(map[uint64]map[*client]struct{})}
}

// Publish 向用户的所有连接推送事件，发送队列满时断开慢连接。
func (h *Hub) Publish(userID uint64, eventType string, data any) {
	event := Event{Type: eventType, Data: data}

	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients[userID] {
		select {
		case c.send <- event:
		default:
			c.close()
		}
	}
}

// Serve 管理已认证浏览器连接的消息收发和清理。
func (h *Hub) Serve(userID uint64, conn *websocket.Conn) {
	cl := newClient(conn)
	h.register(userID, cl)
	defer h.unregister(userID, cl)
	defer cl.close()

	go writeLoop(cl)
	readLoop(cl)
}

// register 注册连接并确保 ready 事件最先入队。
func (h *Hub) register(userID uint64, c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.clients[userID] == nil {
		h.clients[userID] = make(map[*client]struct{})
	}
	h.clients[userID][c] = struct{}{}
	c.send <- Event{Type: "ready"}
}

// unregister 移除浏览器连接并清理空的用户连接组。
func (h *Hub) unregister(userID uint64, c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	delete(h.clients[userID], c)
	if len(h.clients[userID]) == 0 {
		delete(h.clients, userID)
	}
}

func newClient(conn *websocket.Conn) *client {
	return &client{conn: conn, send: make(chan Event, sendBuffer), done: make(chan struct{})}
}

// close 关闭连接并通知写协程退出，允许重复调用。
func (c *client) close() {
	c.closeOnce.Do(func() {
		close(c.done)
		_ = c.conn.Close()
	})
}

// writeLoop 串行发送实时事件和心跳，避免并发写入。
func writeLoop(cl *client) {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	defer cl.close()

	for {
		select {
		case <-cl.done:
			return
		case event := <-cl.send:
			_ = cl.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
			if err := cl.conn.WriteJSON(event); err != nil {
				return
			}
		case <-ticker.C:
			if err := cl.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout)); err != nil {
				return
			}
		}
	}
}

// readLoop 处理心跳响应并检测浏览器断线。
func readLoop(cl *client) {
	_ = cl.conn.SetReadDeadline(time.Now().Add(readTimeout))
	cl.conn.SetPongHandler(func(string) error {
		return cl.conn.SetReadDeadline(time.Now().Add(readTimeout))
	})
	for {
		if _, _, err := cl.conn.ReadMessage(); err != nil {
			return
		}
	}
}
