package worker

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/models"
)

const sleeperScript = "#!/bin/sh\ntrap 'exit 0' TERM\nsleep 30\n"

func writeRelease(t *testing.T, releasesDir, projectID, releaseID string) string {
	t.Helper()
	dir := filepath.Join(releasesDir, projectID, "releases", releaseID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app"), []byte(sleeperScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The previous process must keep serving until traffic has moved to the new
// release, its metadata is active, and the drain window passed.
func TestGoBinaryDeployDrainsPreviousReleaseAfterSwitch(t *testing.T) {
	ctx := context.Background()
	sw := &mockSwitcher{}
	w, st, releasesDir := newTestWorker(t, mockHealth{}, sw)
	w.Runtime.DryRun = false
	w.DrainTimeout = 7 * time.Second

	oldDir := writeRelease(t, releasesDir, "p1", "rel-old")
	oldPort, err := w.Runtime.AllocatePort(40200, 40300)
	if err != nil {
		t.Fatal(err)
	}
	oldState, err := w.Runtime.StartProcess(ctx, "p1", "rel-old", oldDir, "app", nil, oldPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Runtime.StopProcess(oldState) }()

	var drained time.Duration
	w.Sleep = func(_ context.Context, d time.Duration) {
		drained = d
		if !sw.switched {
			t.Error("drain started before traffic switched")
		}
		if !w.Runtime.IsProcessRunning("p1", "rel-old") {
			t.Error("previous release stopped before the drain window")
		}
		active, err := st.GetActiveRelease(ctx, "p1")
		if err != nil || active.ID == "rel-old" {
			t.Errorf("new release must be active during drain, got %+v %v", active, err)
		}
	}

	proj := &models.Project{ID: "p1", Name: "Go", Slug: "go", Preset: models.PresetGoBinary, Status: "active", HealthCheckPath: "/health"}
	dep := &models.Deployment{ID: "dep-1", ProjectID: "p1", CommitSHA: testCommitSHA, Status: models.StatusQueued, StartedAt: time.Now().UTC()}
	seedDeployment(t, st, proj, dep)
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-old", ProjectID: "p1", ArtifactPath: oldDir, Port: oldPort, IsActive: true, CreatedAt: time.Now().UTC()})
	stageExecutableArtifact(t, releasesDir, proj.ID, testCommitSHA)

	if processed, err := w.ProcessOnce(ctx); !processed || err != nil {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	if drained != 7*time.Second {
		t.Fatalf("expected a 7s drain, got %s", drained)
	}
	if w.Runtime.IsProcessRunning("p1", "rel-old") {
		t.Fatal("previous release must be stopped after draining")
	}
	active, _ := st.GetActiveRelease(ctx, "p1")
	if state, err := w.Runtime.LoadProcessState("p1", active.ID); err == nil {
		defer func() { _ = w.Runtime.StopProcess(state) }()
	}
}

// After a reboot the active release's process is gone; reconcile restarts it
// and re-applies traffic, and is a no-op once it is running.
func TestReconcileRestartsActiveReleaseAfterReboot(t *testing.T) {
	ctx := context.Background()
	sw := &mockSwitcher{}
	w, st, releasesDir := newTestWorker(t, mockHealth{}, sw)
	w.Runtime.DryRun = false

	dir := writeRelease(t, releasesDir, "p1", "rel-1")
	proj := &models.Project{ID: "p1", Name: "Go", Slug: "go", Preset: models.PresetGoBinary, Status: "active", HealthCheckPath: "/health"}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	// Static and paused projects are left alone.
	_ = st.CreateProject(ctx, &models.Project{ID: "p2", Slug: "s", Preset: models.PresetReactStatic, Status: "active"})
	_ = st.CreateProject(ctx, &models.Project{ID: "p3", Slug: "z", Preset: models.PresetGoBinary, Status: "paused"})
	_ = st.CreateRelease(ctx, &models.Release{ID: "rel-1", ProjectID: "p1", ArtifactPath: dir, Port: 1, IsActive: true,
		ManifestJSON: `{"entrypoint":"app"}`, CreatedAt: time.Now().UTC()})
	if err := st.SetActiveRelease(ctx, "p1", "rel-1"); err != nil {
		t.Fatal(err)
	}

	n, err := w.ReconcileActive(ctx)
	if err != nil || n != 1 {
		t.Fatalf("reconcile = %d, %v", n, err)
	}
	defer func() { _ = w.Runtime.StopReleaseProcess("p1", "rel-1") }()
	if !w.Runtime.IsProcessRunning("p1", "rel-1") {
		t.Fatal("active release must be running after reconcile")
	}
	if !sw.switched {
		t.Fatal("traffic must be re-applied after restart")
	}
	rel, _ := st.GetActiveRelease(ctx, "p1")
	if rel.Port <= 1 {
		t.Fatalf("release port must be updated, got %d", rel.Port)
	}

	sw.switched = false
	n, err = w.ReconcileActive(ctx)
	if err != nil || n != 0 || sw.switched {
		t.Fatalf("second reconcile must be a no-op, got n=%d err=%v switched=%v", n, err, sw.switched)
	}
}

type fakeCerts struct {
	issued []string
	fail   map[string]bool
}

func (f *fakeCerts) Issue(_ context.Context, hostname string) (time.Time, error) {
	if f.fail[hostname] {
		return time.Time{}, os.ErrPermission
	}
	f.issued = append(f.issued, hostname)
	return time.Now().Add(90 * 24 * time.Hour), nil
}

func TestSuccessfulDeployIssuesPendingCertificates(t *testing.T) {
	ctx := context.Background()
	sw := &mockSwitcher{}
	w, st, releasesDir := newTestWorker(t, mockHealth{}, sw)
	certs := &fakeCerts{fail: map[string]bool{"bad.example.com": true}}
	w.Certs = certs
	w.AutoTLS = true

	proj := &models.Project{ID: "p1", Name: "Web", Slug: "web", Preset: models.PresetReactStatic, Status: "configured", HealthCheckPath: "/"}
	dep := &models.Deployment{ID: "dep-1", ProjectID: "p1", CommitSHA: testCommitSHA, Status: models.StatusQueued, StartedAt: time.Now().UTC()}
	seedDeployment(t, st, proj, dep)
	for _, d := range []models.Domain{
		{ID: "d1", ProjectID: "p1", Hostname: "web.apps.example.com", TLSStatus: "pending"},
		{ID: "d2", ProjectID: "p1", Hostname: "bad.example.com", TLSStatus: "pending"},
		{ID: "d3", ProjectID: "p1", Hostname: "done.example.com", TLSStatus: "active"},
	} {
		d := d
		_ = st.CreateDomain(ctx, &d)
	}
	stageStaticArtifact(t, releasesDir, proj.ID, testCommitSHA)
	if _, err := w.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetDeployment(ctx, "dep-1")
	if got.Status != models.StatusSuccess {
		t.Fatalf("certificate failure must not fail the deployment: %+v", got)
	}
	if len(certs.issued) != 1 || certs.issued[0] != "web.apps.example.com" {
		t.Fatalf("issued = %v", certs.issued)
	}
	domains, _ := st.ListDomains(ctx, "p1")
	status := map[string]string{}
	for _, d := range domains {
		status[d.Hostname] = d.TLSStatus
	}
	if status["web.apps.example.com"] != "active" || status["bad.example.com"] != "failed" || status["done.example.com"] != "active" {
		t.Fatalf("domain statuses = %v", status)
	}
}

type hookHealth struct{ hook func(rel *models.Release) }

func (h hookHealth) Check(_ context.Context, _ *models.Project, rel *models.Release) error {
	if h.hook != nil {
		h.hook(rel)
	}
	return nil
}

// A rollback that lands while reconcile is restarting the old active release
// must win: the restart must not re-point traffic at the old release, and the
// process it started is stopped again.
func TestReconcileDoesNotOverwriteConcurrentRollback(t *testing.T) {
	ctx := context.Background()
	sw := &mockSwitcher{}
	var w *Worker
	var st interface {
		SetActiveRelease(context.Context, string, string) error
	}
	health := hookHealth{hook: func(rel *models.Release) {
		if rel.ID == "rel-2" {
			// The rollback (API process) activates rel-1 meanwhile.
			if err := st.SetActiveRelease(ctx, "p1", "rel-1"); err != nil {
				t.Error(err)
			}
		}
	}}
	w, mem, releasesDir := newTestWorker(t, health, sw)
	st = mem
	w.Runtime.DryRun = false

	dir1 := writeRelease(t, releasesDir, "p1", "rel-1")
	dir2 := writeRelease(t, releasesDir, "p1", "rel-2")
	proj := &models.Project{ID: "p1", Name: "Go", Slug: "go", Preset: models.PresetGoBinary, Status: "active", HealthCheckPath: "/health"}
	if err := mem.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	for _, r := range []*models.Release{
		{ID: "rel-1", ProjectID: "p1", ArtifactPath: dir1, Port: 1, ManifestJSON: `{"entrypoint":"app"}`, CreatedAt: time.Now().UTC()},
		{ID: "rel-2", ProjectID: "p1", ArtifactPath: dir2, Port: 1, ManifestJSON: `{"entrypoint":"app"}`, CreatedAt: time.Now().UTC()},
	} {
		if err := mem.CreateRelease(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := mem.SetActiveRelease(ctx, "p1", "rel-2"); err != nil {
		t.Fatal(err)
	}

	if _, err := w.ReconcileActive(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Runtime.StopReleaseProcess("p1", "rel-2") }()
	if sw.switched {
		t.Fatal("restart re-applied traffic for a release that is no longer active")
	}
	if w.Runtime.IsProcessRunning("p1", "rel-2") {
		t.Fatal("superseded restart must stop the process it started")
	}
	if active, _ := mem.GetActiveRelease(ctx, "p1"); active.ID != "rel-1" {
		t.Fatalf("rollback target must stay active, got %s", active.ID)
	}
}
