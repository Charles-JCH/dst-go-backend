package agent

import (
	"context"
	"game-panel/internal/handler"
	"game-panel/internal/result"
	"game-panel/internal/service/agentauth"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"net/http"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024 * 64,
	WriteBufferSize: 1024 * 64,
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

type connServer interface {
	Serve(ctx context.Context, serverID uint64, conn *websocket.Conn, verify func(ctx context.Context) error)
}

type Handler struct {
	authService agentauth.Service
	agents      connServer
}

func NewHandler(authService agentauth.Service, agents connServer) *Handler {
	return &Handler{
		authService: authService,
		agents:      agents,
	}
}

// ServeWS 校验 Agent 令牌并建立 WebSocket 连接。
func (h *Handler) ServeWS(c *gin.Context) {
	ctx := c.Request.Context()

	token, ok := handler.BearerToken(c)
	if !ok {
		result.FailWithMsg(c, 401, "未授权")
		return
	}

	serverID, err := h.authService.Authenticate(ctx, token)
	if err != nil {
		result.Fail(c, err)
		return
	}

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	h.agents.Serve(ctx, serverID, conn, func(ctx context.Context) error {
		return h.authService.CheckServer(ctx, serverID)
	})
}
