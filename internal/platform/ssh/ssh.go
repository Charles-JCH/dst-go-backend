package ssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	gossh "golang.org/x/crypto/ssh"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxOutputBytes = 8 * 1024

var ErrHostKeyMismatch = errors.New("ssh 主机公钥不匹配")

type Config struct {
	Host     string
	Port     int
	User     string
	Password string
	HostKey  string
	Timeout  time.Duration
}

type Dialer interface {
	Dial(ctx context.Context, cfg Config) (Client, error)
}

type Client interface {
	HostKey() string
	Fingerprint() string
	Run(ctx context.Context, args ...string) (string, error)
	Upload(ctx context.Context, path string, content []byte, mode uint32) error
	Close() error
}

type dialer struct{}

type client struct {
	client  *gossh.Client
	hostKey gossh.PublicKey
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func NewDialer() Dialer {
	return &dialer{}
}

// Dial 建立 SSH 连接，已配置主机公钥时校验公钥。
func (d *dialer) Dial(ctx context.Context, cfg Config) (Client, error) {
	var hostKey gossh.PublicKey
	sshCfg := &gossh.ClientConfig{
		User:    cfg.User,
		Auth:    []gossh.AuthMethod{gossh.Password(cfg.Password)},
		Timeout: cfg.Timeout,
		HostKeyCallback: func(_ string, _ net.Addr, key gossh.PublicKey) error {
			if cfg.HostKey != "" {
				expected, _, _, _, err := gossh.ParseAuthorizedKey([]byte(cfg.HostKey))
				if err != nil {
					return fmt.Errorf("已记录的主机公钥解析失败: %w", err)
				}
				if !bytes.Equal(expected.Marshal(), key.Marshal()) {
					return ErrHostKeyMismatch
				}
			}
			hostKey = key
			return nil
		},
	}

	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	netDialer := net.Dialer{Timeout: cfg.Timeout}
	conn, err := netDialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("ssh 连接失败 addr=%s: %w", addr, err)
	}

	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	sshConn, chans, reqs, err := gossh.NewClientConn(conn, addr, sshCfg)
	stop()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ssh 握手失败 addr=%s: %w", addr, err)
	}

	return &client{
		client:  gossh.NewClient(sshConn, chans, reqs),
		hostKey: hostKey,
	}, nil
}

// HostKey 返回 authorized_keys 格式的主机公钥。
func (c *client) HostKey() string {
	return strings.TrimSpace(string(gossh.MarshalAuthorizedKey(c.hostKey)))
}

// Fingerprint 返回主机公钥的 SHA256 指纹。
func (c *client) Fingerprint() string {
	return gossh.FingerprintSHA256(c.hostKey)
}

// Run 逐个转义参数并执行远程命令，返回合并输出。
func (c *client) Run(ctx context.Context, args ...string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("ssh 命令为空")
	}
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = quote(arg)
	}
	return c.exec(ctx, strings.Join(quoted, " "), nil)
}

// Upload 通过标准输入上传文件并设置权限。
func (c *client) Upload(ctx context.Context, path string, content []byte, mode uint32) error {
	cmd := fmt.Sprintf("cat > %s && chmod %o %s", quote(path), mode, quote(path))
	if _, err := c.exec(ctx, cmd, content); err != nil {
		return fmt.Errorf("文件上传失败 path=%s: %w", path, err)
	}
	return nil
}

// Close 关闭 SSH 客户端连接。
func (c *client) Close() error {
	return c.client.Close()
}

// Write 只保留有限的诊断输出，超出部分仍正常消费。
func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if left := maxOutputBytes - b.buf.Len(); left > 0 {
		b.buf.Write(p[:min(len(p), left)])
	}
	return len(p), nil
}

// String 加锁读取当前缓冲区的文本。
func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// quote 将单个参数转义为 shell 单引号字符串。
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// exec 创建会话也可能阻塞，取消时关闭连接以中断整个调用。
func (c *client) exec(ctx context.Context, cmd string, stdin []byte) (string, error) {
	stop := context.AfterFunc(ctx, func() { _ = c.client.Close() })
	defer stop()
	session, err := c.client.NewSession()
	if err != nil {
		return "", fmt.Errorf("ssh 会话创建失败: %w", err)
	}
	defer session.Close()

	var output lockedBuffer
	session.Stdout = &output
	session.Stderr = &output
	if stdin != nil {
		session.Stdin = bytes.NewReader(stdin)
	}

	if err := session.Run(cmd); err != nil {
		if ctx.Err() != nil {
			return output.String(), ctx.Err()
		}
		return output.String(), err
	}
	return output.String(), nil
}
