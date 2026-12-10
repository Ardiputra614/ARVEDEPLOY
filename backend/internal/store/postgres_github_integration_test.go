package store

import (
	"errors"
	"testing"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/models"
)

func TestPostgresGitHubUsersInstallationsAndAuthFlows(t *testing.T) {
	s, ctx, _ := newTestStore(t)
	applyMigrations(t, ctx, s.pool, 0, 0)
	// Re-applying every migration must be a no-op (the installer does this).
	applyMigrations(t, ctx, s.pool, 0, 0)

	u := &models.User{ID: "usr_gh", Email: "1+octo@users.noreply.github.com", Status: "active", GitHubID: 1, GitHubLogin: "octo"}
	if err := s.CreateUser(ctx, u); err != nil {
		t.Fatalf("create github user: %v", err)
	}
	got, err := s.GetUserByGitHubID(ctx, 1)
	if err != nil || got.ID != "usr_gh" || got.GitHubLogin != "octo" {
		t.Fatalf("GetUserByGitHubID = %+v, %v", got, err)
	}
	dup := &models.User{ID: "usr_gh2", Email: "other@example.com", Status: "active", GitHubID: 1}
	if err := s.CreateUser(ctx, dup); err == nil {
		t.Fatal("duplicate github_id must be rejected")
	}
	// Password users keep a NULL github_id and do not collide with each other.
	for _, id := range []string{"usr_a", "usr_b"} {
		if err := s.CreateUser(ctx, &models.User{ID: id, Email: id + "@example.com", PasswordHash: "x", Status: "active"}); err != nil {
			t.Fatalf("create password user %s: %v", id, err)
		}
	}
	if _, err := s.GetUserByGitHubID(ctx, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("github id 0 must never match, got %v", err)
	}

	inst := &models.GitHubInstallation{ID: 77, AccountLogin: "acme", AccountType: "Organization", CreatedBy: "usr_gh"}
	if err := s.SaveGitHubInstallation(ctx, inst); err != nil {
		t.Fatalf("save installation: %v", err)
	}
	inst2 := &models.GitHubInstallation{ID: 77, AccountLogin: "acme-renamed", AccountType: "Organization"}
	if err := s.SaveGitHubInstallation(ctx, inst2); err != nil {
		t.Fatalf("upsert installation: %v", err)
	}
	if inst2.CreatedBy != "usr_gh" {
		t.Fatalf("upsert must keep created_by, got %q", inst2.CreatedBy)
	}
	list, err := s.ListGitHubInstallations(ctx)
	if err != nil || len(list) != 1 || list[0].AccountLogin != "acme-renamed" {
		t.Fatalf("list installations = %+v, %v", list, err)
	}
	if err := s.DeleteGitHubInstallation(ctx, 77); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetGitHubInstallation(ctx, 77); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted installation still found: %v", err)
	}

	flow := &models.AuthFlow{IDHash: "h1", Kind: models.AuthFlowWebLogin, Payload: []byte("p"), ExpiresAt: time.Now().Add(time.Minute)}
	if err := s.CreateAuthFlow(ctx, flow); err != nil {
		t.Fatalf("create flow: %v", err)
	}
	if _, err := s.GetAuthFlow(ctx, "h1", models.AuthFlowDeviceLogin); !errors.Is(err, ErrNotFound) {
		t.Fatalf("flow kind must match, got %v", err)
	}
	if f, err := s.ConsumeAuthFlow(ctx, "h1", models.AuthFlowWebLogin); err != nil || string(f.Payload) != "p" {
		t.Fatalf("consume = %+v, %v", f, err)
	}
	if _, err := s.ConsumeAuthFlow(ctx, "h1", models.AuthFlowWebLogin); !errors.Is(err, ErrNotFound) {
		t.Fatalf("flow must be single-use, got %v", err)
	}
	expired := &models.AuthFlow{IDHash: "h2", Kind: models.AuthFlowWebLogin, ExpiresAt: time.Now().Add(-time.Minute)}
	if err := s.CreateAuthFlow(ctx, expired); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConsumeAuthFlow(ctx, "h2", models.AuthFlowWebLogin); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired flow must not be consumable, got %v", err)
	}
}

func TestPostgresMultiProjectWebhookAndSupersede(t *testing.T) {
	s, ctx, _ := newTestStore(t)
	applyMigrations(t, ctx, s.pool, 0, 0)

	for _, slug := range []string{"web", "api"} {
		p := &models.Project{ID: "proj_" + slug, Name: slug, Slug: slug, RepoFullName: "acme/mono", Branch: "main",
			Preset: models.PresetReactStatic, Status: "configured", HealthCheckPath: "/", HealthCheckStatus: 200,
			RetentionCount: 3, GitHubInstallationID: 77}
		if err := s.CreateProject(ctx, p); err != nil {
			t.Fatalf("create %s: %v", slug, err)
		}
	}
	if err := s.CreateProject(ctx, &models.Project{ID: "proj_dup", Name: "d", Slug: "web", Branch: "main", Preset: models.PresetReactStatic,
		Status: "configured", HealthCheckPath: "/", HealthCheckStatus: 200, RetentionCount: 3}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate slug must return ErrDuplicate, got %v", err)
	}
	projects, err := s.ListProjectsByRepoBranch(ctx, "acme/mono", "main")
	if err != nil || len(projects) != 2 {
		t.Fatalf("ListProjectsByRepoBranch = %d, %v", len(projects), err)
	}
	if projects[0].GitHubInstallationID != 77 {
		t.Fatalf("installation id not persisted: %+v", projects[0])
	}

	now := time.Now().UTC()
	for _, id := range []string{"dep_old", "dep_new"} {
		if err := s.CreateDeployment(ctx, &models.Deployment{ID: id, ProjectID: "proj_web", CommitSHA: "a", Status: models.StatusQueued, TriggerType: "github_webhook", StartedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := s.EnqueueJob(ctx, &models.Job{ID: "job_" + id, ProjectID: "proj_web", DeploymentID: id, Status: "pending", MaxAttempts: 3, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if proj, total, err := s.CountPendingJobs(ctx, "proj_web"); err != nil || proj != 2 || total != 2 {
		t.Fatalf("CountPendingJobs = %d/%d, %v", proj, total, err)
	}
	if proj, total, _ := s.CountPendingJobs(ctx, "proj_api"); proj != 0 || total != 2 {
		t.Fatalf("CountPendingJobs(other) = %d/%d", proj, total)
	}
	n, err := s.SupersedeQueuedDeployments(ctx, "proj_web", "dep_new")
	if err != nil || n != 1 {
		t.Fatalf("supersede = %d, %v", n, err)
	}
	old, _ := s.GetDeployment(ctx, "dep_old")
	if old.Status != models.StatusSuperseded || old.FinishedAt == nil {
		t.Fatalf("old deployment = %+v", old)
	}
	job, err := s.AcquireNextJob(ctx, "w1")
	if err != nil || job.DeploymentID != "dep_new" {
		t.Fatalf("next job = %+v, %v", job, err)
	}
}
