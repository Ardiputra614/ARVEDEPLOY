package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/models"
)

func TestHealthCheckStaticRequiresIndex(t *testing.T) {
	h := httpHealthChecker{}
	proj := &models.Project{Preset: models.PresetReactStatic}
	dir := t.TempDir()

	if err := h.Check(context.Background(), proj, &models.Release{ID: "r1", ArtifactPath: dir}); err == nil {
		t.Fatal("expected missing index.html to fail health check")
	}

	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("ok"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := h.Check(context.Background(), proj, &models.Release{ID: "r1", ArtifactPath: dir}); err != nil {
		t.Fatalf("expected static health check to pass: %v", err)
	}
}

func TestHealthCheckNonStaticRequiresPort(t *testing.T) {
	h := httpHealthChecker{}
	proj := &models.Project{Preset: models.PresetGoBinary, HealthCheckPath: "/health"}
	if err := h.Check(context.Background(), proj, &models.Release{ID: "r1", Port: 0}); err == nil {
		t.Fatal("expected non-static release without a port to fail")
	}
}

func TestHealthCheckRetriesUntilAppIsReady(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}

	h := httpHealthChecker{client: srv.Client(), Attempts: 5, Interval: 10 * time.Millisecond}
	proj := &models.Project{Preset: models.PresetGoBinary, HealthCheckPath: "/health", HealthCheckStatus: http.StatusOK}
	if err := h.Check(context.Background(), proj, &models.Release{ID: "r1", Port: port}); err != nil {
		t.Fatalf("expected health check to pass after retries: %v", err)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("expected 3 attempts, got %d", got)
	}
}

func TestHealthCheckFailsAfterAllAttempts(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}

	h := httpHealthChecker{client: srv.Client(), Attempts: 3, Interval: 5 * time.Millisecond}
	proj := &models.Project{Preset: models.PresetGoBinary, HealthCheckPath: "/health", HealthCheckStatus: http.StatusOK}
	if err := h.Check(context.Background(), proj, &models.Release{ID: "r1", Port: port}); err == nil {
		t.Fatal("expected health check to fail when the app never becomes ready")
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("expected 3 attempts, got %d", got)
	}
}
