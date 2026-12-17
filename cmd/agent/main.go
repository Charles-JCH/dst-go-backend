package main

import (
	"context"
	"errors"
	"flag"
	"game-panel/internal/agentclient"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

// main 启动 Agent，收到退出信号后停止运行。
func main() {
	var configPath, token string
	flag.StringVar(&configPath, "c", "config/agent-config.yaml", "配置文件路径")
	flag.StringVar(&token, "token", "", "Agent Token")
	flag.Parse()
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := agentclient.Load(configPath)
	if err != nil {
		slog.Error("Agent 配置加载失败", "error", err)
		os.Exit(1)
	}

	exec := agentclient.NewExecutor(cfg.Executor)
	agentClient := agentclient.NewClient(cfg.Server, cfg.Identity, cfg.Service, cfg.SysInfo, exec)

	if err := agentClient.Start(ctx, token); err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		slog.Error("Agent 运行失败", "error", err)
		os.Exit(1)
	}
}
