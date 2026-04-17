package allocator

import (
	"encoding/binary"
	"encoding/json"
	"hash/fnv"

	"github.com/adortb/adortb-experiment/internal/domain"
)

// Allocator 负责用户分流，基于一致哈希保证用户稳定分组
type Allocator struct{}

// New 创建 Allocator
func New() *Allocator {
	return &Allocator{}
}

// Assign 将用户分配到实验变体
// 返回 ("", nil) 表示用户未命中该实验（流量之外或targeting不符合）
func (a *Allocator) Assign(userID string, exp *domain.Experiment, tags []string) (variant string, params json.RawMessage) {
	// 1. targeting 检查
	if exp.Targeting != nil && !matchTargeting(exp.Targeting, tags) {
		return "", nil
	}

	// 2. 流量分桶：hash(user_id + exp.Key) % 10000 < TrafficRatio * 100
	trafficHash := hashMod(userID+exp.Key, 10000)
	if trafficHash >= uint64(exp.TrafficRatio)*100 {
		return "", nil
	}

	// 3. variant 分桶：hash(user_id + exp.Key + "_variant") % totalWeight
	totalWeight := 0
	for _, v := range exp.Variants {
		totalWeight += v.Weight
	}
	if totalWeight == 0 {
		return "", nil
	}

	variantHash := hashMod(userID+exp.Key+"_variant", uint64(totalWeight))
	accumulated := uint64(0)
	for _, v := range exp.Variants {
		accumulated += uint64(v.Weight)
		if variantHash < accumulated {
			return v.Name, v.Params
		}
	}

	return "", nil
}

// hashMod 使用 FNV-1a 哈希并取模，保证稳定分布
func hashMod(key string, mod uint64) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(key))
	b := h.Sum(nil)
	v := binary.BigEndian.Uint64(b)
	return v % mod
}

// matchTargeting 检查用户标签是否满足定向条件
func matchTargeting(t *domain.Targeting, userTags []string) bool {
	if len(t.UserTags) == 0 {
		return true
	}
	tagSet := make(map[string]struct{}, len(userTags))
	for _, tag := range userTags {
		tagSet[tag] = struct{}{}
	}
	for _, required := range t.UserTags {
		if _, ok := tagSet[required]; !ok {
			return false
		}
	}
	return true
}
