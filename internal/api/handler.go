package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/adortb/adortb-experiment/internal/allocator"
	"github.com/adortb/adortb-experiment/internal/cache"
	"github.com/adortb/adortb-experiment/internal/domain"
	"github.com/adortb/adortb-experiment/internal/metrics"
	"github.com/adortb/adortb-experiment/internal/repo"
	"github.com/adortb/adortb-experiment/internal/stats"
)

// Handler HTTP 处理器（汇聚所有依赖）
type Handler struct {
	expRepo *repo.ExperimentRepo
	layRepo *repo.LayerRepo
	alloc   *allocator.Allocator
	cache   *cache.RedisCache
	chRepo  *metrics.ClickHouseRepo
}

// NewHandler 创建 Handler
func NewHandler(
	expRepo *repo.ExperimentRepo,
	layRepo *repo.LayerRepo,
	alloc *allocator.Allocator,
	redisCache *cache.RedisCache,
	chRepo *metrics.ClickHouseRepo,
) *Handler {
	return &Handler{
		expRepo: expRepo,
		layRepo: layRepo,
		alloc:   alloc,
		cache:   redisCache,
		chRepo:  chRepo,
	}
}

// Register 注册所有路由到 mux
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", h.health)
	mux.HandleFunc("POST /v1/allocate", h.allocate)
	mux.HandleFunc("POST /v1/expose", h.expose)
	mux.HandleFunc("POST /v1/convert", h.convert)
	mux.HandleFunc("GET /v1/experiments", h.listExperiments)
	mux.HandleFunc("POST /v1/experiments", h.createExperiment)
	mux.HandleFunc("PUT /v1/experiments/{id}/status", h.updateStatus)
	mux.HandleFunc("GET /v1/experiments/{id}/results", h.getResults)
}

// --- 请求/响应结构 ---

type allocateReq struct {
	UserID  string            `json:"user_id"`
	Tags    []string          `json:"tags"`
	Context map[string]string `json:"context"`
}

type allocateResp struct {
	Experiments []assignmentItem `json:"experiments"`
}

type assignmentItem struct {
	Key     string          `json:"key"`
	Variant string          `json:"variant"`
	Params  json.RawMessage `json:"params"`
}

type exposeReq struct {
	UserID       string            `json:"user_id"`
	ExperimentID int64             `json:"experiment_id"`
	VariantID    int64             `json:"variant_id"`
	Context      map[string]string `json:"context"`
}

type convertReq struct {
	UserID       string  `json:"user_id"`
	ExperimentID int64   `json:"experiment_id"`
	VariantID    int64   `json:"variant_id"`
	MetricName   string  `json:"metric_name"`
	Value        float64 `json:"value"`
}

type createExpReq struct {
	Key          string            `json:"key"`
	Name         string            `json:"name"`
	LayerID      int64             `json:"layer_id"`
	TrafficRatio int               `json:"traffic_ratio"`
	Variants     []domain.Variant  `json:"variants"`
	Targeting    *domain.Targeting `json:"targeting"`
	Owner        string            `json:"owner"`
}

type statusReq struct {
	Status string `json:"status"`
}

type resultResp struct {
	ExperimentID int64           `json:"experiment_id"`
	Metric       string          `json:"metric"`
	Variants     []variantResult `json:"variants"`
}

type variantResult struct {
	VariantName string     `json:"variant_name"`
	Exposures   int64      `json:"exposures"`
	Conversions int64      `json:"conversions"`
	AvgValue    float64    `json:"avg_value"`
	PValue      float64    `json:"p_value"`
	CI          [2]float64 `json:"ci_95"`
	Significant bool       `json:"significant"`
}

// --- 处理器 ---

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) allocate(w http.ResponseWriter, r *http.Request) {
	var req allocateReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.UserID == "" {
		writeError(w, http.StatusBadRequest, "user_id required")
		return
	}

	exps, err := h.runningExperiments(r.Context())
	if err != nil {
		slog.Error("load running experiments", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	resp := allocateResp{Experiments: make([]assignmentItem, 0, len(exps))}
	if h.alloc != nil {
		for _, exp := range exps {
			variant, params := h.alloc.Assign(req.UserID, exp, req.Tags)
			if variant == "" {
				continue
			}
			resp.Experiments = append(resp.Experiments, assignmentItem{
				Key:     exp.Key,
				Variant: variant,
				Params:  params,
			})
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) expose(w http.ResponseWriter, r *http.Request) {
	var req exposeReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.UserID == "" || req.ExperimentID == 0 {
		writeError(w, http.StatusBadRequest, "user_id and experiment_id required")
		return
	}

	if h.chRepo != nil {
		row := metrics.ExposureRow{
			UserID:       req.UserID,
			ExperimentID: req.ExperimentID,
			VariantID:    req.VariantID,
			Context:      req.Context,
		}
		if err := h.chRepo.InsertExposure(r.Context(), row); err != nil {
			slog.Error("insert exposure", "err", err)
			writeError(w, http.StatusInternalServerError, "failed to record exposure")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) convert(w http.ResponseWriter, r *http.Request) {
	var req convertReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.UserID == "" || req.ExperimentID == 0 || req.MetricName == "" {
		writeError(w, http.StatusBadRequest, "user_id, experiment_id, metric_name required")
		return
	}

	if h.chRepo != nil {
		row := metrics.ConversionRow{
			UserID:       req.UserID,
			ExperimentID: req.ExperimentID,
			VariantID:    req.VariantID,
			MetricName:   req.MetricName,
			Value:        req.Value,
		}
		if err := h.chRepo.InsertConversion(r.Context(), row); err != nil {
			slog.Error("insert conversion", "err", err)
			writeError(w, http.StatusInternalServerError, "failed to record conversion")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) listExperiments(w http.ResponseWriter, r *http.Request) {
	if h.expRepo == nil {
		writeJSON(w, http.StatusOK, []*domain.Experiment{})
		return
	}
	exps, err := h.expRepo.ListRunning(r.Context())
	if err != nil {
		slog.Error("list experiments", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, exps)
}

func (h *Handler) createExperiment(w http.ResponseWriter, r *http.Request) {
	var req createExpReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Key == "" || req.Name == "" || req.LayerID == 0 {
		writeError(w, http.StatusBadRequest, "key, name, layer_id required")
		return
	}
	if req.TrafficRatio < 0 || req.TrafficRatio > 100 {
		writeError(w, http.StatusBadRequest, "traffic_ratio must be 0-100")
		return
	}
	if err := validateVariants(req.Variants); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	exp := &domain.Experiment{
		Key:          req.Key,
		Name:         req.Name,
		LayerID:      req.LayerID,
		Status:       domain.StatusDraft,
		TrafficRatio: req.TrafficRatio,
		Variants:     req.Variants,
		Targeting:    req.Targeting,
		Owner:        req.Owner,
	}
	if h.expRepo != nil {
		if err := h.expRepo.Create(r.Context(), exp); err != nil {
			slog.Error("create experiment", "err", err)
			writeError(w, http.StatusInternalServerError, "failed to create experiment")
			return
		}
	}
	writeJSON(w, http.StatusCreated, exp)
}

func (h *Handler) updateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}

	var req statusReq
	if !decodeJSON(w, r, &req) {
		return
	}

	newStatus := domain.ExperimentStatus(req.Status)
	if h.expRepo != nil {
		exp, err := h.expRepo.GetByID(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusNotFound, "experiment not found")
			return
		}
		if !exp.Status.CanTransitionTo(newStatus) {
			writeError(w, http.StatusConflict, fmt.Sprintf("cannot transition from %s to %s", exp.Status, newStatus))
			return
		}
		if err := h.expRepo.UpdateStatus(r.Context(), id, newStatus); err != nil {
			slog.Error("update status", "err", err)
			writeError(w, http.StatusInternalServerError, "failed to update status")
			return
		}
	}
	if h.cache != nil {
		_ = h.cache.InvalidateRunning(r.Context())
		_ = h.cache.InvalidateExperiment(r.Context(), id)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": string(newStatus)})
}

func (h *Handler) getResults(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	metric := r.URL.Query().Get("metric")
	if metric == "" {
		metric = "ctr"
	}

	if h.chRepo == nil {
		writeJSON(w, http.StatusOK, resultResp{ExperimentID: id, Metric: metric})
		return
	}

	variantStats, err := h.chRepo.QueryVariantStats(r.Context(), id, metric)
	if err != nil {
		slog.Error("query variant stats", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to query stats")
		return
	}

	var controlIdx = -1
	var minID int64 = 1 << 62
	for i, s := range variantStats {
		if s.VariantID < minID {
			minID = s.VariantID
			controlIdx = i
		}
	}

	results := make([]variantResult, 0, len(variantStats))
	for i, s := range variantStats {
		vr := variantResult{
			VariantName: fmt.Sprintf("variant_%d", s.VariantID),
			Exposures:   s.Exposures,
			Conversions: s.Conversions,
			AvgValue:    s.AvgValue,
		}
		if i != controlIdx && controlIdx >= 0 {
			ctrl := variantStats[controlIdx]
			res := stats.TwoProportionZTest(
				ctrl.Conversions, ctrl.Exposures,
				s.Conversions, s.Exposures,
				0.05,
			)
			vr.PValue = res.PValue
			vr.CI = res.CI
			vr.Significant = res.Reject
		}
		results = append(results, vr)
	}
	writeJSON(w, http.StatusOK, resultResp{
		ExperimentID: id,
		Metric:       metric,
		Variants:     results,
	})
}

// --- 辅助函数 ---

func (h *Handler) runningExperiments(ctx context.Context) ([]*domain.Experiment, error) {
	if h.cache != nil {
		if cached, err := h.cache.GetRunningExperiments(ctx); err == nil && cached != nil {
			return cached, nil
		}
	}
	if h.expRepo == nil {
		return nil, nil
	}
	exps, err := h.expRepo.ListRunning(ctx)
	if err != nil {
		return nil, err
	}
	if h.cache != nil {
		_ = h.cache.SetRunningExperiments(ctx, exps)
	}
	return exps, nil
}

func validateVariants(vs []domain.Variant) error {
	total := 0
	for _, v := range vs {
		if v.Name == "" {
			return fmt.Errorf("variant name required")
		}
		if v.Weight <= 0 {
			return fmt.Errorf("variant weight must be positive")
		}
		total += v.Weight
	}
	if len(vs) > 0 && total != 100 {
		return fmt.Errorf("variant weights must sum to 100, got %d", total)
	}
	return nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

func parseID(w http.ResponseWriter, r *http.Request, key string) (int64, bool) {
	s := r.PathValue(key)
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
