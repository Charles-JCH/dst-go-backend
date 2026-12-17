package captcha

import (
	"context"
	"errors"
	"github.com/redis/go-redis/v9"
	"log/slog"
	"time"
)

type RedisStore struct {
	client *redis.Client
	prefix string
	expire time.Duration
}

func NewRedisStore(client *redis.Client, prefix string, expire time.Duration) *RedisStore {
	return &RedisStore{
		client: client,
		prefix: prefix,
		expire: expire,
	}
}

// Set 将图形验证码写入 Redis 并设置有效期。
func (s *RedisStore) Set(id string, value string) error {
	ctx := context.Background()
	key := s.prefix + id
	return s.client.Set(ctx, key, value, s.expire).Err()
}

// Get 读取图形验证码，读取失败时返回空串。
func (s *RedisStore) Get(id string, isClear bool) string {
	ctx := context.Background()

	val, err := s.GetWithContext(ctx, id, isClear)
	if err != nil {
		slog.ErrorContext(ctx, "图形验证码读取失败", "error", err)
		return ""
	}

	return val
}

// GetWithContext 读取验证码，需要清除时通过 GETDEL 原子取出。
func (s *RedisStore) GetWithContext(ctx context.Context, id string, isClear bool) (string, error) {
	key := s.prefix + id
	var val string
	var err error

	if isClear {
		val, err = s.client.GetDel(ctx, key).Result()
	} else {
		val, err = s.client.Get(ctx, key).Result()
	}

	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return val, nil
}

// Verify 比对非空验证码并按需清除。
func (s *RedisStore) Verify(id, answer string, isClear bool) bool {
	v := s.Get(id, isClear)
	return v != "" && v == answer
}
