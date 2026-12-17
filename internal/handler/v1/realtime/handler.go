package realtime

import (
	"context"
	"game-panel/internal/service/auth"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"net/http"
	"slices"
	"time"
)

const (
	authTimeout  = 10 * time.Second
	closeTimeout = 10 * time.Second
	readLimit    = 4 * 1024
)

type authMessage struct {
	Type   string `json:"type"`
	Ticket string `json:"ticket"`
}

type connServer interface {
	Serve(userID uint64, conn *websocket.Conn)
}

type Handler struct {
	hub         connServer
	authService auth.Service
	upgrader    websocket.Upgrader
}

func NewHandler(hub connServer, authService auth.Service, allowedOrigins []string) *Handler {
	return &Handler{
		hub:         hub,
		authService: authService,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				origin := r.Header.Get("Origin")
				return origin != "" && slices.Contains(allowedOrigins, origin)
			},
		},
	}
}

// ServeWS 建立浏览器实时连接，认证成功后开始推送事件。
func (h *Handler) ServeWS(c *gin.Context) {
	ctx := c.Request.Context()

	conn, err := h.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(readLimit)

	userID, ok := h.authenticate(ctx, conn)
	if !ok {
		_ = conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "unauthorized"),
			time.Now().Add(closeTimeout),
		)
		_ = conn.Close()
		return
	}

	h.hub.Serve(userID, conn)
}

// authenticate 限时读取认证首帧并消费一次性票据。
func (h *Handler) authenticate(ctx context.Context, conn *websocket.Conn) (uint64, bool) {
	if err := conn.SetReadDeadline(time.Now().Add(authTimeout)); err != nil {
		return 0, false
	}
	var msg authMessage
	if err := conn.ReadJSON(&msg); err != nil || msg.Type != "auth" || msg.Ticket == "" {
		return 0, false
	}
	userID, err := h.authService.ConsumeWSTicket(ctx, msg.Ticket)
	if err != nil {
		return 0, false
	}
	return userID, true
}
