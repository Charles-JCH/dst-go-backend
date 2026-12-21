package bootstrap

import (
	"context"
	"fmt"
	"game-panel/internal/agentmanager"
	"game-panel/internal/config"
	agenthandler "game-panel/internal/handler/v1/agent"
	authhandler "game-panel/internal/handler/v1/auth"
	dashboardhandler "game-panel/internal/handler/v1/dashboard"
	dsthandler "game-panel/internal/handler/v1/dst"
	gameenvhandler "game-panel/internal/handler/v1/gameenv"
	realtimehandler "game-panel/internal/handler/v1/realtime"
	serverhandler "game-panel/internal/handler/v1/server"
	servermodhandler "game-panel/internal/handler/v1/servermod"
	taskhandler "game-panel/internal/handler/v1/task"
	"game-panel/internal/platform/captcha"
	"game-panel/internal/platform/crypto"
	"game-panel/internal/platform/jwt"
	"game-panel/internal/platform/redis"
	"game-panel/internal/platform/sms"
	"game-panel/internal/platform/ssh"
	"game-panel/internal/platform/steam"
	"game-panel/internal/realtime"
	"game-panel/internal/repository"
	"game-panel/internal/repository/cache"
	dashboardrepo "game-panel/internal/repository/dashboard"
	dstrepo "game-panel/internal/repository/dst"
	gameenvrepo "game-panel/internal/repository/gameenv"
	serverrepo "game-panel/internal/repository/server"
	servermodrepo "game-panel/internal/repository/servermod"
	taskrepo "game-panel/internal/repository/task"
	"game-panel/internal/repository/user"
	"game-panel/internal/router"
	"game-panel/internal/service/agentauth"
	"game-panel/internal/service/agentcommand"
	"game-panel/internal/service/agentevent"
	"game-panel/internal/service/agentinstall"
	authservice "game-panel/internal/service/auth"
	captchaservice "game-panel/internal/service/captcha"
	dashboardservice "game-panel/internal/service/dashboard"
	dstservice "game-panel/internal/service/dst"
	gamedeployservice "game-panel/internal/service/gamedeploy"
	gameenvservice "game-panel/internal/service/gameenv"
	serverservice "game-panel/internal/service/server"
	servermodservice "game-panel/internal/service/servermod"
	smsservice "game-panel/internal/service/sms"
	taskservice "game-panel/internal/service/task"
	"game-panel/internal/validator"
	"log/slog"
)

// Run 初始化平台，处理遗留任务并启动 HTTP 服务。
func Run(configPath string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("配置加载失败: %w", err)
	}

	if _, err := InitLogger(cfg.Log, cfg.App.Env); err != nil {
		return err
	}

	encryptor, err := crypto.NewAESEncryptor(cfg.Crypto.AESKey)
	if err != nil {
		return fmt.Errorf("AES 加密组件初始化失败: %w", err)
	}

	sqlite, err := InitSQLite(cfg.SQLite)
	if err != nil {
		return err
	}
	sqlDB, err := sqlite.DB()
	if err != nil {
		return fmt.Errorf("数据库连接池获取失败: %w", err)
	}
	defer func() {
		if err := sqlDB.Close(); err != nil {
			slog.Error("sqlite 关闭失败", "error", err)
		}
	}()

	rdb, err := InitRedis(cfg.Redis)
	if err != nil {
		return err
	}
	defer func() {
		if err := rdb.Close(); err != nil {
			slog.Error("redis 关闭失败", "error", err)
		}
	}()

	limiter := redis.NewLimiter(rdb)
	captchaManager := captcha.NewCaptcha(captcha.Config(cfg.Captcha), rdb)
	jwtManager := jwt.NewTokenManager(jwt.Config(cfg.JWT))
	passwordHasher := crypto.NewPasswordHasher()
	agentHub := agentmanager.NewHub()
	realtimeHub := realtime.NewHub()

	var smsClient sms.Client
	switch cfg.SMS.Provider {
	case "aliyun":
		smsClient, err = sms.NewAliyunSMSClient(sms.Config(cfg.SMS.Aliyun))
		if err != nil {
			return err
		}
	case "mock":
		smsClient = sms.NewMockSMSClient()
	default:
		return fmt.Errorf("不支持短信服务商 provider=%q", cfg.SMS.Provider)
	}

	userRepo := user.NewRepository(sqlite)
	gameEnvRepo := gameenvrepo.NewRepository(sqlite)
	serverRepo := serverrepo.NewRepository(sqlite)
	serverModRepo := servermodrepo.NewRepository(sqlite)
	dstRepo := dstrepo.NewRepository(sqlite)
	taskRepo := taskrepo.NewRepository(sqlite)
	txManager := repository.NewTransaction(sqlite)
	authCache := cache.NewAuthCache(rdb)
	smsCache := cache.NewSMSCache(rdb)
	smsLimit := cache.NewSMSLimit(rdb)
	metricsCache := cache.NewMetricsCache(rdb)
	modCache := cache.NewModCache(rdb)

	agentService := agentmanager.NewService(agentHub)
	dashboardService := dashboardservice.NewService(dashboardrepo.NewRepository(sqlite), agentService)
	taskService := taskservice.NewService(taskRepo, txManager, realtimeHub)
	agentCommands := agentcommand.NewService(taskService, agentService)

	captchaService := captchaservice.NewService(captchaManager)
	smsService := smsservice.NewService(captchaManager, smsCache, smsClient, smsLimit, cache.SMSLimitPolicy(cfg.SMS.Limit))
	authService := authservice.NewService(captchaService, smsService, jwtManager, authCache, userRepo, passwordHasher)
	gameEnvService := gameenvservice.NewService(gameEnvRepo)
	agentInstaller := agentinstall.NewService(
		agentinstall.Config(cfg.Agent),
		serverRepo,
		taskService,
		encryptor,
		jwtManager,
		ssh.NewDialer(),
		limiter,
		agentService,
	)
	serverService := serverservice.NewService(dstRepo, serverRepo, serverModRepo, taskService, metricsCache, txManager, encryptor, agentInstaller, agentService)
	dstService := dstservice.NewService(dstRepo, serverRepo, serverModRepo, taskService, txManager, agentService, encryptor, agentCommands)
	serverModService := servermodservice.NewService(serverRepo, serverModRepo, dstRepo, taskService, txManager, steam.NewClient(steam.Config(cfg.Steam)), modCache)
	deployService := gamedeployservice.NewService(serverRepo, gameEnvRepo, agentCommands)

	authHandler := authhandler.NewHandler(authService, cfg.JWT.RefreshExpire, cfg.Server.IsCookieSecure)
	gameEnvHandler := gameenvhandler.NewHandler(gameEnvService)
	serverHandler := serverhandler.NewHandler(serverService, deployService)
	serverModHandler := servermodhandler.NewHandler(serverModService)
	dstHandler := dsthandler.NewHandler(dstService)
	taskHandler := taskhandler.NewHandler(taskService)
	realtimeHandler := realtimehandler.NewHandler(realtimeHub, authService, cfg.Server.AllowedOrigins)

	agentAuth := agentauth.NewService(jwtManager, serverRepo)
	agentEvents := agentevent.NewService(serverRepo, metricsCache, realtimeHub)
	agentService.OnAck = agentCommands.OnAck
	agentService.OnLog = agentCommands.OnLog
	agentService.OnResult = agentCommands.OnResult
	agentService.OnInterrupted = agentCommands.OnInterrupted
	agentService.OnSysInfo = agentEvents.OnSysInfo
	agentService.OnMetrics = agentEvents.OnMetrics
	agentService.OnOnline = agentEvents.OnOnline
	agentService.OnOffline = agentEvents.OnOffline
	agentService.OnDisconnected = agentEvents.OnDisconnected
	agentHandler := agenthandler.NewHandler(agentAuth, agentService)

	if err := validator.Register(); err != nil {
		return fmt.Errorf("参数校验规则注册失败: %w", err)
	}

	engine, err := router.InitRouter(cfg.Server, limiter, authService, router.Handlers{
		Auth:      authHandler,
		Dashboard: dashboardhandler.NewHandler(dashboardService),
		GameEnv:   gameEnvHandler,
		Server:    serverHandler,
		ServerMod: serverModHandler,
		Dst:       dstHandler,
		Task:      taskHandler,
		Agent:     agentHandler,
		Realtime:  realtimeHandler,
	})
	if err != nil {
		return err
	}

	if err := taskService.Recover(context.Background(), agentInstaller.Enqueue); err != nil {
		return fmt.Errorf("任务恢复失败: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go taskService.RunFinalizer(ctx)

	return RunHTTPServer(cfg.Server, engine)
}
