package router

import (
	"github.com/gin-gonic/gin"
)

// registerV1Routes 注册 v1 路由并划分认证范围。
func registerV1Routes(r *gin.Engine, h Handlers, rateLimit, auth gin.HandlerFunc) {
	v1 := r.Group("/api/v1")
	public := v1.Group("", rateLimit)

	authGroup := public.Group("/auth")
	{
		authGroup.GET("/captcha", h.Auth.GetCaptcha)
		authGroup.POST("/sms-code", h.Auth.SendSMSCode)
		authGroup.POST("/register", h.Auth.Register)
		authGroup.POST("/login", h.Auth.Login)
		authGroup.POST("/login/sms", h.Auth.LoginBySMS)
		authGroup.POST("/refresh", h.Auth.RefreshToken)
		authGroup.POST("/logout", h.Auth.Logout)
		authGroup.POST("/password/verify", h.Auth.VerifyResetCode)
		authGroup.POST("/password/reset", h.Auth.ResetPassword)
	}

	protected := public.Group("", auth)
	{
		protected.GET("/auth/profile", h.Auth.GetProfile)
		protected.GET("/dashboard", h.Dashboard.Overview)
		protected.GET("/game-env", h.GameEnv.List)

		serverGroup := protected.Group("/server")
		{
			serverGroup.POST("", h.Server.Create)
			serverGroup.GET("", h.Server.List)
			serverGroup.GET("/:id", h.Server.GetByID)
			serverGroup.PUT("/:id", h.Server.Update)
			serverGroup.DELETE("/:id", h.Server.Delete)
			serverGroup.POST("/:id/agent/install", h.Server.InstallAgent)
			serverGroup.GET("/:id/metrics", h.Server.ListMetrics)
			serverGroup.POST("/:id/deploy", h.Server.DeployGame)
			serverGroup.POST("/:id/game/update", h.Server.UpdateGame)
			serverGroup.GET("/:id/mods/:gameCode/workshop", h.ServerMod.Search)
			serverGroup.GET("/:id/mods/:gameCode", h.ServerMod.List)
			serverGroup.POST("/:id/mods/:gameCode", h.ServerMod.Add)
			serverGroup.DELETE("/:id/mods/:gameCode/:modID", h.ServerMod.Remove)
		}

		dstGroup := protected.Group("/dst")
		{
			dstGroup.POST("/init", h.Dst.Init)
			dstGroup.POST("", h.Dst.Create)
			dstGroup.GET("", h.Dst.List)
			dstGroup.GET("/world-options", h.Dst.WorldOptions)
			dstGroup.GET("/:id", h.Dst.GetByID)
			dstGroup.PUT("/:id", h.Dst.Update)
			dstGroup.DELETE("/:id", h.Dst.Delete)
			dstGroup.POST("/:id/start", h.Dst.Start)
			dstGroup.POST("/:id/stop", h.Dst.Stop)
			dstGroup.POST("/:id/status", h.Dst.Status)
			dstGroup.PUT("/:id/world", h.Dst.SaveWorld)
			dstGroup.POST("/:id/world/apply", h.Dst.ApplyWorld)
		}

		taskGroup := protected.Group("/tasks")
		{
			taskGroup.GET("", h.Task.List)
			taskGroup.GET("/active", h.Task.ListActive)
			taskGroup.GET("/:id", h.Task.GetByID)
			taskGroup.GET("/:id/logs", h.Task.ListLogs)
		}

		protected.POST("/ws/ticket", h.Auth.IssueWSTicket)
	}

	public.GET("/ws", h.Realtime.ServeWS)

	agentGroup := v1.Group("/agent")
	{
		agentGroup.GET("/ws", h.Agent.ServeWS)
	}
}
