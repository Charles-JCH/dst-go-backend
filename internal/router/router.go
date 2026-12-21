package router

import (
	"fmt"
	"game-panel/internal/config"
	"game-panel/internal/handler/v1/agent"
	"game-panel/internal/handler/v1/auth"
	"game-panel/internal/handler/v1/dashboard"
	"game-panel/internal/handler/v1/dst"
	"game-panel/internal/handler/v1/gameenv"
	"game-panel/internal/handler/v1/realtime"
	"game-panel/internal/handler/v1/server"
	"game-panel/internal/handler/v1/servermod"
	"game-panel/internal/handler/v1/task"
	"game-panel/internal/middleware"
	"game-panel/internal/platform/redis"
	authservice "game-panel/internal/service/auth"
	"github.com/gin-gonic/gin"
	"time"
)

type Handlers struct {
	Auth      *auth.Handler
	Dashboard *dashboard.Handler
	GameEnv   *gameenv.Handler
	Server    *server.Handler
	ServerMod *servermod.Handler
	Dst       *dst.Handler
	Task      *task.Handler
	Agent     *agent.Handler
	Realtime  *realtime.Handler
}

// InitRouter 初始化 HTTP 路由、中间件和可信代理。
func InitRouter(cfg config.ServerConfig, limiter redis.Limiter, authService authservice.Service, h Handlers) (*gin.Engine, error) {
	gin.SetMode(cfg.Mode)

	r := gin.New()
	if err := r.SetTrustedProxies([]string{"127.0.0.1"}); err != nil {
		return nil, fmt.Errorf("可信代理设置失败: %w", err)
	}

	r.Use(
		middleware.Trace(),
		middleware.Logger(),
		middleware.Recovery(),
		middleware.CORS(cfg.AllowedOrigins),
	)

	registerV1Routes(r, h,
		middleware.RateLimit(limiter, 20, time.Second),
		middleware.Auth(authService),
	)
	return r, nil
}
