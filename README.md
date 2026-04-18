# adortb-experiment

adortb 广告平台的 A/B 实验框架，提供正交流量分层、多变体分桶、统计显著性检验，以及与 ADX 全链路的曝光/转化归因能力。

---

## 整体架构

```
              ┌─────────────────────────────────────────┐
              │     Web SDK / iOS / Android / CTV       │
              └────────────────┬────────────────────────┘
                               ↓
                       ┌───────────────┐
                       │   ADX Core    │◀──外部 DSP─┐
                       └───────┬───────┘            │
                   ┌───────────┼───────────┐        │
                   ↓           ↓           ↓        │
              ┌────────┐ ┌────────┐ ┌────────┐     │
              │  DSP   │ │  MMP   │ │  SSAI  │─────┘
              └───┬────┘ └───┬────┘ └────────┘
                  ↓          ↓
              ┌───────────────────────────┐
              │  Event Pipeline (Kafka)   │
              └───────┬───────────────────┘
        ┌─────────────┼─────────────┐
        ↓             ↓             ↓
  ┌─────────┐   ┌──────────┐   ┌──────────┐
  │ Billing │   │   DMP    │   │   CDP    │
  └─────────┘   └──────────┘   └──────────┘

  ┌─────────────────────────────────────────┐
  │  ★ Experiment  (横切所有服务的 A/B 层)  │
  └─────────────────────────────────────────┘
```

> **★ Experiment 不在主请求链路中**，而是以横切关注点的形式存在于所有层之上。
> ADX Core、DSP、MMP、Billing、DMP、CDP 等服务均可通过 `client` 库查询分流结果，
> 在不改变各服务主体逻辑的前提下，为任意请求打上实验变体标签，
> 再将曝光/转化事件汇聚至 ClickHouse 进行统计分析。

---

## 快速开始

### 依赖

| 组件        | 版本      | 用途             |
|------------|---------|----------------|
| Go         | 1.25.3  | 运行时            |
| PostgreSQL | 14+     | 实验元数据持久化       |
| ClickHouse | 23+     | 曝光/转化事件列存      |
| Redis      | 7+      | 热配置缓存          |

### 环境变量

| 变量           | 默认值                                                       | 说明              |
|--------------|-----------------------------------------------------------|-----------------|
| `PG_DSN`     | `postgres://adortb:adortb_dev@localhost:5432/adortb?sslmode=disable` | PostgreSQL 连接串  |
| `REDIS_ADDR` | `localhost:6379`                                          | Redis 地址        |
| `CH_DSN`     | `clickhouse://localhost:9000/default`                     | ClickHouse 连接串  |
| `PORT`       | `8088`                                                    | HTTP 监听端口       |

### 启动

```bash
# 执行数据库迁移
psql $PG_DSN -f migrations/001_experiment.up.sql
clickhouse-client --query "$(cat migrations/002_clickhouse.up.sql)"

# 启动服务
go run ./cmd/experiment/
```

---

## API 一览

| 方法     | 路径                                       | 说明                    |
|--------|------------------------------------------|-----------------------|
| `POST` | `/v1/allocate`                           | 用户分流，返回实验变体           |
| `POST` | `/v1/expose`                             | 上报曝光事件                |
| `POST` | `/v1/convert`                            | 上报转化事件                |
| `GET`  | `/v1/experiments`                        | 列出所有实验                |
| `POST` | `/v1/experiments`                        | 创建实验                  |
| `PUT`  | `/v1/experiments/{id}/status`            | 更新实验状态                |
| `GET`  | `/v1/experiments/{id}/results?metric=ctr` | 查看实验结果（含显著性分析）        |
| `GET`  | `/health`                                | 健康检查                  |

---

## 核心机制

### 流量分层（正交）

实验挂载于 `experiment_layers` 层。同一 Layer 内的实验流量互斥，不同 Layer 正交，
保证多实验并行时流量不重叠。

### FNV-1a 哈希分桶

```
bucket = FNV1a(userID + ":" + expKey) % 10000
命中条件: bucket < trafficRatio × 100
```

变体桶位按权重顺序累加划分，支持 A/B/n 多变体。

### 状态机

```
draft → running → paused
                ↘ archived
```

### 缓存策略

| 场景         | TTL  |
|------------|------|
| 运行中实验列表    | 10 s |
| 单个实验详情     | 60 s |

### 统计检验

| 指标类型         | 方法           |
|--------------|--------------|
| 比例指标（CTR 等）  | 双样本 z 检验     |
| 连续指标（收入 等）   | Welch t 检验   |

### 曝光写入模式

| 模式   | 说明                    |
|------|-----------------------|
| DB   | 直接写入 PostgreSQL（低延迟调试）|
| Kafka| 发送至 Kafka Topic（生产推荐）  |
| 异步   | 内存队列 + goroutine 批量刷写  |

---

## 目录结构

```
adortb-experiment/
├── cmd/experiment/main.go          # 程序入口，依赖注入
├── internal/
│   ├── api/handler.go              # HTTP 路由与请求绑定
│   ├── domain/types.go             # 数据模型（Experiment/Layer/Variant）
│   ├── repo/experiment.go          # 实验 CRUD（PostgreSQL）
│   ├── repo/layer.go               # 实验层 CRUD（PostgreSQL）
│   ├── cache/redis.go              # 热配置缓存（go-redis v9）
│   ├── allocator/allocator.go      # 分流逻辑（FNV-1a 哈希）
│   ├── metrics/clickhouse.go       # ClickHouse 指标写入
│   ├── stats/stats.go              # 统计检验（z/t-test）
│   ├── exposure/writer.go          # 曝光事件写入器（多模式）
│   └── client/                     # 供上游服务集成的 HTTP 客户端库
└── migrations/
    ├── 001_experiment.up.sql       # PostgreSQL 表结构
    └── 002_clickhouse.up.sql       # ClickHouse 表结构（按 event_date 分区）
```

---

## 数据库

### PostgreSQL

| 表                     | 说明         |
|-----------------------|------------|
| `experiment_layers`   | 流量分层配置     |
| `experiments`         | 实验元数据与变体配置 |
| `experiment_results`  | 汇总结果快照     |

### ClickHouse

| 表                        | 说明                  |
|--------------------------|---------------------|
| `experiment_exposures`   | 曝光事件（按 event_date 分区）|
| `experiment_conversions` | 转化事件（按 event_date 分区）|

---

## 可观测性

通过 OpenTelemetry (otel v1.41.0) 输出 Trace 与 Metrics，
与 adortb 平台统一的可观测性基础设施对接。

---

## 与其他服务的关系

| 方向  | 服务                | 说明                        |
|-----|-------------------|---------------------------|
| 上游  | ADX / DSP         | 通过 `client` 库查询分流变体        |
| 下游  | ClickHouse        | 接收曝光/转化事件写入                |
| 消费方 | Admin Dashboard   | 通过 Results API 查看实验结果与显著性  |

---

## 技术栈

| 组件             | 版本          |
|----------------|-------------|
| Go             | 1.25.3      |
| lib/pq         | PostgreSQL 驱动 |
| clickhouse-go  | v2.45.0     |
| go-redis       | v9.18.0     |
| OpenTelemetry  | v1.41.0     |
