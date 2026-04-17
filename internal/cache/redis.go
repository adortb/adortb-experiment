package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/adortb/adortb-experiment/internal/domain"
)

const (
	runningExperimentsKey = "exp:running"
	runningExperimentsTTL = 10 * time.Second
	experimentKeyPrefix   = "exp:id:"
	experimentTTL         = 60 * time.Second
)

// RedisCache 实验热配置缓存
type RedisCache struct {
	rdb *redis.Client
}

// NewRedisCache 创建 RedisCache
func NewRedisCache(rdb *redis.Client) *RedisCache {
	return &RedisCache{rdb: rdb}
}

// GetRunningExperiments 从缓存获取所有运行中实验，未命中返回 nil
func (c *RedisCache) GetRunningExperiments(ctx context.Context) ([]*domain.Experiment, error) {
	data, err := c.rdb.Get(ctx, runningExperimentsKey).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("redis get running: %w", err)
	}
	var exps []*domain.Experiment
	if err := json.Unmarshal(data, &exps); err != nil {
		return nil, fmt.Errorf("unmarshal running experiments: %w", err)
	}
	return exps, nil
}

// SetRunningExperiments 缓存所有运行中实验
func (c *RedisCache) SetRunningExperiments(ctx context.Context, exps []*domain.Experiment) error {
	data, err := json.Marshal(exps)
	if err != nil {
		return fmt.Errorf("marshal running experiments: %w", err)
	}
	return c.rdb.Set(ctx, runningExperimentsKey, data, runningExperimentsTTL).Err()
}

// InvalidateRunning 使运行中实验缓存失效
func (c *RedisCache) InvalidateRunning(ctx context.Context) error {
	return c.rdb.Del(ctx, runningExperimentsKey).Err()
}

// GetExperiment 从缓存获取单个实验，未命中返回 nil
func (c *RedisCache) GetExperiment(ctx context.Context, id int64) (*domain.Experiment, error) {
	key := fmt.Sprintf("%s%d", experimentKeyPrefix, id)
	data, err := c.rdb.Get(ctx, key).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("redis get experiment %d: %w", id, err)
	}
	var exp domain.Experiment
	if err := json.Unmarshal(data, &exp); err != nil {
		return nil, fmt.Errorf("unmarshal experiment %d: %w", id, err)
	}
	return &exp, nil
}

// SetExperiment 缓存单个实验
func (c *RedisCache) SetExperiment(ctx context.Context, exp *domain.Experiment) error {
	key := fmt.Sprintf("%s%d", experimentKeyPrefix, exp.ID)
	data, err := json.Marshal(exp)
	if err != nil {
		return fmt.Errorf("marshal experiment %d: %w", exp.ID, err)
	}
	return c.rdb.Set(ctx, key, data, experimentTTL).Err()
}

// InvalidateExperiment 使单个实验缓存失效
func (c *RedisCache) InvalidateExperiment(ctx context.Context, id int64) error {
	key := fmt.Sprintf("%s%d", experimentKeyPrefix, id)
	return c.rdb.Del(ctx, key).Err()
}
