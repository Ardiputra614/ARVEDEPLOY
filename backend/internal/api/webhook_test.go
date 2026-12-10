package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/admission"
	"github.com/arvedeploy/arvedeploy/internal/config"
	"github.com/arvedeploy/arvedeploy/internal/models"
	"github.com/arvedeploy/arvedeploy/internal/store"
)

type testMetrics struct{}

func (testMetrics) Snapshot(string) (admission.SystemMetrics, error) {
	return admission.SystemMetrics{FreeDiskBytes: 20 << 30, FreeMemBytes: 1 << 30, TotalMemBytes: 2 << 30}, nil
}

func signWebhook(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestWebhookSignatureReplayAndBranchMatching(t *testing.T) {
	st := store.NewMemoryStore()
	_ = st.CreateProject(context.Background(), &models.Project{
		ID: "p1", Name: "API", Slug: "api", RepoFullName: "acme/api", Branch: "main", Preset: models.PresetGoBinary, Status: "active",
	})

	cfg := &config.Config{
		AccessMode: "both", SSLMode: "auto", ApplyConcurrency: 1,
		WebhookSecret: "top-secret", SessionTTL: time.Hour,
		Env: "development", MasterKeyHex: strings.Repeat("11", 32),
	}
	srv, err := NewServer(cfg, st, testMetrics{}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	handler := srv.Router()

	// 1. Invalid signature -> 401
	body := []byte(`{"ref":"refs/heads/main","after":"0123456789012345678901234567890123456789","repository":{"full_name":"acme/api"}}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github/1", bytes.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", "sha256=bad")
	req.Header.Set("X-GitHub-Delivery", "deliv-1")
	req.Header.Set("X-GitHub-Event", "push")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad signature, got %d", rec.Code)
	}

	// 2. Wrong branch -> ignored, no deployment created
	wrongBranch := []byte(`{"ref":"refs/heads/feature","after":"0123456789012345678901234567890123456789","repository":{"full_name":"acme/api"}}`)
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github/1", bytes.NewReader(wrongBranch))
	req2.Header.Set("X-Hub-Signature-256", signWebhook("top-secret", wrongBranch))
	req2.Header.Set("X-GitHub-Delivery", "deliv-2")
	req2.Header.Set("X-GitHub-Event", "push")
	req2.Header.Set("X-GitHub-Event", "push")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 ignored, got %d", rec2.Code)
	}

	// 3. Valid branch -> 202 Accepted
	req3 := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github/1", bytes.NewReader(body))
	req3.Header.Set("X-Hub-Signature-256", signWebhook("top-secret", body))
	req3.Header.Set("X-GitHub-Delivery", "deliv-3")
	req3.Header.Set("X-GitHub-Event", "push")
	req3.Header.Set("X-GitHub-Event", "push")
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d: %s", rec3.Code, rec3.Body.String())
	}

	// 4. Replay same delivery ID -> duplicate_ignored (only 1 deployment exists)
	req4 := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github/1", bytes.NewReader(body))
	req4.Header.Set("X-Hub-Signature-256", signWebhook("top-secret", body))
	req4.Header.Set("X-GitHub-Delivery", "deliv-3")
	req4.Header.Set("X-GitHub-Event", "push")
	req4.Header.Set("X-GitHub-Event", "push")
	rec4 := httptest.NewRecorder()
	handler.ServeHTTP(rec4, req4)
	var resp map[string]any
	_ = json.Unmarshal(rec4.Body.Bytes(), &resp)
	if resp["status"] != "duplicate_ignored" {
		t.Fatalf("expected duplicate_ignored, got %v", resp)
	}
	deps, _ := st.ListDeployments(context.Background(), "p1")
	if len(deps) != 1 {
		t.Fatalf("expected exactly 1 deployment, got %d", len(deps))
	}
}
