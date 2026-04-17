package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAllocate_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/allocate" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		resp := allocateResponse{
			Assignments: map[string]*Assignment{
				"test_exp": {Variant: "treatment", Params: json.RawMessage(`{"floor_cpm":1.5}`)},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := New(srv.URL)
	assignments, err := c.Allocate(context.Background(), "user-1", "test_exp")
	if err != nil {
		t.Fatal(err)
	}

	a, ok := assignments["test_exp"]
	if !ok {
		t.Fatal("expected assignment for test_exp")
	}
	if a.Variant != "treatment" {
		t.Errorf("expected treatment, got %s", a.Variant)
	}
}

func TestAllocate_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"internal"}`))
	}))
	defer srv.Close()

	c := New(srv.URL)
	_, err := c.Allocate(context.Background(), "user-1", "test_exp")
	if err == nil {
		t.Error("expected error on 500 response")
	}
}

func TestAllocate_NetworkError(t *testing.T) {
	c := New("http://localhost:0") // 不可达
	_, err := c.Allocate(context.Background(), "user-1", "test_exp")
	if err == nil {
		t.Error("expected error for unreachable server")
	}
}

func TestAllocateSafe_ReturnsEmpty(t *testing.T) {
	c := New("http://localhost:0")
	assignments := c.AllocateSafe(context.Background(), "user-1", "test_exp")
	if assignments == nil {
		t.Error("expected non-nil map")
	}
	if len(assignments) != 0 {
		t.Error("expected empty map")
	}
}

func TestGetVariant_DefaultControl(t *testing.T) {
	c := New("http://localhost:0")
	v := c.GetVariant(context.Background(), "user-1", "missing_exp")
	if v != "control" {
		t.Errorf("expected control, got %s", v)
	}
}

func TestExpose_FireAndForget(t *testing.T) {
	called := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/expose" {
			called <- struct{}{}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		}
	}))
	defer srv.Close()

	c := New(srv.URL)
	c.Expose(context.Background(), "user-1", 1, 2)

	select {
	case <-called:
		// ok
	case <-time.After(2 * time.Second):
		t.Error("expose not called within timeout")
	}
}

func TestConvert_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/convert" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		}
	}))
	defer srv.Close()

	c := New(srv.URL)
	if err := c.Convert(context.Background(), "user-1", 1, 2, "ctr", 1.0); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}
