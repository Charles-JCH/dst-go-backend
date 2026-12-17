package cache

import (
	"context"
	"encoding/json"
	"game-panel/internal/model/entity"
	"github.com/redis/go-redis/v9"
	"time"
)

const (
	modInfoPrefix = "mod_info:"
	ModInfoTTL    = time.Hour
)

type ModCache interface {
	GetMany(ctx context.Context, gameCode string, modIDs []string) (map[string]entity.ModInfo, error)
	SetMany(ctx context.Context, gameCode string, mods []entity.ModInfo) error
}

type modCache struct {
	client *redis.Client
}

func NewModCache(client *redis.Client) ModCache {
	return &modCache{client: client}
}

// GetMany 批量读取缓存命中的模组信息。
func (c *modCache) GetMany(ctx context.Context, gameCode string, modIDs []string) (map[string]entity.ModInfo, error) {
	infos := make(map[string]entity.ModInfo, len(modIDs))
	if len(modIDs) == 0 {
		return infos, nil
	}

	keys := make([]string, len(modIDs))
	for i, modID := range modIDs {
		keys[i] = modInfoKey(gameCode, modID)
	}
	values, err := c.client.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	for i, value := range values {
		text, ok := value.(string)
		if !ok {
			continue
		}
		var info entity.ModInfo
		if json.Unmarshal([]byte(text), &info) != nil {
			continue
		}
		infos[modIDs[i]] = info
	}
	return infos, nil
}

// SetMany 批量缓存模组信息并设置有效期。
func (c *modCache) SetMany(ctx context.Context, gameCode string, mods []entity.ModInfo) error {
	if len(mods) == 0 {
		return nil
	}

	pipe := c.client.Pipeline()
	for _, mod := range mods {
		data, err := json.Marshal(mod)
		if err != nil {
			return err
		}
		pipe.Set(ctx, modInfoKey(gameCode, mod.ModID), data, ModInfoTTL)
	}
	_, err := pipe.Exec(ctx)
	return err
}

// modInfoKey 生成模组信息的缓存键。
func modInfoKey(gameCode string, modID string) string {
	return modInfoPrefix + gameCode + ":" + modID
}
