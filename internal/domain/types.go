package domain

import (
	"encoding/json"
	"time"
)

// SlotStatus 实验状态
type ExperimentStatus string

const (
	StatusDraft    ExperimentStatus = "draft"
	StatusRunning  ExperimentStatus = "running"
	StatusPaused   ExperimentStatus = "paused"
	StatusArchived ExperimentStatus = "archived"
)

// Layer 实验层（正交实验空间）
type Layer struct {
	ID          int64     `json:"id" db:"id"`
	Name        string    `json:"name" db:"name"`
	Description string    `json:"description" db:"description"`
	CreatedAt   time.Time `json:"created_at" db:"created_at"`
}

// Variant 实验变体
type Variant struct {
	Name   string          `json:"name"`
	Weight int             `json:"weight"` // 权重，所有variant之和为100
	Params json.RawMessage `json:"params"` // JSON参数
}

// Targeting 定向条件
type Targeting struct {
	Geo      []string `json:"geo,omitempty"`
	Device   []string `json:"device,omitempty"`
	UserTags []string `json:"user_tags,omitempty"`
}

// Experiment 实验定义
type Experiment struct {
	ID           int64            `json:"id" db:"id"`
	Key          string           `json:"key" db:"key"`
	Name         string           `json:"name" db:"name"`
	LayerID      int64            `json:"layer_id" db:"layer_id"`
	Status       ExperimentStatus `json:"status" db:"status"`
	TrafficRatio int              `json:"traffic_ratio" db:"traffic_ratio"` // 0-100
	Variants     []Variant        `json:"variants" db:"variants"`
	Targeting    *Targeting       `json:"targeting,omitempty" db:"targeting"`
	StartAt      *time.Time       `json:"start_at,omitempty" db:"start_at"`
	EndAt        *time.Time       `json:"end_at,omitempty" db:"end_at"`
	Owner        string           `json:"owner" db:"owner"`
	CreatedAt    time.Time        `json:"created_at" db:"created_at"`
	UpdatedAt    time.Time        `json:"updated_at" db:"updated_at"`
}

// Assignment 分配结果
type Assignment struct {
	ExperimentKey string          `json:"experiment_key"`
	Variant       string          `json:"variant"`
	Params        json.RawMessage `json:"params"`
}

// Exposure 曝光记录
type Exposure struct {
	ExperimentID int64     `json:"experiment_id" db:"experiment_id"`
	VariantName  string    `json:"variant_name" db:"variant_name"`
	UserID       string    `json:"user_id" db:"user_id"`
	ExposedAt    time.Time `json:"exposed_at" db:"exposed_at"`
}

// ExperimentResult 实验结果快照
type ExperimentResult struct {
	ID                 int64           `json:"id" db:"id"`
	ExperimentID       int64           `json:"experiment_id" db:"experiment_id"`
	VariantName        string          `json:"variant_name" db:"variant_name"`
	Metric             string          `json:"metric" db:"metric"`
	Value              float64         `json:"value" db:"value"`
	SampleSize         int64           `json:"sample_size" db:"sample_size"`
	ConfidenceInterval json.RawMessage `json:"confidence_interval" db:"confidence_interval"`
	PValue             float64         `json:"p_value" db:"p_value"`
	ComputedAt         time.Time       `json:"computed_at" db:"computed_at"`
}

// ConfidenceInterval 置信区间
type ConfidenceInterval struct {
	Lower float64 `json:"lower"`
	Upper float64 `json:"upper"`
}

// StatusTransitions 合法的状态转换
var StatusTransitions = map[ExperimentStatus][]ExperimentStatus{
	StatusDraft:    {StatusRunning},
	StatusRunning:  {StatusPaused, StatusArchived},
	StatusPaused:   {StatusRunning, StatusArchived},
	StatusArchived: {},
}

// CanTransitionTo 检查状态转换是否合法
func (s ExperimentStatus) CanTransitionTo(next ExperimentStatus) bool {
	allowed := StatusTransitions[s]
	for _, a := range allowed {
		if a == next {
			return true
		}
	}
	return false
}
