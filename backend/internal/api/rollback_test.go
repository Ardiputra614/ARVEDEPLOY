package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/models"
	"github.com/arvedeploy/arvedeploy/internal/store"
)

func TestRollbackStaticSwitchesSymlink(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()
	_ = st.CreateProject(ctx, &models.Project{ID: "p1", Name: "Web", Slug: "web", Preset: models.PresetReactStatic, Status: "active"})
	_ = st.AddMembership(ctx, &models.Membership{ID: "m1", UserID: "u1", Role: models.RoleOwner, ScopeType: "global"})
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-old", ProjectID: "p1", ArtifactPath: "/old", IsActive: true, CreatedAt: time.Now().UTC()})

	srv := newTestServer(t, st)
	target := filepath.Join(srv.Cfg.ReleasesDir, "p1", "releases", "rel-2")
	if err := os.MkdirAll(target, 0o750); err != nil {
		t.Fatal(err)
	}
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-2", ProjectID: "p1", ArtifactPath: target, CreatedAt: time.Now().UTC()})
	_ = st.CreateDeployment(ctx, &models.Deployment{ID: "dep-1", ProjectID: "p1", ReleaseID: "rel-2", Status: models.StatusSuccess, StartedAt: time.Now().UTC()})

	cookie, csrf := attachSession(t, srv, "u1")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-1/rollback", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	current, err := os.Readlink(filepath.Join(srv.Cfg.ReleasesDir, "p1", "current"))
	if err != nil {
		t.Fatalf("read current symlink: %v", err)
	}
	if current != target {
		t.Fatalf("current = %q, want %q", current, target)
	}
	active, err := st.GetActiveRelease(ctx, "p1")
	if err != nil || active.ID != "rel-2" {
		t.Fatalf("expected rel-2 active, got %+v err=%v", active, err)
	}
}

func TestRollbackRejectsReleaseOutsideReleasesDir(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()
	_ = st.CreateProject(ctx, &models.Project{ID: "p1", Name: "Web", Slug: "web", Preset: models.PresetReactStatic, Status: "active"})
	_ = st.AddMembership(ctx, &models.Membership{ID: "m1", UserID: "u1", Role: models.RoleOwner, ScopeType: "global"})
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-old", ProjectID: "p1", ArtifactPath: "/old", IsActive: true, CreatedAt: time.Now().UTC()})

	srv := newTestServer(t, st)
	outside := t.TempDir()
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-bad", ProjectID: "p1", ArtifactPath: outside, CreatedAt: time.Now().UTC()})
	_ = st.CreateDeployment(ctx, &models.Deployment{ID: "dep-1", ProjectID: "p1", ReleaseID: "rel-bad", Status: models.StatusSuccess, StartedAt: time.Now().UTC()})

	cookie, csrf := attachSession(t, srv, "u1")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-1/rollback", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for release outside releases dir, got %d: %s", rec.Code, rec.Body.String())
	}
	active, err := st.GetActiveRelease(ctx, "p1")
	if err != nil || active.ID != "rel-old" {
		t.Fatalf("active release must not change, got %+v err=%v", active, err)
	}
}

func TestRollbackRejectsMissingReleaseDir(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()
	_ = st.CreateProject(ctx, &models.Project{ID: "p1", Name: "Web", Slug: "web", Preset: models.PresetReactStatic, Status: "active"})
	_ = st.AddMembership(ctx, &models.Membership{ID: "m1", UserID: "u1", Role: models.RoleOwner, ScopeType: "global"})
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-old", ProjectID: "p1", ArtifactPath: "/old", IsActive: true, CreatedAt: time.Now().UTC()})

	srv := newTestServer(t, st)
	missing := filepath.Join(srv.Cfg.ReleasesDir, "p1", "releases", "does-not-exist")
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-missing", ProjectID: "p1", ArtifactPath: missing, CreatedAt: time.Now().UTC()})
	_ = st.CreateDeployment(ctx, &models.Deployment{ID: "dep-1", ProjectID: "p1", ReleaseID: "rel-missing", Status: models.StatusSuccess, StartedAt: time.Now().UTC()})

	cookie, csrf := attachSession(t, srv, "u1")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-1/rollback", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for missing release dir, got %d: %s", rec.Code, rec.Body.String())
	}
}

type fakeRollbackSwitcher struct {
	switched bool
	reverted bool
	err      error
}

func (f *fakeRollbackSwitcher) Switch(context.Context, *models.Project, *models.Release) error {
	f.switched = true
	return f.err
}

func (f *fakeRollbackSwitcher) Revert(context.Context, *models.Project, *models.Release) error {
	f.reverted = true
	return nil
}

func (f *fakeRollbackSwitcher) RemoveDomain(context.Context, *models.Project, string) error {
	return nil
}

func seedNativeRollback(t *testing.T, st *store.MemoryStore, srv *Server) (*fakeRollbackSwitcher, string) {
	t.Helper()
	ctx := context.Background()
	_ = st.CreateProject(ctx, &models.Project{ID: "p1", Name: "Go", Slug: "go", Preset: models.PresetGoBinary, Status: "active"})
	_ = st.AddMembership(ctx, &models.Membership{ID: "m1", UserID: "u1", Role: models.RoleOwner, ScopeType: "global"})
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-old", ProjectID: "p1", ArtifactPath: "/old", IsActive: true, CreatedAt: time.Now().UTC()})

	releaseDir := filepath.Join(srv.Cfg.ReleasesDir, "p1", "releases", "rel-2")
	if err := os.MkdirAll(releaseDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(releaseDir, "app"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = st.CreateRelease(ctx, &models.Release{
		ID: "rel-2", ProjectID: "p1", ArtifactPath: releaseDir,
		ManifestJSON: `{"entrypoint":"app"}`, CreatedAt: time.Now().UTC(),
	})
	_ = st.CreateDeployment(ctx, &models.Deployment{ID: "dep-1", ProjectID: "p1", ReleaseID: "rel-2", Status: models.StatusSuccess, StartedAt: time.Now().UTC()})

	sw := &fakeRollbackSwitcher{}
	srv.Runtime.DryRun = true
	srv.Switcher = sw
	return sw, releaseDir
}

func TestRollbackNativeStartsReleaseAndSwitchesTraffic(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	srv := newTestServer(t, st)
	sw, _ := seedNativeRollback(t, st, srv)

	cookie, csrf := attachSession(t, srv, "u1")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-1/rollback", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !sw.switched {
		t.Fatal("expected native traffic switch during rollback")
	}
	active, err := st.GetActiveRelease(ctx, "p1")
	if err != nil || active.ID != "rel-2" {
		t.Fatalf("expected rel-2 active, got %+v err=%v", active, err)
	}
	if active.Port <= 0 {
		t.Fatalf("expected rollback release to get a runtime port, got %d", active.Port)
	}
	state, err := srv.Runtime.LoadProcessState("p1", "rel-2")
	if err != nil {
		t.Fatalf("expected rollback process state: %v", err)
	}
	if state.StoppedAt != nil {
		t.Fatal("rollback process should not be marked stopped")
	}
}

func TestRollbackNativeSwitchFailureRevertsActiveRelease(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	srv := newTestServer(t, st)
	sw, _ := seedNativeRollback(t, st, srv)
	sw.err = errors.New("nginx rejected config")

	cookie, csrf := attachSession(t, srv, "u1")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-1/rollback", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", rec.Code, rec.Body.String())
	}
	active, err := st.GetActiveRelease(ctx, "p1")
	if err != nil || active.ID != "rel-old" {
		t.Fatalf("active release must stay rel-old, got %+v err=%v", active, err)
	}
	state, err := srv.Runtime.LoadProcessState("p1", "rel-2")
	if err != nil {
		t.Fatalf("expected rollback process state: %v", err)
	}
	if state.StoppedAt == nil {
		t.Fatal("newly started rollback process must be stopped after switch failure")
	}
}

type recordingSwitcher struct {
	switched *models.Release
	reverted *models.Release
	err      error
}

func (r *recordingSwitcher) Switch(_ context.Context, _ *models.Project, candidate *models.Release) error {
	if r.err != nil {
		return r.err
	}
	r.switched = candidate
	return nil
}

func (r *recordingSwitcher) Revert(_ context.Context, _ *models.Project, previous *models.Release) error {
	r.reverted = previous
	return nil
}

func (r *recordingSwitcher) RemoveDomain(context.Context, *models.Project, string) error { return nil }

func TestRollbackNativeRestartsProcessAndSwitchesTraffic(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()
	_ = st.CreateProject(ctx, &models.Project{ID: "p1", Name: "Go", Slug: "go", Preset: models.PresetGoBinary, Status: "active"})
	_ = st.AddMembership(ctx, &models.Membership{ID: "m1", UserID: "u1", Role: models.RoleOwner, ScopeType: "global"})

	srv := newTestServer(t, st)
	srv.Runtime.DryRun = true
	sw := &recordingSwitcher{}
	srv.Switcher = sw

	oldDir := filepath.Join(srv.Cfg.ReleasesDir, "p1", "releases", "rel-old")
	targetDir := filepath.Join(srv.Cfg.ReleasesDir, "p1", "releases", "rel-2")
	for _, dir := range []string{oldDir, targetDir} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "app"), []byte("#!/bin/sh\nsleep 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	oldState, err := srv.Runtime.StartProcess(ctx, "p1", "rel-old", oldDir, "app", nil, 30001)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-old", ProjectID: "p1", ArtifactPath: oldDir, Port: oldState.Port, IsActive: true, CreatedAt: time.Now().UTC()})
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-2", ProjectID: "p1", ArtifactPath: targetDir, ManifestJSON: `{"entrypoint":"app"}`, CreatedAt: time.Now().UTC()})
	_ = st.CreateDeployment(ctx, &models.Deployment{ID: "dep-1", ProjectID: "p1", ReleaseID: "rel-2", Status: models.StatusSuccess, StartedAt: time.Now().UTC()})

	cookie, csrf := attachSession(t, srv, "u1")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-1/rollback", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if sw.switched == nil || sw.switched.ID != "rel-2" {
		t.Fatalf("expected traffic switch to rel-2, got %+v", sw.switched)
	}
	active, err := st.GetActiveRelease(ctx, "p1")
	if err != nil || active.ID != "rel-2" {
		t.Fatalf("expected rel-2 active, got %+v err=%v", active, err)
	}
	stopped, err := srv.Runtime.LoadProcessState("p1", "rel-old")
	if err != nil || stopped.StoppedAt == nil {
		t.Fatalf("expected previous process to be stopped, got %+v err=%v", stopped, err)
	}
}

func TestRollbackNativeSwitchFailureStopsCandidateAndKeepsActive(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()
	_ = st.CreateProject(ctx, &models.Project{ID: "p1", Name: "Go", Slug: "go", Preset: models.PresetGoBinary, Status: "active"})
	_ = st.AddMembership(ctx, &models.Membership{ID: "m1", UserID: "u1", Role: models.RoleOwner, ScopeType: "global"})

	srv := newTestServer(t, st)
	srv.Runtime.DryRun = true
	sw := &recordingSwitcher{err: errors.New("nginx reload failed")}
	srv.Switcher = sw

	targetDir := filepath.Join(srv.Cfg.ReleasesDir, "p1", "releases", "rel-2")
	if err := os.MkdirAll(targetDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "app"), []byte("#!/bin/sh\nsleep 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-old", ProjectID: "p1", ArtifactPath: "/old", IsActive: true, CreatedAt: time.Now().UTC()})
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-2", ProjectID: "p1", ArtifactPath: targetDir, ManifestJSON: `{"entrypoint":"app"}`, CreatedAt: time.Now().UTC()})
	_ = st.CreateDeployment(ctx, &models.Deployment{ID: "dep-1", ProjectID: "p1", ReleaseID: "rel-2", Status: models.StatusSuccess, StartedAt: time.Now().UTC()})

	cookie, csrf := attachSession(t, srv, "u1")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-1/rollback", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", rec.Code, rec.Body.String())
	}
	active, err := st.GetActiveRelease(ctx, "p1")
	if err != nil || active.ID != "rel-old" {
		t.Fatalf("active release must not change, got %+v err=%v", active, err)
	}
	state, err := srv.Runtime.LoadProcessState("p1", "rel-2")
	if err != nil {
		t.Fatalf("expected candidate state to exist: %v", err)
	}
	if state.StoppedAt == nil {
		t.Fatal("candidate process must be stopped after switch failure")
	}
}

func TestRollbackHidesOtherTenantDeployment(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()
	_ = st.CreateProject(ctx, &models.Project{ID: "p1", Name: "One", Slug: "one", Preset: models.PresetReactStatic, Status: "active"})
	_ = st.CreateProject(ctx, &models.Project{ID: "p2", Name: "Two", Slug: "two", Preset: models.PresetReactStatic, Status: "active"})
	_ = st.AddMembership(ctx, &models.Membership{ID: "m1", UserID: "u2", Role: models.RoleAdmin, ScopeType: "project", ScopeID: "p2"})
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-2", ProjectID: "p1", ArtifactPath: "/tmp/rel-2", CreatedAt: time.Now().UTC()})
	_ = st.CreateDeployment(ctx, &models.Deployment{ID: "dep-1", ProjectID: "p1", ReleaseID: "rel-2", Status: models.StatusSuccess, StartedAt: time.Now().UTC()})

	srv := newTestServer(t, st)
	cookie, csrf := attachSession(t, srv, "u2")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-1/rollback", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for another tenant's deployment, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestDeploymentStreamHidesOtherTenantDeployment(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()
	_ = st.CreateProject(ctx, &models.Project{ID: "p1", Name: "One", Slug: "one", Preset: models.PresetReactStatic, Status: "active"})
	_ = st.CreateProject(ctx, &models.Project{ID: "p2", Name: "Two", Slug: "two", Preset: models.PresetReactStatic, Status: "active"})
	_ = st.AddMembership(ctx, &models.Membership{ID: "m1", UserID: "u2", Role: models.RoleAdmin, ScopeType: "project", ScopeID: "p2"})
	_ = st.CreateDeployment(ctx, &models.Deployment{ID: "dep-1", ProjectID: "p1", Status: models.StatusSuccess, StartedAt: time.Now().UTC()})

	srv := newTestServer(t, st)
	cookie, _ := attachSession(t, srv, "u2")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/deployments/dep-1/stream", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for another tenant's deployment stream, got %d: %s", rec.Code, rec.Body.String())
	}
}
