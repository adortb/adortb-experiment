# adortb-experiment — 架构设计

---

## 1. 内部架构图

```
┌──────────────────────────────────────────────────────────────────┐
│                        HTTP Layer (8088)                         │
│                      internal/api/handler.go                     │
│   POST /v1/allocate  POST /v1/expose  POST /v1/convert           │
│   GET  /v1/experiments               GET  /v1/experiments/{id}/results │
└───────────┬─────────────┬────────────┬────────────┬─────────────┘
            │             │            │            │
            ▼             ▼            ▼            ▼
     ┌────────────┐ ┌──────────┐ ┌─────────┐ ┌──────────────┐
     │ allocator  │ │ exposure │ │  repo   │ │    stats     │
     │ (FNV-1a)  │ │  writer  │ │  CRUD   │ │ z/t-test     │
     └─────┬──────┘ └────┬─────┘ └────┬────┘ └──────────────┘
           │             │            │
           ▼             │            ▼
     ┌──────────┐        │     ┌────────────┐
     │  cache   │        │     │ PostgreSQL │
     │  redis   │        │     │ (lib/pq)   │
     └──────────┘        │     └────────────┘
                         │
              ┌──────────┴──────────┐
              │                     │
              ▼                     ▼
       ┌────────────┐        ┌────────────┐
       │ ClickHouse │        │   Kafka    │
       │  metrics   │        │  (异步模式) │
       └────────────┘        └────────────┘
```

### 各模块职责

| 模块                      | 职责                                     | 外部依赖           |
|--------------------------|----------------------------------------|----------------|
| `api/handler.go`         | HTTP 路由、请求绑定、响应序列化、OTel span 包装      | 无（调用内部包）       |
| `domain/types.go`        | 数据模型定义（Experiment / Layer / Variant）   | 无              |
| `repo/experiment.go`     | 实验 CRUD，状态机流转                          | PostgreSQL     |
| `repo/layer.go`          | 实验层 CRUD                               | PostgreSQL     |
| `cache/redis.go`         | 热配置读取，TTL 失效与主动淘汰                      | Redis          |
| `allocator/allocator.go` | FNV-1a 哈希分桶，变体选择，无 IO                  | 无              |
| `metrics/clickhouse.go`  | 批量写入曝光/转化事件                            | ClickHouse     |
| `stats/stats.go`         | 双样本 z 检验 / Welch t-test，纯计算             | 无（仅 math 标准库）  |
| `exposure/writer.go`     | 曝光写入，支持 DB / Kafka / 异步三种模式            | 依模式而定          |
| `client/`                | 供上游服务集成的 HTTP 客户端库                     | 无              |

---

## 2. 分流流程时序图

```
用户请求 (ADX/DSP)          Experiment Service          存储层
     │                           │                        │
     │  POST /v1/allocate        │                        │
     │  {userID, context}        │                        │
     │──────────────────────────►│                        │
     │                           │                        │
     │                           │  cache.GetRunning()    │
     │                           │───────────────────────►│ Redis
     │                           │◄───────────────────────│ (TTL 10s)
     │                           │  [miss] repo.List()    │
     │                           │───────────────────────►│ PostgreSQL
     │                           │◄───────────────────────│
     │                           │  cache.SetRunning()    │
     │                           │───────────────────────►│ Redis
     │                           │                        │
     │                      [对每个运行中实验]              │
     │                           │                        │
     │                           │  FNV1a(userID+expKey) %10000
     │                           │  < trafficRatio×100 ?  │
     │                           │  ──────────────────    │
     │                           │  YES: 按变体权重选桶     │
     │                           │  NO:  跳过此实验        │
     │                           │                        │
     │  {expKey, variantKey}     │                        │
     │◄──────────────────────────│                        │
     │                           │                        │
     │  POST /v1/expose          │                        │
     │  {userID, expKey, variant}│                        │
     │──────────────────────────►│                        │
     │                           │  exposure.Write()      │
     │                           │───────────────────────►│ ClickHouse
     │                           │  experiment_exposures  │ (批量异步)
     │                    200 OK │                        │
     │◄──────────────────────────│                        │
     │                           │                        │
     │  POST /v1/convert         │                        │
     │  {userID, expKey, metric} │                        │
     │──────────────────────────►│                        │
     │                           │  metrics.Write()       │
     │                           │───────────────────────►│ ClickHouse
     │                           │  experiment_conversions│ (批量异步)
     │                    200 OK │                        │
     │◄──────────────────────────│                        │
     │                           │                        │
     │  GET /v1/experiments      │                        │
     │    /{id}/results?metric=ctr                        │
     │──────────────────────────►│                        │
     │                           │  CH: 聚合曝光/转化数     │
     │                           │───────────────────────►│ ClickHouse
     │                           │◄───────────────────────│
     │                           │                        │
     │                           │  stats.ZTest(ctrl,exp) │
     │                           │  p-value, lift, CI     │
     │                           │  ──────────────────    │
     │  {variants, p-value,      │                        │
     │   lift, significant}      │                        │
     │◄──────────────────────────│                        │
```

### 分桶详细逻辑

```
输入: userID="u123", expKey="exp_ctr_v2", trafficRatio=0.5
      variants=[{key:"ctrl", weight:50}, {key:"exp", weight:50}]

step1: raw = FNV1a("u123:exp_ctr_v2")          // 64-bit hash
step2: bucket = raw % 10000                     // 0 ~ 9999
step3: if bucket >= 5000 → 不命中，返回 null

step4: 变体分桶（bucket 已在流量范围内）
       varBucket = bucket % sum(weights)        // % 100
       varBucket  0~49  → "ctrl"
       varBucket 50~99  → "exp"

输出: variantKey = "ctrl" 或 "exp"
```

---

## 3. 与其他模块交互图

```
                    ┌──────────────────────────┐
                    │   adortb-experiment      │
                    │   :8088                  │
                    └─────────────┬────────────┘
                                  │
          ┌───────────────────────┼───────────────────────┐
          │                       │                       │
          ▼ 上游调用               ▼ 下游写入              ▼ 消费查询
  ┌───────────────┐        ┌────────────────┐    ┌────────────────────┐
  │  ADX Core     │        │  ClickHouse    │    │  Admin Dashboard   │
  │  DSP 服务     │        │  experiment_   │    │                    │
  │               │        │  exposures     │    │ GET /v1/experiments│
  │ via           │        │  experiment_   │    │ /{id}/results      │
  │ internal/     │        │  conversions   │    │                    │
  │ client/       │        └────────────────┘    └────────────────────┘
  └───────────────┘
          │
          │ POST /v1/allocate
          │ POST /v1/expose
          │ POST /v1/convert
          ▼
  ┌───────────────────────────┐
  │   Experiment Service      │
  │                           │
  │  ┌────────┐  ┌─────────┐ │
  │  │ Redis  │  │Postgres │ │
  │  │(cache) │  │(metadata│ │
  │  └────────┘  └─────────┘ │
  └───────────────────────────┘


  数据流向（写路径）:
  ADX/DSP → /v1/expose  → exposure.Writer → ClickHouse.experiment_exposures
  ADX/DSP → /v1/convert → metrics.Writer  → ClickHouse.experiment_conversions

  数据流向（读路径）:
  Dashboard → /v1/experiments/{id}/results
            → ClickHouse 聚合
            → stats.ZTest / stats.WelchTTest
            → 返回 {lift, p_value, confidence_interval, is_significant}

  配置热路径:
  repo.List (PostgreSQL) → cache.Set (Redis, TTL 10s)
                         → allocator.Allocate (纯内存计算)
```

### 接口契约

#### `internal/client/` 对外暴露的核心接口

```go
// 查询用户分流结果（上游服务集成点）
type AllocateRequest struct {
    UserID  string            `json:"user_id"`
    Context map[string]string `json:"context,omitempty"`
}

type AllocateResponse struct {
    Allocations []Allocation `json:"allocations"`
}

type Allocation struct {
    ExpKey     string `json:"exp_key"`
    VariantKey string `json:"variant_key"`
}
```

#### ClickHouse 表结构概要

```sql
-- experiment_exposures (按 event_date 分区)
CREATE TABLE experiment_exposures (
    event_date   Date,
    exp_key      String,
    variant_key  String,
    user_id      String,
    created_at   DateTime
) ENGINE = MergeTree()
PARTITION BY event_date
ORDER BY (exp_key, variant_key, user_id);

-- experiment_conversions (按 event_date 分区)
CREATE TABLE experiment_conversions (
    event_date   Date,
    exp_key      String,
    variant_key  String,
    user_id      String,
    metric       String,
    value        Float64,
    created_at   DateTime
) ENGINE = MergeTree()
PARTITION BY event_date
ORDER BY (exp_key, variant_key, metric, user_id);
```

---

## 4. 可观测性架构

```
Experiment Service
       │
       │ OTel SDK (v1.41.0)
       ├── Traces ──► OTLP Exporter ──► Jaeger / Tempo
       └── Metrics ─► OTLP Exporter ──► Prometheus / Grafana

关键 Span:
  experiment.allocate   — 分流延迟（含缓存 hit/miss 标签）
  experiment.expose     — 曝光写入延迟
  experiment.convert    — 转化写入延迟
  experiment.results    — 结果查询延迟

关键 Metrics:
  experiment_allocate_duration_ms  (histogram, labels: cache_hit)
  experiment_traffic_hit_ratio     (gauge, labels: exp_key)
  experiment_exposure_write_total  (counter, labels: mode=db|kafka|async)
  experiment_ch_batch_size         (histogram)
```

---

## 5. 故障降级策略

| 故障场景         | 降级行为                                           |
|--------------|------------------------------------------------|
| Redis 不可用    | 跳过缓存，直接查询 PostgreSQL；分配请求不受影响                  |
| ClickHouse 不可用 | 曝光/转化事件写入异步队列，积压后重试；不影响分流主路径                 |
| PostgreSQL 不可用 | 返回最后一次缓存的实验配置（Redis 中）；超过 TTL 后降级为无实验流量     |
| Kafka 不可用    | `exposure/writer.go` 自动切换为 DB 模式写入            |
