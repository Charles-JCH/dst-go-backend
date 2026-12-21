package agentclient

import (
	"context"
	"encoding/json"
	"fmt"
	"game-panel/internal/protocol"
	"github.com/gorilla/websocket"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Client struct {
	cfg      ServerConfig
	identity IdentityConfig
	service  ServiceConfig
	sysInfo  SysInfoConfig
	metrics  *MetricsCollector
	executor *Executor
	token    string
	writeMu  sync.Mutex
}

func NewClient(serverCfg ServerConfig, identityCfg IdentityConfig, serviceCfg ServiceConfig, sysInfoCfg SysInfoConfig, exec *Executor) *Client {
	return &Client{
		cfg:      serverCfg,
		identity: identityCfg,
		service:  serviceCfg,
		sysInfo:  sysInfoCfg,
		metrics:  NewMetricsCollector(sysInfoCfg.DiskPath),
		executor: exec,
	}
}

// Start 加载或保存身份令牌，断线后定时重连。
func (c *Client) Start(ctx context.Context, token string) error {
	token = strings.TrimSpace(token)
	if token != "" {
		if err := SaveToken(c.identity.Path, token); err != nil {
			return err
		}
	} else {
		var err error
		token, err = LoadToken(c.identity.Path)
		if err != nil {
			return err
		}
	}
	c.token = token

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		if err := c.connectAndServe(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "平台连接异常", "error", err)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(c.cfg.ReconnectInterval):
		}
	}
}

// connectAndServe 连接平台，上报系统配置并处理消息和心跳。
func (c *Client) connectAndServe(ctx context.Context) error {
	header := http.Header{}
	header.Set("Authorization", "Bearer "+c.token)

	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = c.cfg.ConnectTimeout

	conn, resp, err := dialer.DialContext(ctx, c.cfg.WSURL, header)
	if err != nil {
		if resp != nil {
			return fmt.Errorf("websocket 连接失败 status=%d: %w", resp.StatusCode, err)
		}
		return fmt.Errorf("websocket 连接失败: %w", err)
	}
	defer conn.Close()

	if err := c.send(conn, "", protocol.TypeSysInfo, CollectSysInfo(c.sysInfo.DiskPath)); err != nil {
		return fmt.Errorf("系统配置上报失败: %w", err)
	}

	childCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	errCh := make(chan error, 2)
	go func() {
		errCh <- c.readLoop(ctx, conn)
	}()
	go func() {
		errCh <- c.heartbeatLoop(childCtx, conn)
	}()
	err = <-errCh

	cancel()
	_ = conn.Close()

	return err
}

// readLoop 接收平台命令和卸载通知。
func (c *Client) readLoop(ctx context.Context, conn *websocket.Conn) error {
	for {
		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			return fmt.Errorf("websocket 消息读取失败: %w", err)
		}

		switch env.Type {
		case protocol.TypeCommand:
			var payload protocol.CmdPayload
			if err := json.Unmarshal(env.Payload, &payload); err != nil {
				c.reject(ctx, conn, env.ID, protocol.RejectInvalidPayload)
				continue
			}
			go c.handleCommand(ctx, conn, env.ID, payload)
		case protocol.TypeUninstall:
			go Uninstall(ctx, c.service)
		}
	}
}

// sendAck 回传命令接收状态。
func (c *Client) sendAck(conn *websocket.Conn, id string, a protocol.Ack) error {
	return c.send(conn, id, protocol.TypeAck, a)
}

// send 串行写入 WebSocket 消息并限制写入时间。
func (c *Client) send(conn *websocket.Conn, id string, msgType string, payload any) error {
	env := protocol.Envelope{
		ID:   id,
		Type: msgType,
	}

	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("消息序列化失败: %w", err)
		}
		env.Payload = data
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return fmt.Errorf("websocket 写超时设置失败: %w", err)
	}
	if err := conn.WriteJSON(env); err != nil {
		return fmt.Errorf("websocket 消息发送失败: %w", err)
	}

	return nil
}

// handleCommand 按任务 ID 去重并回传执行结果，启动前先持久化 ID。
func (c *Client) handleCommand(ctx context.Context, conn *websocket.Conn, id string, payload protocol.CmdPayload) {
	taskID, err := strconv.ParseUint(id, 10, 64)
	if err != nil || taskID == 0 {
		c.reject(ctx, conn, id, protocol.RejectInvalidCommandID)
		return
	}
	isAcquired, isDuplicate := c.executor.Acquire(id)
	if isDuplicate {
		return
	}
	if !isAcquired {
		c.reject(ctx, conn, id, protocol.RejectBusy)
		return
	}
	defer c.executor.Release()

	path := c.identity.Path + ".command"
	record, err := loadCommand(path)
	if err != nil {
		slog.ErrorContext(ctx, "命令记录读取失败", "commandID", id, "error", err)
		c.reject(ctx, conn, id, protocol.RejectRecordUnavailable)
		return
	}
	if taskID < record.ID {
		c.reject(ctx, conn, id, protocol.RejectExpiredCommand)
		return
	}
	if taskID == record.ID {
		if err := c.sendResult(conn, id, &record.Result); err != nil {
			_ = conn.Close()
		}
		return
	}
	if err := c.sendAck(conn, id, protocol.Ack{IsAccepted: true}); err != nil {
		slog.WarnContext(ctx, "命令确认发送失败", "commandID", id, "error", err)
		_ = conn.Close()
		return
	}
	record = commandRecord{ID: taskID, Result: protocol.Result{ExitCode: -1}}
	if err := record.save(path); err != nil {
		slog.ErrorContext(ctx, "命令记录写入失败", "commandID", id, "error", err)
		_ = conn.Close()
		return
	}

	var reportOnce sync.Once
	logs := newLogFilter(func(line string) {
		if err := c.sendLog(conn, id, line); err != nil {
			reportOnce.Do(func() {
				slog.WarnContext(ctx, "执行日志发送失败", "commandID", id, "error", err)
				_ = conn.Close()
			})
		}
	})
	result := c.executor.Execute(ctx, payload, logs.Write)
	logs.Flush()
	record.Result = *result
	if err := record.save(path); err != nil {
		slog.ErrorContext(ctx, "命令结果记录失败", "commandID", id, "error", err)
	}

	if err := c.sendResult(conn, id, result); err != nil {
		slog.ErrorContext(ctx, "执行结果发送失败", "commandID", id, "success", result.IsSuccess, "exitCode", result.ExitCode, "error", err)
		_ = conn.Close()
	}
}

// sendLog 回传一行命令日志。
func (c *Client) sendLog(conn *websocket.Conn, id string, line string) error {
	return c.send(conn, id, protocol.TypeLog, protocol.Log{Content: line})
}

// sendResult 回传命令执行结果。
func (c *Client) sendResult(conn *websocket.Conn, id string, r *protocol.Result) error {
	return c.send(conn, id, protocol.TypeResult, r)
}

// heartbeatLoop 定期发送心跳和资源采样。
func (c *Client) heartbeatLoop(ctx context.Context, conn *websocket.Conn) error {
	ticker := time.NewTicker(c.cfg.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := c.send(conn, "", protocol.TypePing, c.metrics.Collect()); err != nil {
				return fmt.Errorf("心跳发送失败: %w", err)
			}
		}
	}
}

// reject 拒绝命令并回传原因。
func (c *Client) reject(ctx context.Context, conn *websocket.Conn, id string, reason string) {
	if err := c.sendAck(conn, id, protocol.Ack{IsAccepted: false, Reason: reason}); err != nil {
		slog.WarnContext(ctx, "命令确认发送失败", "commandID", id, "error", err)
		_ = conn.Close()
	}
}
