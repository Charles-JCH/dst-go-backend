package agentclient

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const uninstallStepTimeout = 30 * time.Second

// Uninstall 删除安装文件并停止 Agent 服务，保留运行中的游戏进程。
func Uninstall(ctx context.Context, cfg ServiceConfig) {
	if err := checkServiceConfig(cfg); err != nil {
		slog.ErrorContext(ctx, "Agent 卸载失败", "error", err)
		return
	}

	steps := [][]string{
		{"systemctl", "disable", cfg.Name},
		{"rm", "-f", cfg.UnitPath},
		{"rm", "-rf", cfg.InstallDir},
		{"systemctl", "daemon-reload"},
		{"systemctl", "stop", "--no-block", cfg.Name},
	}
	for _, args := range steps {
		if err := runPrivileged(ctx, args...); err != nil {
			slog.WarnContext(ctx, "Agent 卸载步骤失败", "command", args, "error", err)
		}
	}
}

// checkServiceConfig 校验服务名和安装路径，防止卸载时误删系统目录。
func checkServiceConfig(cfg ServiceConfig) error {
	if cfg.Name == "" || cfg.UnitPath == "" || cfg.InstallDir == "" {
		return fmt.Errorf("未配置安装位置")
	}
	for _, p := range []string{cfg.UnitPath, cfg.InstallDir} {
		clean := filepath.Clean(p)
		if !filepath.IsAbs(clean) || clean == "/" || filepath.Dir(clean) == "/" {
			return fmt.Errorf("安装路径不安全 path=%s", p)
		}
	}
	return nil
}

// runPrivileged 执行特权命令，非 root 用户通过免密 sudo 提权。
func runPrivileged(ctx context.Context, args ...string) error {
	if os.Geteuid() != 0 {
		args = append([]string{"sudo", "-n"}, args...)
	}
	ctx, cancel := context.WithTimeout(ctx, uninstallStepTimeout)
	defer cancel()

	out, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}
