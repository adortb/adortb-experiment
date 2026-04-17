package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/adortb/adortb-experiment/internal/domain"
)

// ExperimentRepo 实验存储
type ExperimentRepo struct {
	db *sql.DB
}

// NewExperimentRepo 创建 ExperimentRepo
func NewExperimentRepo(db *sql.DB) *ExperimentRepo {
	return &ExperimentRepo{db: db}
}

// Create 创建实验
func (r *ExperimentRepo) Create(ctx context.Context, exp *domain.Experiment) error {
	variantsJSON, err := json.Marshal(exp.Variants)
	if err != nil {
		return err
	}

	var targetingJSON []byte
	if exp.Targeting != nil {
		targetingJSON, err = json.Marshal(exp.Targeting)
		if err != nil {
			return err
		}
	}

	const q = `
		INSERT INTO experiments (key, name, layer_id, status, traffic_ratio, variants, targeting, start_at, end_at, owner)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, created_at, updated_at`
	return r.db.QueryRowContext(ctx, q,
		exp.Key, exp.Name, exp.LayerID, exp.Status, exp.TrafficRatio,
		variantsJSON, targetingJSON, exp.StartAt, exp.EndAt, exp.Owner,
	).Scan(&exp.ID, &exp.CreatedAt, &exp.UpdatedAt)
}

// GetByID 按 ID 查询
func (r *ExperimentRepo) GetByID(ctx context.Context, id int64) (*domain.Experiment, error) {
	const q = `
		SELECT id, key, name, layer_id, status, traffic_ratio, variants, targeting,
		       start_at, end_at, owner, created_at, updated_at
		FROM experiments WHERE id = $1`
	row := r.db.QueryRowContext(ctx, q, id)
	return scanExperiment(row)
}

// GetByKey 按 key 查询
func (r *ExperimentRepo) GetByKey(ctx context.Context, key string) (*domain.Experiment, error) {
	const q = `
		SELECT id, key, name, layer_id, status, traffic_ratio, variants, targeting,
		       start_at, end_at, owner, created_at, updated_at
		FROM experiments WHERE key = $1`
	row := r.db.QueryRowContext(ctx, q, key)
	return scanExperiment(row)
}

// ListRunning 列出所有运行中的实验
func (r *ExperimentRepo) ListRunning(ctx context.Context) ([]*domain.Experiment, error) {
	const q = `
		SELECT id, key, name, layer_id, status, traffic_ratio, variants, targeting,
		       start_at, end_at, owner, created_at, updated_at
		FROM experiments WHERE status = 'running'
		ORDER BY layer_id, id`
	return r.queryList(ctx, q)
}

// ListByKeys 按 key 列表批量查询运行中实验
func (r *ExperimentRepo) ListByKeys(ctx context.Context, keys []string) ([]*domain.Experiment, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	// 构建参数占位符
	placeholders := make([]byte, 0, len(keys)*4)
	args := make([]any, 0, len(keys)+1)
	args = append(args, "running")
	for i, k := range keys {
		if i > 0 {
			placeholders = append(placeholders, ',')
		}
		placeholders = append(placeholders, []byte(fmt.Sprintf("$%d", i+2))...)
		args = append(args, k)
	}
	q := fmt.Sprintf(`
		SELECT id, key, name, layer_id, status, traffic_ratio, variants, targeting,
		       start_at, end_at, owner, created_at, updated_at
		FROM experiments WHERE status = $1 AND key IN (%s)`, string(placeholders))
	return r.queryList(ctx, q, args...)
}

// UpdateStatus 更新实验状态
func (r *ExperimentRepo) UpdateStatus(ctx context.Context, id int64, status domain.ExperimentStatus) error {
	const q = `UPDATE experiments SET status=$1, updated_at=$2 WHERE id=$3`
	res, err := r.db.ExecContext(ctx, q, status, time.Now(), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("experiment %d not found", id)
	}
	return nil
}

// Update 更新实验（完整更新）
func (r *ExperimentRepo) Update(ctx context.Context, exp *domain.Experiment) error {
	variantsJSON, err := json.Marshal(exp.Variants)
	if err != nil {
		return err
	}
	var targetingJSON []byte
	if exp.Targeting != nil {
		targetingJSON, err = json.Marshal(exp.Targeting)
		if err != nil {
			return err
		}
	}
	const q = `
		UPDATE experiments SET
			name=$1, layer_id=$2, traffic_ratio=$3, variants=$4, targeting=$5,
			start_at=$6, end_at=$7, owner=$8, updated_at=$9
		WHERE id=$10`
	res, err := r.db.ExecContext(ctx, q,
		exp.Name, exp.LayerID, exp.TrafficRatio, variantsJSON, targetingJSON,
		exp.StartAt, exp.EndAt, exp.Owner, time.Now(), exp.ID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("experiment %d not found", exp.ID)
	}
	return nil
}

// SaveResult 保存实验结果快照
func (r *ExperimentRepo) SaveResult(ctx context.Context, res *domain.ExperimentResult) error {
	ciJSON, err := json.Marshal(res.ConfidenceInterval)
	if err != nil {
		return err
	}
	const q = `
		INSERT INTO experiment_results (experiment_id, variant_name, metric, value, sample_size, confidence_interval, p_value)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, computed_at`
	return r.db.QueryRowContext(ctx, q,
		res.ExperimentID, res.VariantName, res.Metric,
		res.Value, res.SampleSize, ciJSON, res.PValue,
	).Scan(&res.ID, &res.ComputedAt)
}

// GetResults 查询实验结果
func (r *ExperimentRepo) GetResults(ctx context.Context, expID int64, metric string) ([]*domain.ExperimentResult, error) {
	const q = `
		SELECT id, experiment_id, variant_name, metric, value, sample_size, confidence_interval, p_value, computed_at
		FROM experiment_results
		WHERE experiment_id=$1 AND metric=$2
		ORDER BY computed_at DESC`
	rows, err := r.db.QueryContext(ctx, q, expID, metric)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []*domain.ExperimentResult
	for rows.Next() {
		var res domain.ExperimentResult
		if err := rows.Scan(&res.ID, &res.ExperimentID, &res.VariantName, &res.Metric,
			&res.Value, &res.SampleSize, &res.ConfidenceInterval, &res.PValue, &res.ComputedAt); err != nil {
			return nil, err
		}
		results = append(results, &res)
	}
	return results, rows.Err()
}

func (r *ExperimentRepo) queryList(ctx context.Context, q string, args ...any) ([]*domain.Experiment, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var exps []*domain.Experiment
	for rows.Next() {
		exp, err := scanExperimentRow(rows)
		if err != nil {
			return nil, err
		}
		exps = append(exps, exp)
	}
	return exps, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanExperiment(row *sql.Row) (*domain.Experiment, error) {
	var exp domain.Experiment
	var variantsJSON []byte
	var targetingJSON []byte
	err := row.Scan(&exp.ID, &exp.Key, &exp.Name, &exp.LayerID, &exp.Status,
		&exp.TrafficRatio, &variantsJSON, &targetingJSON,
		&exp.StartAt, &exp.EndAt, &exp.Owner, &exp.CreatedAt, &exp.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("experiment not found")
	}
	if err != nil {
		return nil, err
	}
	return unmarshalExp(&exp, variantsJSON, targetingJSON)
}

func scanExperimentRow(rows *sql.Rows) (*domain.Experiment, error) {
	var exp domain.Experiment
	var variantsJSON []byte
	var targetingJSON []byte
	err := rows.Scan(&exp.ID, &exp.Key, &exp.Name, &exp.LayerID, &exp.Status,
		&exp.TrafficRatio, &variantsJSON, &targetingJSON,
		&exp.StartAt, &exp.EndAt, &exp.Owner, &exp.CreatedAt, &exp.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return unmarshalExp(&exp, variantsJSON, targetingJSON)
}

func unmarshalExp(exp *domain.Experiment, variantsJSON, targetingJSON []byte) (*domain.Experiment, error) {
	if err := json.Unmarshal(variantsJSON, &exp.Variants); err != nil {
		return nil, err
	}
	if len(targetingJSON) > 0 {
		var t domain.Targeting
		if err := json.Unmarshal(targetingJSON, &t); err != nil {
			return nil, err
		}
		exp.Targeting = &t
	}
	return exp, nil
}
