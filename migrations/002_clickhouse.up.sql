-- ClickHouse: 曝光明细表
CREATE TABLE IF NOT EXISTS experiment_exposures (
    user_id       String,
    experiment_id Int64,
    variant_id    Int64,
    timestamp     DateTime,
    event_date    Date MATERIALIZED toDate(timestamp),
    context       Map(String, String)
) ENGINE = MergeTree()
PARTITION BY event_date
ORDER BY (experiment_id, user_id, timestamp);

-- ClickHouse: 转化/指标明细表
CREATE TABLE IF NOT EXISTS experiment_conversions (
    user_id       String,
    experiment_id Int64,
    variant_id    Int64,
    metric_name   String,
    value         Float64,
    timestamp     DateTime,
    event_date    Date MATERIALIZED toDate(timestamp)
) ENGINE = MergeTree()
PARTITION BY event_date
ORDER BY (experiment_id, metric_name, timestamp);
