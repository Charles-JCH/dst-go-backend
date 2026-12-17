package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"game-panel/internal/repository"
	"github.com/redis/go-redis/v9"
	"time"
)

const (
	tokenBlacklistPrefix = "token_blacklist:"
	resetTokenPrefix     = "reset_token:"
	wsTicketPrefix       = "ws_ticket:"
)

type AuthCache interface {
	AddTokenToBlacklist(ctx context.Context, jti string, ttl time.Duration) error
	IsTokenInBlacklist(ctx context.Context, jti string) (bool, error)
	ConsumeRefreshToken(ctx context.Context, jti string, ttl time.Duration) (bool, error)

	SetResetToken(ctx context.Context, token string, userID uint64, tokenVersion uint64, ttl time.Duration) error
	GetResetToken(ctx context.Context, token string) (*ResetTokenData, error)
	DelResetToken(ctx context.Context, token string) error

	SetWSTicket(ctx context.Context, ticket string, userID uint64, ttl time.Duration) error
	ConsumeWSTicket(ctx context.Context, ticket string) (uint64, error)
}

type ResetTokenData struct {
	UserID       uint64 `json:"userID"`
	TokenVersion uint64 `json:"tokenVersion"`
}

type authCache struct {
	client *redis.Client
}

func NewAuthCache(client *redis.Client) AuthCache {
	return &authCache{client: client}
}

// AddTokenToBlacklist 将令牌 ID 加入黑名单，保留至令牌过期。
func (c *authCache) AddTokenToBlacklist(ctx context.Context, jti string, ttl time.Duration) error {
	key := tokenBlacklistPrefix + jti
	return c.client.Set(ctx, key, "1", ttl).Err()
}

// IsTokenInBlacklist 判断令牌 ID 是否已被注销。
func (c *authCache) IsTokenInBlacklist(ctx context.Context, jti string) (bool, error) {
	key := tokenBlacklistPrefix + jti
	count, err := c.client.Exists(ctx, key).Result()
	return count > 0, err
}

// ConsumeRefreshToken 原子标记刷新凭证已使用，仅首次消费成功。
func (c *authCache) ConsumeRefreshToken(ctx context.Context, jti string, ttl time.Duration) (bool, error) {
	if jti == "" {
		return false, errors.New("刷新凭证为空")
	}
	if ttl <= 0 {
		return false, errors.New("刷新凭证已过期")
	}

	key := tokenBlacklistPrefix + jti

	isConsumed, err := c.client.SetNX(ctx, key, "1", ttl).Result()
	if err != nil {
		return false, fmt.Errorf("刷新凭证消费失败: %w", err)
	}

	return isConsumed, nil
}

// SetResetToken 缓存密码重置凭证关联的用户 ID 和令牌版本。
func (c *authCache) SetResetToken(ctx context.Context, token string, userID uint64, tokenVersion uint64, ttl time.Duration) error {
	data, err := json.Marshal(ResetTokenData{
		UserID:       userID,
		TokenVersion: tokenVersion,
	})
	if err != nil {
		return fmt.Errorf("密码重置凭证序列化失败: %w", err)
	}

	key := resetTokenPrefix + token
	return c.client.Set(ctx, key, string(data), ttl).Err()
}

// GetResetToken 读取密码重置凭证关联的用户和版本信息。
func (c *authCache) GetResetToken(ctx context.Context, token string) (*ResetTokenData, error) {
	key := resetTokenPrefix + token

	val, err := c.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return nil, repository.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("密码重置凭证读取失败: %w", err)
	}

	var data ResetTokenData
	if err := json.Unmarshal([]byte(val), &data); err != nil {
		return nil, err
	}

	return &data, nil
}

// DelResetToken 删除密码重置凭证。
func (c *authCache) DelResetToken(ctx context.Context, token string) error {
	key := resetTokenPrefix + token
	return c.client.Del(ctx, key).Err()
}

// SetWSTicket 缓存一次性 WebSocket 票据及其所属用户。
func (c *authCache) SetWSTicket(ctx context.Context, ticket string, userID uint64, ttl time.Duration) error {
	return c.client.Set(ctx, wsTicketPrefix+ticket, userID, ttl).Err()
}

// ConsumeWSTicket 原子取出并删除票据，返回所属用户 ID。
func (c *authCache) ConsumeWSTicket(ctx context.Context, ticket string) (uint64, error) {
	userID, err := c.client.GetDel(ctx, wsTicketPrefix+ticket).Uint64()
	if errors.Is(err, redis.Nil) {
		return 0, repository.ErrNotFound
	}
	return userID, err
}
