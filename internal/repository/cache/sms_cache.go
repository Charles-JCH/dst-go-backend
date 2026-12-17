package cache

import (
	"context"
	"errors"
	"fmt"
	"github.com/redis/go-redis/v9"
	"time"
)

const smsCodePrefix = "sms_code:"

var ErrSMSCodeAttemptsExceeded = errors.New(
	"短信验证码错误次数已达上限",
)

var setCodeLua = redis.NewScript(`
redis.call('HSET', KEYS[1], 'code', ARGV[1], 'attempts', 0)
redis.call('PEXPIRE', KEYS[1], ARGV[2])
return 1
`)

var consumeCodeLua = redis.NewScript(`
local cachedCode = redis.call("HGET", KEYS[1], 'code')

if not cachedCode then
	return 0
end

if cachedCode == ARGV[1] then
	redis.call('DEL', KEYS[1])
	return 1
end

local attempts = redis.call('HINCRBY', KEYS[1], 'attempts', 1)
if attempts >= 3 then
	redis.call('DEL', KEYS[1])
	return -1
end

return 0
`)

type SMSCache interface {
	SetCode(ctx context.Context, scene, phone string, code string, ttl time.Duration) error
	ConsumeCode(ctx context.Context, scene, phone string, code string) (bool, error)
}

type smsCache struct {
	client *redis.Client
}

func NewSMSCache(client *redis.Client) SMSCache {
	return &smsCache{client: client}
}

// SetCode 按业务场景和手机号保存限时验证码。
func (c *smsCache) SetCode(ctx context.Context, scene, phone, code string, ttl time.Duration) error {
	if ttl.Milliseconds() <= 0 {
		return fmt.Errorf("短信验证码有效期须至少为 1 毫秒")
	}

	key := smsCodeKey(scene, phone)
	err := setCodeLua.Run(ctx, c.client, []string{key}, code, ttl.Milliseconds()).Err()
	if err != nil {
		return fmt.Errorf("短信验证码保存失败: %w", err)
	}
	return nil
}

// ConsumeCode 原子校验短信验证码，成功后销毁，失败时限制重试次数。
func (c *smsCache) ConsumeCode(ctx context.Context, scene, phone string, code string) (bool, error) {
	key := smsCodeKey(scene, phone)
	result, err := consumeCodeLua.Run(ctx, c.client, []string{key}, code).Int64()
	if err != nil {
		return false, fmt.Errorf("短信验证码消费失败: %w", err)
	}
	if result == -1 {
		return false, ErrSMSCodeAttemptsExceeded
	}
	return result == 1, nil
}

// smsCodeKey 按场景和手机号生成验证码缓存键。
func smsCodeKey(scene, phone string) string {
	return smsCodePrefix + scene + ":" + phone
}
