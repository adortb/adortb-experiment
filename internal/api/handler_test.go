package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/adortb/adortb-experiment/internal/domain"
)

func TestHealthHandler(t *testing.T) {
	h := &Handler{}
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	h.health(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
	var body map[string]string
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" {
		t.Errorf("expected ok, got %s", body["status"])
	}
}

func TestAllocateHandler_MissingUserID(t *testing.T) {
	h := &Handler{}
	body := bytes.NewBufferString(`{"tags":[]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/allocate", body)
	w := httptest.NewRecorder()
	h.allocate(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestStatusTransition(t *testing.T) {
	cases := []struct {
		from domain.ExperimentStatus
		to   domain.ExperimentStatus
		ok   bool
	}{
		{domain.StatusDraft, domain.StatusRunning, true},
		{domain.StatusRunning, domain.StatusPaused, true},
		{domain.StatusPaused, domain.StatusRunning, true},
		{domain.StatusRunning, domain.StatusArchived, true},
		{domain.StatusArchived, domain.StatusRunning, false},
		{domain.StatusDraft, domain.StatusPaused, false},
	}

	for _, tc := range cases {
		got := tc.from.CanTransitionTo(tc.to)
		if got != tc.ok {
			t.Errorf("transition %s→%s: expected %v, got %v", tc.from, tc.to, tc.ok, got)
		}
	}
}

func TestValidateVariants_OK(t *testing.T) {
	vs := []domain.Variant{
		{Name: "control", Weight: 50},
		{Name: "treatment", Weight: 50},
	}
	if err := validateVariants(vs); err != nil {
		t.Errorf("expected valid variants, got err: %v", err)
	}
}

func TestValidateVariants_WrongSum(t *testing.T) {
	vs := []domain.Variant{
		{Name: "control", Weight: 60},
		{Name: "treatment", Weight: 50},
	}
	if err := validateVariants(vs); err == nil {
		t.Error("expected error for weights not summing to 100")
	}
}

func TestValidateVariants_EmptyName(t *testing.T) {
	vs := []domain.Variant{
		{Name: "", Weight: 50},
		{Name: "treatment", Weight: 50},
	}
	if err := validateVariants(vs); err == nil {
		t.Error("expected error for empty variant name")
	}
}

func TestWriteError(t *testing.T) {
	w := httptest.NewRecorder()
	writeError(w, http.StatusBadRequest, "test error")
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
	var body map[string]string
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["error"] != "test error" {
		t.Errorf("expected 'test error', got %s", body["error"])
	}
}
