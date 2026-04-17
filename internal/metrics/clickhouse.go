package metrics

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// ExposureRow 曝光记录
type ExposureRow struct {
	UserID       string
	ExperimentID int64
	VariantID    int64
	Timestamp    time.Time
	Context      map[string]string
}

// ConversionRow 转化记录
type ConversionRow struct {
	UserID       string
	ExperimentID int64
	VariantID    int64
	MetricName   string
	Value        float64
	Timestamp    time.Time
}

// VariantStats 变体聚合统计
type VariantStats struct {
	VariantID   int64
	Exposures   int64
	Conversions int64
	TotalValue  float64
	AvgValue    float64
}

// ClickHouseRepo ClickHouse 指标存储
type ClickHouseRepo struct {
	db *sql.DB
}

// NewClickHouseRepo 创建 ClickHouseRepo
func NewClickHouseRepo(db *sql.DB) *ClickHouseRepo {
	return &ClickHouseRepo{db: db}
}

// InsertExposure 写入单条曝光
func (r *ClickHouseRepo) InsertExposure(ctx context.Context, row ExposureRow) error {
	const q = `INSERT INTO experiment_exposures (user_id, experiment_id, variant_id, timestamp, context) VALUES (?, ?, ?, ?, ?)`
	_, err := r.db.ExecContext(ctx, q, row.UserID, row.ExperimentID, row.VariantID, row.Timestamp, row.Context)
	if err != nil {
		return fmt.Errorf("insert exposure: %w", err)
	}
	return nil
}

// InsertExposureBatch 批量写入曝光（高吞吐路径）
func (r *ClickHouseRepo) InsertExposureBatch(ctx context.Context, rows []ExposureRow) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO experiment_exposures (user_id, experiment_id, variant_id, timestamp, context) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("prepare insert exposure: %w", err)
	}
	defer stmt.Close()

	for _, row := range rows {
		if _, err := stmt.ExecContext(ctx, row.UserID, row.ExperimentID, row.VariantID, row.Timestamp, row.Context); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec insert exposure: %w", err)
		}
	}
	return tx.Commit()
}

// InsertConversion 写入转化
func (r *ClickHouseRepo) InsertConversion(ctx context.Context, row ConversionRow) error {
	const q = `INSERT INTO experiment_conversions (user_id, experiment_id, variant_id, metric_name, value, timestamp) VALUES (?, ?, ?, ?, ?, ?)`
	_, err := r.db.ExecContext(ctx, q, row.UserID, row.ExperimentID, row.VariantID, row.MetricName, row.Value, row.Timestamp)
	if err != nil {
		return fmt.Errorf("insert conversion: %w", err)
	}
	return nil
}

// InsertConversionBatch 批量写入转化
func (r *ClickHouseRepo) InsertConversionBatch(ctx context.Context, rows []ConversionRow) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO experiment_conversions (user_id, experiment_id, variant_id, metric_name, value, timestamp) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("prepare insert conversion: %w", err)
	}
	defer stmt.Close()

	for _, row := range rows {
		if _, err := stmt.ExecContext(ctx, row.UserID, row.ExperimentID, row.VariantID, row.MetricName, row.Value, row.Timestamp); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec insert conversion: %w", err)
		}
	}
	return tx.Commit()
}

// QueryVariantStats 按实验+指标聚合变体统计
func (r *ClickHouseRepo) QueryVariantStats(ctx context.Context, experimentID int64, metricName string) ([]VariantStats, error) {
	const q = `
		SELECT
			e.variant_id,
			count()               AS exposures,
			countIf(c.value > 0)  AS conversions,
			sum(c.value)          AS total_value,
			avg(c.value)          AS avg_value
		FROM experiment_exposures e
		LEFT JOIN experiment_conversions c
			ON e.user_id = c.user_id
			AND e.experiment_id = c.experiment_id
			AND e.variant_id = c.variant_id
			AND c.metric_name = ?
		WHERE e.experiment_id = ?
		GROUP BY e.variant_id
	`
	rows, err := r.db.QueryContext(ctx, q, metricName, experimentID)
	if err != nil {
		return nil, fmt.Errorf("query variant stats: %w", err)
	}
	defer rows.Close()

	var stats []VariantStats
	for rows.Next() {
		var s VariantStats
		if err := rows.Scan(&s.VariantID, &s.Exposures, &s.Conversions, &s.TotalValue, &s.AvgValue); err != nil {
			return nil, fmt.Errorf("scan variant stats: %w", err)
		}
		stats = append(stats, s)
	}
	return stats, rows.Err()
}
