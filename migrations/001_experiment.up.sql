-- 实验层：正交流量域
CREATE TABLE IF NOT EXISTS experiment_layers (
    id          BIGSERIAL PRIMARY KEY,
    name        VARCHAR(128) UNIQUE NOT NULL,
    description TEXT,
    created_at  TIMESTAMPTZ DEFAULT NOW()
);

-- 实验主表
CREATE TABLE IF NOT EXISTS experiments (
    id            BIGSERIAL PRIMARY KEY,
    key           VARCHAR(128) UNIQUE NOT NULL,
    name          VARCHAR(128) NOT NULL,
    layer_id      BIGINT REFERENCES experiment_layers(id) ON DELETE RESTRICT,
    status        VARCHAR(20) NOT NULL DEFAULT 'draft',
    traffic_ratio SMALLINT NOT NULL DEFAULT 100 CHECK (traffic_ratio BETWEEN 0 AND 100),
    variants      JSONB NOT NULL DEFAULT '[]',
    targeting     JSONB,
    start_at      TIMESTAMPTZ,
    end_at        TIMESTAMPTZ,
    owner         VARCHAR(128) NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ DEFAULT NOW(),
    updated_at    TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_experiments_status    ON experiments(status);
CREATE INDEX IF NOT EXISTS idx_experiments_layer_id  ON experiments(layer_id);

-- 实验结果快照（统计分析结果持久化）
CREATE TABLE IF NOT EXISTS experiment_results (
    id                  BIGSERIAL PRIMARY KEY,
    experiment_id       BIGINT REFERENCES experiments(id) ON DELETE CASCADE,
    variant_name        VARCHAR(64) NOT NULL,
    metric              VARCHAR(64) NOT NULL,
    value               DOUBLE PRECISION NOT NULL DEFAULT 0,
    sample_size         BIGINT NOT NULL DEFAULT 0,
    confidence_interval JSONB,
    p_value             DOUBLE PRECISION,
    computed_at         TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_exp_results_exp_metric ON experiment_results(experiment_id, metric);
