package cache

import (
	"context"
	"encoding/json"
	"errors"
	"game-panel/internal/model/entity"
	"github.com/redis/go-redis/v9"
	"strconv"
	"time"
)

const (
	serverMetricsPrefix = "server_metrics:"
	MetricsRetention    = time.Hour
)

type MetricsCache interface {
	Add(ctx context.Context, serverID uint64, metrics entity.ServerMetrics) error
	List(ctx context.Context, serverID uint64, since time.Time) ([]entity.ServerMetrics, error)
	Latest(ctx context.Context, serverIDs []uint64) (map[uint64]entity.ServerMetrics, error)
	Delete(ctx context.Context, serverID uint64) error
}

type metricsCache struct {
	client *redis.Client
}

func NewMetricsCache(client *redis.Client) MetricsCache {
	return &metricsCache{client: client}
}

// Add 按采样时间写入资源用量并清理过期记录。
func (c *metricsCache) Add(ctx context.Context, serverID uint64, metrics entity.ServerMetrics) error {
	data, err := json.Marshal(metrics)
	if err != nil {
		return err
	}
	key := metricsKey(serverID)
	expired := metrics.Time.Add(-MetricsRetention).UnixMilli()
	_, err = c.client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.ZAdd(ctx, key, redis.Z{Score: float64(metrics.Time.UnixMilli()), Member: data})
		pipe.ZRemRangeByScore(ctx, key, "-inf", "("+strconv.FormatInt(expired, 10))
		pipe.Expire(ctx, key, MetricsRetention)
		return nil
	})
	return err
}

// List 按时间升序查询指定时间以来的资源采样。
func (c *metricsCache) List(ctx context.Context, serverID uint64, since time.Time) ([]entity.ServerMetrics, error) {
	members, err := c.client.ZRangeByScore(ctx, metricsKey(serverID), &redis.ZRangeBy{
		Min: strconv.FormatInt(since.UnixMilli(), 10),
		Max: "+inf",
	}).Result()
	if err != nil {
		return nil, err
	}
	list := make([]entity.ServerMetrics, 0, len(members))
	for _, member := range members {
		var m entity.ServerMetrics
		if err := json.Unmarshal([]byte(member), &m); err != nil {
			continue
		}
		list = append(list, m)
	}
	return list, nil
}

// Latest 批量读取服务器最新采样，跳过无数据的服务器。
func (c *metricsCache) Latest(ctx context.Context, serverIDs []uint64) (map[uint64]entity.ServerMetrics, error) {
	result := make(map[uint64]entity.ServerMetrics, len(serverIDs))
	if len(serverIDs) == 0 {
		return result, nil
	}

	cmds := make([]*redis.StringSliceCmd, len(serverIDs))
	_, err := c.client.Pipelined(ctx, func(pipe redis.Pipeliner) error {
		for i, id := range serverIDs {
			cmds[i] = pipe.ZRange(ctx, metricsKey(id), -1, -1)
		}
		return nil
	})
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	for i, cmd := range cmds {
		members, err := cmd.Result()
		if err != nil || len(members) == 0 {
			continue
		}
		var m entity.ServerMetrics
		if err := json.Unmarshal([]byte(members[0]), &m); err == nil {
			result[serverIDs[i]] = m
		}
	}
	return result, nil
}

// Delete 删除指定服务器的全部资源采样。
func (c *metricsCache) Delete(ctx context.Context, serverID uint64) error {
	return c.client.Del(ctx, metricsKey(serverID)).Err()
}

// metricsKey 生成服务器资源采样的缓存键。
func metricsKey(serverID uint64) string {
	return serverMetricsPrefix + strconv.FormatUint(serverID, 10)
}
