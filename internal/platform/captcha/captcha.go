package captcha

import (
	"context"
	"github.com/mojocn/base64Captcha"
	"github.com/redis/go-redis/v9"
	"time"
)

type Config struct {
	Expire    time.Duration
	ImgWidth  int
	ImgHeight int
	Length    int
	MaxSkew   float64
	DotCount  int
}

type Captcha interface {
	Generate() (id string, b64s string, err error)
	Verify(ctx context.Context, id string, answer string, isClear bool) (bool, error)
}

type captcha struct {
	driver *base64Captcha.DriverDigit
	store  *RedisStore
}

func NewCaptcha(cfg Config, rdb *redis.Client) Captcha {
	store := NewRedisStore(rdb, "captcha:", cfg.Expire)

	driver := base64Captcha.NewDriverDigit(
		cfg.ImgHeight,
		cfg.ImgWidth,
		cfg.Length,
		cfg.MaxSkew,
		cfg.DotCount,
	)

	return &captcha{
		driver: driver,
		store:  store,
	}
}

// Generate 生成图形验证码，返回标识和 Base64 图片。
func (c *captcha) Generate() (id string, b64s string, err error) {
	cp := base64Captcha.NewCaptcha(c.driver, c.store)
	id, b64s, _, err = cp.Generate()
	return id, b64s, err
}

// Verify 校验图形验证码并按需清除，保留存储错误。
func (c *captcha) Verify(ctx context.Context, id string, answer string, isClear bool) (bool, error) {
	value, err := c.store.GetWithContext(ctx, id, isClear)
	if err != nil {
		return false, err
	}
	return value != "" && value == answer, nil
}
