// Package client 提供 adortb-experiment HTTP 客户端，供 adx/dsp 调用
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Assignment 变体分配结果
type Assignment struct {
	Variant string          `json:"variant"`
	Params  json.RawMessage `json:"params"`
}

// allocateRequest 内部请求结构
type allocateRequest struct {
	UserID        string   `json:"user_id"`
	ExperimentKey string   `json:"experiment_key,omitempty"`
	Tags          []string `json:"tags,omitempty"`
}

// allocateResponse 内部响应结构
type allocateResponse struct {
	Assignments map[string]*Assignment `json:"assignments"`
}

// Client adortb 实验平台 HTTP 客户端
type Client struct {
	base string
	http *http.Client
}

// New 创建客户端，base 为实验平台地址（如 "http://experiment:8088"）
func New(base string) *Client {
	return &Client{
		base: base,
		http: &http.Client{Timeout: 200 * time.Millisecond},
	}
}

// Allocate 获取用户在指定实验中的分流结果
// 返回 map[experimentKey] → *Assignment
func (c *Client) Allocate(ctx context.Context, userID string, experimentKey string) (map[string]*Assignment, error) {
	reqBody := allocateRequest{UserID: userID, ExperimentKey: experimentKey}
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal allocate req: %w", err)
	}

	resp, err := c.post(ctx, "/v1/allocate", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("allocate failed: %s", string(b))
	}

	var ar allocateResponse
	if err := json.NewDecoder(resp.Body).Decode(&ar); err != nil {
		return nil, fmt.Errorf("decode allocate resp: %w", err)
	}
	if ar.Assignments == nil {
		ar.Assignments = make(map[string]*Assignment)
	}
	return ar.Assignments, nil
}

// AllocateSafe 分流失败时返回空 map 而不是错误（适合非关键路径）
func (c *Client) AllocateSafe(ctx context.Context, userID string, experimentKey string) map[string]*Assignment {
	m, err := c.Allocate(ctx, userID, experimentKey)
	if err != nil || m == nil {
		return make(map[string]*Assignment)
	}
	return m
}

// GetVariant 获取用户在指定实验中的变体名，失败时返回 "control"
func (c *Client) GetVariant(ctx context.Context, userID string, experimentKey string) string {
	m := c.AllocateSafe(ctx, userID, experimentKey)
	if a, ok := m[experimentKey]; ok && a != nil {
		return a.Variant
	}
	return "control"
}

// Expose 异步上报曝光（fire-and-forget，不阻塞调用方）
func (c *Client) Expose(ctx context.Context, userID string, experimentID, variantID int64) {
	go func() {
		payload := map[string]any{
			"user_id":       userID,
			"experiment_id": experimentID,
			"variant_id":    variantID,
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return
		}
		bCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		resp, err := c.post(bCtx, "/v1/expose", body)
		if err == nil {
			resp.Body.Close()
		}
	}()
}

// Convert 上报转化事件（同步）
func (c *Client) Convert(ctx context.Context, userID string, experimentID, variantID int64, metricName string, value float64) error {
	payload := map[string]any{
		"user_id":       userID,
		"experiment_id": experimentID,
		"variant_id":    variantID,
		"metric_name":   metricName,
		"value":         value,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal convert: %w", err)
	}
	resp, err := c.post(ctx, "/v1/convert", body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("convert failed: %s", string(b))
	}
	return nil
}

func (c *Client) post(ctx context.Context, path string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	return c.http.Do(req)
}
