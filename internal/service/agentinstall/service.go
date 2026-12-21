package agentinstall

import (
	"context"
	"errors"
	"fmt"
	"game-panel/internal/apperr"
	"game-panel/internal/model/entity"
	"game-panel/internal/platform/crypto"
	"game-panel/internal/platform/jwt"
	"game-panel/internal/platform/redis"
	"game-panel/internal/platform/ssh"
	"game-panel/internal/repository"
	serverrepo "game-panel/internal/repository/server"
	"game-panel/internal/service/task"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"time"
)

const (
	remoteDir     = "/opt/dst-agent"
	remoteBinary  = remoteDir + "/dst-agent"
	remoteScript  = remoteDir + "/dst.sh"
	remoteConfig  = remoteDir + "/config.yaml"
	remoteToken   = remoteDir + "/token"
	remoteCommand = remoteToken + ".command"
	remoteUnit    = remoteDir + "/dst-agent.service"
	systemdUnit   = "/etc/systemd/system/dst-agent.service"
	serviceName   = "dst-agent"
	gameDir       = "/home/charles"

	maxConcurrent      = 5
	taskTimeout        = 10 * time.Minute
	sshTimeout         = 15 * time.Second
	checkTimeout       = 5 * time.Second
	checksPerMinute    = 10
	maxDiagnosticBytes = 512
)

var sensitiveOutput = regexp.MustCompile(`(?i)(?:password|passwd|token|secret|authorization|验证码|密码|令牌)["']?\s*[:=][^\r\n]*|bearer\s+\S+`)

var archNames = map[string]string{
	"x86_64":  "amd64",
	"aarch64": "arm64",
}

type Config struct {
	BinaryDir     string
	ScriptPath    string
	WSURL         string
	OnlineTimeout time.Duration
}

type Service interface {
	CheckConnection(ctx context.Context, server *entity.Server, password string) (string, error)
	Enqueue(taskID uint64)
}

type AgentConn interface {
	IsOnline(serverID uint64) bool
	Disconnect(serverID uint64)
}

type installError struct {
	msg string
	err error
}

type service struct {
	cfg        Config
	serverRepo serverrepo.Repository
	tasks      task.Service
	encryptor  crypto.Encryptor
	tokens     jwt.TokenManager
	dialer     ssh.Dialer
	limiter    redis.Limiter
	agent      AgentConn
	sem        chan struct{}
}

func NewService(
	cfg Config,
	serverRepo serverrepo.Repository,
	tasks task.Service,
	encryptor crypto.Encryptor,
	tokens jwt.TokenManager,
	dialer ssh.Dialer,
	limiter redis.Limiter,
	agent AgentConn,
) Service {
	return &service{
		cfg:        cfg,
		serverRepo: serverRepo,
		tasks:      tasks,
		encryptor:  encryptor,
		tokens:     tokens,
		dialer:     dialer,
		limiter:    limiter,
		agent:      agent,
		sem:        make(chan struct{}, maxConcurrent),
	}
}

// CheckConnection 保存凭证前验证 SSH 登录和安装权限，返回本次连接的主机公钥。
func (s *service) CheckConnection(ctx context.Context, server *entity.Server, password string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	key := fmt.Sprintf("ratelimit:ssh:%d", server.UserID)
	isAllowed, err := s.limiter.Allow(ctx, key, checksPerMinute, time.Minute)
	if err != nil {
		return "", apperr.InternalWithLog(ctx, "SSH 连接限流检查失败", "服务器连接验证失败", err, "userID", server.UserID)
	}
	if !isAllowed {
		return "", apperr.TooManyRequests("SSH 连接验证过于频繁，请稍后再试")
	}

	client, connErr := s.connect(ctx, server, password)
	if connErr != nil {
		reason := connErr.Error()
		if ctx.Err() != nil {
			reason = ctx.Err().Error() + ": " + reason
		}
		slog.WarnContext(ctx, "SSH 连接验证失败", "userID", server.UserID, "serverID", server.ID,
			"serverIP", server.IP, "port", server.Port, "error", reason)
		return "", apperr.BadRequest(connErr.msg)
	}
	defer client.Close()
	return client.HostKey(), nil
}

// Enqueue 在并发上限内异步执行已提交的安装任务。
func (s *service) Enqueue(taskID uint64) {
	go func() {
		s.sem <- struct{}{}
		defer func() { <-s.sem }()
		s.run(taskID)
	}()
}

// Error 返回安装失败原因及可用的底层错误信息。
func (e *installError) Error() string {
	if e.err == nil {
		return e.msg
	}
	return e.msg + ": " + e.err.Error()
}

// run 启动待安装任务，限时执行并记录最终结果。
func (s *service) run(taskID uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), taskTimeout)
	defer cancel()

	task, err := s.tasks.Start(ctx, taskID, entity.TaskStageConnecting)
	if err != nil {
		s.tasks.Finish(ctx, taskID, "安装任务启动失败，请重试", nil)
		return
	}
	if task == nil {
		return
	}

	var message string
	if err := s.safeInstall(ctx, task); err != nil {
		message = "Agent 安装失败"
		var ie *installError
		if errors.As(err, &ie) {
			message = ie.msg
		}
		slog.ErrorContext(ctx, "Agent 安装失败", "taskID", taskID, "serverID", task.ResourceID, "error", err)
		s.tasks.AppendLog(context.WithoutCancel(ctx), task, "安装失败："+message)
	} else {
		slog.InfoContext(ctx, "Agent 安装完成", "taskID", taskID, "serverID", task.ResourceID)
		s.tasks.AppendLog(ctx, task, "Agent 已连接平台，安装完成")
	}

	s.tasks.Finish(ctx, taskID, message, nil)
}

// safeInstall 将安装过程中的 panic 转为任务错误。
func (s *service) safeInstall(ctx context.Context, task *entity.Task) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("安装过程异常: %v\n%s", r, debug.Stack())
		}
	}()
	return s.install(ctx, task)
}

// connect 验证 SSH 身份和非 root 用户的免密 sudo 权限，成功后由调用方关闭连接。
func (s *service) connect(ctx context.Context, server *entity.Server, password string) (ssh.Client, *installError) {
	client, err := s.dialer.Dial(ctx, ssh.Config{
		Host:     server.IP,
		Port:     server.Port,
		User:     server.Username,
		Password: password,
		HostKey:  server.SSHHostKey,
		Timeout:  sshTimeout,
	})
	if errors.Is(err, ssh.ErrHostKeyMismatch) {
		return nil, fail("服务器主机指纹与首次连接时不一致，已停止连接；如服务器重装过系统，请在编辑中重新填写 SSH 密码后重试", commandError(err, "", password))
	}
	if err != nil {
		return nil, fail("SSH 连接失败，请检查 IP、端口、用户名和密码", commandError(err, "", password))
	}
	if server.Username != "root" {
		if out, err := client.Run(ctx, "sudo", "-n", "true"); err != nil {
			_ = client.Close()
			return nil, fail("该用户没有免密 sudo 权限，请使用 root 或已配置 sudo 免密的用户", commandError(err, out, password))
		}
	}
	return client, nil
}

// install 通过 SSH 安装 Agent 并轮换令牌，以上线为成功条件。
func (s *service) install(ctx context.Context, task *entity.Task) error {
	server, err := s.serverRepo.FindByID(ctx, task.ResourceID)
	if errors.Is(err, repository.ErrNotFound) {
		return fail("服务器已删除", nil)
	}
	if err != nil {
		return fail("服务器查询失败", err)
	}
	password, err := s.encryptor.Decrypt(server.Password)
	if err != nil {
		return fail("SSH 密码解密失败", err)
	}
	script, err := os.ReadFile(s.cfg.ScriptPath)
	if err != nil {
		return fail("dst 脚本读取失败", err)
	}

	s.tasks.AppendLog(ctx, task, fmt.Sprintf("正在连接 %s:%d", server.IP, server.Port))
	client, connErr := s.connect(ctx, server, password)
	if connErr != nil {
		return connErr
	}
	defer client.Close()

	if server.SSHHostKey == "" {
		if err := s.serverRepo.SetSSHHostKey(ctx, server.ID, client.HostKey()); err != nil {
			return fail("主机指纹保存失败", err)
		}
		s.tasks.AppendLog(ctx, task, "首次连接，已记录主机指纹 "+client.Fingerprint())
	}

	sudo := func(args ...string) []string {
		if server.Username == "root" {
			return args
		}
		return append([]string{"sudo", "-n"}, args...)
	}
	out, err := client.Run(ctx, "uname", "-m")
	if err != nil {
		return fail("系统架构检测失败", commandError(err, out, password))
	}
	arch, ok := archNames[strings.TrimSpace(out)]
	if !ok {
		return fail("不支持的系统架构", commandError(errors.New("uname -m"), out, password))
	}
	binary, err := os.ReadFile(filepath.Join(s.cfg.BinaryDir, "dst-agent-linux-"+arch))
	if err != nil {
		return fail("平台缺少该架构的 Agent 程序", err)
	}

	version, err := s.serverRepo.IncrAgentTokenVersion(ctx, server.ID)
	if err != nil {
		return fail("Agent 令牌生成失败", err)
	}
	token, err := s.tokens.GenerateAgentToken(server.ID, version)
	if err != nil {
		return fail("Agent 令牌生成失败", err)
	}
	s.agent.Disconnect(server.ID)

	s.tasks.UpdateStage(ctx, task.ID, entity.TaskStageUploading, "正在上传 Agent 和 dst 脚本")
	// 首次安装可能没有服务。旧进程未停下时不能清理它仍会写入的命令记录。
	if out, err := client.Run(ctx, sudo("systemctl", "stop", serviceName)...); err != nil {
		state, _ := client.Run(ctx, sudo("systemctl", "show", serviceName, "--property=LoadState", "--value")...)
		if strings.TrimSpace(state) != "not-found" {
			return fail("旧 Agent 停止失败", commandError(err, out, password, token))
		}
	}
	for _, args := range [][]string{
		sudo("mkdir", "-p", remoteDir),
		sudo("chown", server.Username+":", remoteDir),
	} {
		if out, err := client.Run(ctx, args...); err != nil {
			return fail("安装目录创建失败", commandError(err, out, password, token))
		}
	}
	files := []struct {
		path    string
		content []byte
		mode    uint32
	}{
		{remoteBinary, binary, 0o755},
		{remoteScript, script, 0o755},
		{remoteConfig, s.agentConfig(), 0o600},
		{remoteToken, []byte(token), 0o600},
		{remoteUnit, unitFile(server.Username), 0o644},
	}
	for _, f := range files {
		if err := client.Upload(ctx, f.path, f.content, f.mode); err != nil {
			return fail("文件上传失败", commandError(err, "", password, token))
		}
	}

	// 安装时任务 ID 可能已重新计数；普通重启和断线重连仍保留去重记录。
	if out, err := client.Run(ctx, sudo("rm", "-f", remoteCommand, remoteCommand+".tmp")...); err != nil {
		return fail("旧命令记录清理失败", commandError(err, out, password, token))
	}

	s.tasks.UpdateStage(ctx, task.ID, entity.TaskStageInstalling, "正在注册并启动 Agent 服务")
	for _, args := range [][]string{
		sudo("install", "-m", "0644", remoteUnit, systemdUnit),
		sudo("systemctl", "daemon-reload"),
		sudo("systemctl", "enable", serviceName),
		sudo("systemctl", "restart", serviceName),
	} {
		if out, err := client.Run(ctx, args...); err != nil {
			return fail("Agent 服务启动失败", commandError(err, out, password, token))
		}
	}

	s.tasks.UpdateStage(ctx, task.ID, entity.TaskStageWaitingOnline, "等待 Agent 连接平台")
	if !s.waitOnline(ctx, server.ID) {
		return fail("Agent 未在规定时间内连接平台，请检查服务器能否访问平台地址", nil)
	}
	return nil
}

// fail 封装安装失败时的用户提示和内部错误。
func fail(msg string, err error) *installError {
	return &installError{msg: msg, err: err}
}

// commandError 只向内部日志提供脱敏的单行诊断，先替换凭证再截断。
func commandError(err error, output string, secrets ...string) error {
	detail := err.Error()
	if output != "" {
		detail += ": " + output
	}
	for _, secret := range secrets {
		if secret != "" {
			detail = strings.ReplaceAll(detail, secret, "****")
		}
	}
	detail = sensitiveOutput.ReplaceAllString(detail, "****")
	detail = strings.Join(strings.Fields(detail), " ")
	if len(detail) > maxDiagnosticBytes {
		detail = detail[:maxDiagnosticBytes-len("…")] + "…"
	}
	return errors.New(strings.ToValidUTF8(detail, ""))
}

// agentConfig 生成 Agent 连接平台和执行脚本所需的配置。
func (s *service) agentConfig() []byte {
	return []byte(fmt.Sprintf(`server:
  ws_url: %q
  heartbeat_interval: 30s
  connect_timeout: 10s
  reconnect_interval: 5s

executor:
  script_path: %q
  exec_timeout: 2h

identity:
  path: %q

service:
  name: %q
  unit_path: %q
  install_dir: %q

sysinfo:
  disk_path: %q
`, s.cfg.WSURL, remoteScript, remoteToken, serviceName, systemdUnit, remoteDir, gameDir))
}

// unitFile 生成 systemd 服务配置，重启 Agent 时保留游戏进程。
func unitFile(username string) []byte {
	return []byte(fmt.Sprintf(`[Unit]
Description=DST Agent
After=network-online.target
Wants=network-online.target

[Service]
User=%s
ExecStart=%s -c %s
Restart=always
RestartSec=5
# 游戏进程由 dst.sh 通过 screen 启动，重启 Agent 时不能连带结束
KillMode=process

[Install]
WantedBy=multi-user.target
`, username, remoteBinary, remoteConfig))
}

// waitOnline 在规定时间内等待 Agent 上线。
func (s *service) waitOnline(ctx context.Context, serverID uint64) bool {
	ctx, cancel := context.WithTimeout(ctx, s.cfg.OnlineTimeout)
	defer cancel()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if s.agent.IsOnline(serverID) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
}
