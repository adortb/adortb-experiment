package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/adortb/adortb-experiment/internal/domain"
)

// LayerRepo 实验层存储
type LayerRepo struct {
	db *sql.DB
}

// NewLayerRepo 创建 LayerRepo
func NewLayerRepo(db *sql.DB) *LayerRepo {
	return &LayerRepo{db: db}
}

// Create 创建新的实验层
func (r *LayerRepo) Create(ctx context.Context, layer *domain.Layer) error {
	const q = `
		INSERT INTO experiment_layers (name, description)
		VALUES ($1, $2)
		RETURNING id, created_at`
	return r.db.QueryRowContext(ctx, q, layer.Name, layer.Description).
		Scan(&layer.ID, &layer.CreatedAt)
}

// GetByID 按 ID 查询
func (r *LayerRepo) GetByID(ctx context.Context, id int64) (*domain.Layer, error) {
	const q = `SELECT id, name, description, created_at FROM experiment_layers WHERE id = $1`
	var l domain.Layer
	err := r.db.QueryRowContext(ctx, q, id).Scan(&l.ID, &l.Name, &l.Description, &l.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("layer %d not found", id)
	}
	return &l, err
}

// List 列出所有实验层
func (r *LayerRepo) List(ctx context.Context) ([]*domain.Layer, error) {
	const q = `SELECT id, name, description, created_at FROM experiment_layers ORDER BY id`
	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var layers []*domain.Layer
	for rows.Next() {
		var l domain.Layer
		if err := rows.Scan(&l.ID, &l.Name, &l.Description, &l.CreatedAt); err != nil {
			return nil, err
		}
		layers = append(layers, &l)
	}
	return layers, rows.Err()
}

// Update 更新实验层
func (r *LayerRepo) Update(ctx context.Context, layer *domain.Layer) error {
	const q = `UPDATE experiment_layers SET name=$1, description=$2 WHERE id=$3`
	res, err := r.db.ExecContext(ctx, q, layer.Name, layer.Description, layer.ID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("layer %d not found", layer.ID)
	}
	return nil
}
