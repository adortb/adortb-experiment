# CLAUDE.md — adortb-experiment

本文件为 Claude Code 提供项目上下文，帮助 AI 在修改代码前快速理解项目约定。

---

## 项目定位

adortb 广告平台的 A/B 实验框架，以横切关注点形式挂载于 ADX、DSP、MMP 等各服务之上，
提供正交流量分层、FNV-1a 哈希分桶、曝光/转化归因和统计显著性检验。

---

## 技术栈

| 组件            | 版本       | 说明                     |
|---------------|----------|------------------------|
| Go            | 1.25.3   | 参考 `go.mod`，严格遵守该版本语法  |
| PostgreSQL    | lib/pq   | 实验元数据（layers/experiments）|
| ClickHouse    | v2.45.0  | 曝光/转化事件列存               |
| Redis         | go-redis v9.18.0 | 热配置缓存（TTL: 运行中 10s / 单实验 60s）|
| OpenTelemetry | v1.41.0  | 统一可观测性（Trace + Metrics）  |

---

## 目录约定

```
internal/
├── api/        # HTTP 入口，只做请求绑定与响应序列化，禁止含业务逻辑
├── domain/     # 纯数据模型（types.go），无外部依赖
├── repo/       # PostgreSQL CRUD，接口定义在此，实现与接口同包
├── cache/      # Redis 操作，封装 TTL 策略
├── allocator/  # 分流核心，FNV-1a 哈希，禁止引入 IO
├── metrics/    # ClickHouse 写入，批量刷写
├── stats/      # 纯计算：z-test / Welch t-test，无 IO，易于单测
├── exposure/   # 曝光写入器，三种模式（DB/Kafka/异步）通过接口切换
└── client/     # 供上游服务集成的 HTTP 客户端库
```

**单文件行数上限：800 行**；典型目标：200-400 行。

---

## 核心业务规则（修改前必读）

### 分流算法
```
bucket = FNV1a(userID + ":" + expKey) % 10000
命中条件: bucket < trafficRatio × 100
变体划分: 按 variant.Weight 顺序累加桶位
```
- `allocator/allocator.go` 是无状态纯函数，**不得**引入任何 IO 或全局锁。
- 改动哈希逻辑会导致线上分桶漂移，需要出完整的迁移方案后才能修改。

### 实验状态机
```
draft → running → paused
                ↘ archived
```
- 状态流转逻辑集中在 `repo/experiment.go`，handler 层只传状态字符串。
- `archived` 为终态，不可回退。

### 缓存失效
- 运行中实验列表：10s TTL（`cache/redis.go` 常量 `ttlRunning`）
- 单实验详情：60s TTL（常量 `ttlSingle`）
- 写操作（创建/状态变更）必须主动 `Del` 对应 key，**不得**依赖 TTL 过期做一致性保证。

### 统计检验
- `stats/stats.go` 纯函数，无 IO。
- 比例指标（CTR）：双样本 z 检验；连续指标（收入）：Welch t-test。
- 禁止在此包内引入外部依赖，只允许 `math` 标准库。

---

## 编码要求

### 并发安全
- `allocator`、`cache` 均可能被高并发调用（广告请求峰值 QPS > 10k）。
- 避免全局大锁；缓存层读多写少，读操作不得持有写锁。
- ClickHouse 写入使用批量刷写（batch），禁止每条事件单独写入。

### 错误处理
- 每个函数调用的 `error` 必须显式处理，禁止 `_` 丢弃。
- `api/handler.go` 统一返回结构化错误（含 `code`、`message` 字段），不向外暴露内部堆栈。
- 分流失败（Redis 不可用等）应降级到直接查 PostgreSQL，**不得**直接返回 5xx 影响广告请求。

### 不可变原则
- `domain/types.go` 中的结构体通过返回新副本来表达变更，禁止就地修改传入参数。

### 可观测性
- 所有 HTTP handler 必须在 OpenTelemetry span 内执行；span name 格式：`experiment.<operation>`。
- ClickHouse 写入延迟、分流命中率需上报 OTel Metrics。

---

## 测试要求

- 覆盖率目标：**80%+**。
- `allocator`、`stats` 是纯函数，必须达到 **100%** 分支覆盖。
- 表驱动测试（table-driven）为标准写法。
- `repo` 层测试使用 `testcontainers-go` 拉起真实 PostgreSQL，禁止 mock DB。
- `cache` 层测试使用 `miniredis`。

运行测试：
```bash
go test ./... -race -count=1
```

---

## 数据库迁移规范

- 迁移文件命名：`NNN_<desc>.up.sql` / `NNN_<desc>.down.sql`，序号三位补零。
- PostgreSQL 迁移：`migrations/001_experiment.up.sql`（`experiment_layers`、`experiments`、`experiment_results`）。
- ClickHouse 迁移：`migrations/002_clickhouse.up.sql`（`experiment_exposures`、`experiment_conversions`，按 `event_date` 分区）。
- **禁止**在迁移文件中做数据修补（DML），迁移只含 DDL。

---

## 环境变量

| 变量           | 说明              |
|--------------|-----------------|
| `PG_DSN`     | PostgreSQL 连接串  |
| `REDIS_ADDR` | Redis 地址        |
| `CH_DSN`     | ClickHouse 连接串  |
| `PORT`       | HTTP 端口（默认 8088）|

---

## 与平台其他服务的关系

| 方向  | 服务              | 说明                              |
|-----|-----------------|----------------------------------|
| 上游  | ADX / DSP       | 通过 `internal/client/` 库查询分流变体    |
| 下游  | ClickHouse      | `metrics/clickhouse.go` 批量写入曝光转化  |
| 消费方 | Admin Dashboard | 调用 `/v1/experiments/{id}/results`  |

---

## 禁止事项

- 禁止在 `allocator` 包内引入 IO（Redis、DB、HTTP）。
- 禁止在 `stats` 包内引入非标准库依赖。
- 禁止直接在 `api/handler.go` 里写 SQL 或 Redis 命令。
- 禁止绕过状态机强制修改实验状态（直接 UPDATE status 字段）。
- 禁止在 ClickHouse 写入时使用单行 INSERT（必须批量）。
