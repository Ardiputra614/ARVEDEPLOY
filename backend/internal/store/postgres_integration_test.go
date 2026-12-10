package store

// PostgreSQL integration tests. They are skipped unless
// ARVEDEPLOY_TEST_POSTGRES_DSN points at a disposable PostgreSQL instance.
// Every test creates its own schema and drops it afterwards, so an existing
// database is never modified. CI provides a throwaway postgres service.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("ARVEDEPLOY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("ARVEDEPLOY_TEST_POSTGRES_DSN is not set; skipping PostgreSQL integration tests")
	}
	return dsn
}

// newTestStore creates an isolated schema and returns a store bound to it.
// The schema is dropped on cleanup, so tests never touch existing tables.
func newTestStore(t *testing.T) (*PostgresStore, context.Context, string) {
	t.Helper()
	dsn := testDSN(t)
	ctx := context.Background()

	adminCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test dsn: %v", err)
	}
	admin, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		t.Fatalf("connect admin pool: %v", err)
	}
	schema := fmt.Sprintf("arvedeploy_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, fmt.Sprintf(`CREATE SCHEMA "%s"`, schema)); err != nil {
		admin.Close()
		t.Fatalf("create test schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), fmt.Sprintf(`DROP SCHEMA IF EXISTS "%s" CASCADE`, schema))
		admin.Close()
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test dsn: %v", err)
	}
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect test pool: %v", err)
	}
	t.Cleanup(pool.Close)

	return &PostgresStore{pool: pool}, ctx, schema
}

func migrationFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "migrations", "*.sql"))
	if err != nil {
		t.Fatalf("glob migrations: %v", err)
	}
	sort.Strings(files)
	if len(files) == 0 {
		t.Fatal("no migration files found")
	}
	return files
}

func migrationVersion(name string) int {
	var v int
	if _, err := fmt.Sscanf(name, "%d_", &v); err != nil {
		return 0
	}
	return v
}

// applyMigrations runs migration files in order. from/to are inclusive version
// bounds; to=0 means "through the newest migration".
func applyMigrations(t *testing.T, ctx context.Context, pool *pgxpool.Pool, from, to int) {
	t.Helper()
	for _, file := range migrationFiles(t) {
		v := migrationVersion(filepath.Base(file))
		if v < from || (to > 0 && v > to) {
			continue
		}
		sqlBytes, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if _, err := pool.Exec(ctx, string(sqlBytes), pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatalf("apply %s: %v", file, err)
		}
	}
}

func seedProject(t *testing.T, ctx context.Context, s *PostgresStore, id, slug string) *models.Project {
	t.Helper()
	p := &models.Project{
		ID:                id,
		Name:              slug,
		Slug:              slug,
		Branch:            "main",
		Preset:            models.PresetReactStatic,
		Status:            "created",
		HealthCheckPath:   "/",
		HealthCheckStatus: 200,
		RetentionCount:    3,
	}
	if err := s.CreateProject(ctx, p); err != nil {
		t.Fatalf("create project %s: %v", id, err)
	}
	return p
}

func TestPostgresMigrationsFromEmptyAndUpgrade(t *testing.T) {
	_, ctx, _ := newTestStore(t)
	dsn := testDSN(t)

	// Apply only the initial schema, seed a project that uses a repository row,
	// then run the remaining migrations to exercise the real upgrade path.
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("arvedeploy_upgrade_%d", time.Now().UnixNano())
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := admin.Exec(ctx, fmt.Sprintf(`CREATE SCHEMA "%s"`, schema)); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), fmt.Sprintf(`DROP SCHEMA IF EXISTS "%s" CASCADE`, schema))

	upCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if upCfg.ConnConfig.RuntimeParams == nil {
		upCfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	upCfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, upCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	applyMigrations(t, ctx, pool, 1, 1)
	if _, err := pool.Exec(ctx, `INSERT INTO repositories (id, provider, owner, name) VALUES ('repo1', 'github', 'acme', 'site')`); err != nil {
		t.Fatalf("seed repository: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO projects (id, name, slug, repository_id, preset) VALUES ('p1', 'Site', 'site', 'repo1', 'react-static')`); err != nil {
		t.Fatalf("seed project: %v", err)
	}

	applyMigrations(t, ctx, pool, 2, 0)

	var versions int
	if err := pool.QueryRow(ctx, `SELECT COUNT(DISTINCT version) FROM schema_migrations`).Scan(&versions); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if versions < 4 {
		t.Fatalf("expected at least 4 applied migrations, got %d", versions)
	}

	var repoFullName, outputDir, buildTarget string
	if err := pool.QueryRow(ctx, `SELECT repo_full_name, output_dir, build_target FROM projects WHERE id = 'p1'`).
		Scan(&repoFullName, &outputDir, &buildTarget); err != nil {
		t.Fatalf("read upgraded project: %v", err)
	}
	if repoFullName != "acme/site" {
		t.Fatalf("repo_full_name backfill = %q, want acme/site", repoFullName)
	}
	if outputDir != "" || buildTarget != "" {
		t.Fatalf("new build columns should default empty, got %q/%q", outputDir, buildTarget)
	}

	for _, table := range []string{"sessions", "github_connections"} {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil {
			t.Fatalf("check table %s: %v", table, err)
		}
		if !exists {
			t.Fatalf("expected table %s to exist after migrations", table)
		}
	}
}

func TestPostgresTenantScoping(t *testing.T) {
	s, ctx, _ := newTestStore(t)
	applyMigrations(t, ctx, s.pool, 1, 0)

	u1 := &models.User{ID: "u1", Email: "u1@example.com", PasswordHash: "hash", Status: "active"}
	u2 := &models.User{ID: "u2", Email: "u2@example.com", PasswordHash: "hash", Status: "active"}
	for _, u := range []*models.User{u1, u2} {
		if err := s.CreateUser(ctx, u); err != nil {
			t.Fatalf("create user %s: %v", u.ID, err)
		}
	}
	if err := s.AddMembership(ctx, &models.Membership{ID: "m1", UserID: "u1", Role: models.RoleOwner, ScopeType: "project", ScopeID: "p1"}); err != nil {
		t.Fatalf("add membership: %v", err)
	}

	p1 := seedProject(t, ctx, s, "p1", "p1")
	p2 := seedProject(t, ctx, s, "p2", "p2")
	if p1.ID == p2.ID {
		t.Fatal("projects must be distinct")
	}

	for _, d := range []*models.Domain{
		{ID: "d1", ProjectID: "p1", Hostname: "one.example.com", TLSStatus: "pending", VerificationStatus: "unverified"},
		{ID: "d2", ProjectID: "p2", Hostname: "two.example.com", TLSStatus: "pending", VerificationStatus: "unverified"},
	} {
		if err := s.CreateDomain(ctx, d); err != nil {
			t.Fatalf("create domain %s: %v", d.ID, err)
		}
	}
	domains, err := s.ListDomains(ctx, "p1")
	if err != nil {
		t.Fatalf("list domains: %v", err)
	}
	if len(domains) != 1 || domains[0].ID != "d1" {
		t.Fatalf("ListDomains(p1) leaked or missed rows: %+v", domains)
	}
	if err := s.DeleteDomain(ctx, "p1", "d2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant DeleteDomain must fail with ErrNotFound, got %v", err)
	}

	for _, r := range []*models.Release{
		{ID: "r1", ProjectID: "p1", ArtifactPath: "/releases/p1/r1", ManifestJSON: `{"preset":"react-static"}`, HealthStatus: "healthy"},
		{ID: "r2", ProjectID: "p2", ArtifactPath: "/releases/p2/r2", ManifestJSON: `{"preset":"react-static"}`, HealthStatus: "healthy"},
	} {
		if err := s.CreateRelease(ctx, r); err != nil {
			t.Fatalf("create release %s: %v", r.ID, err)
		}
	}
	if err := s.SetActiveRelease(ctx, "p1", "r1"); err != nil {
		t.Fatalf("activate p1/r1: %v", err)
	}
	// A release from another project must never become active.
	if err := s.SetActiveRelease(ctx, "p1", "r2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant SetActiveRelease must fail with ErrNotFound, got %v", err)
	}
	active, err := s.GetActiveRelease(ctx, "p1")
	if err != nil || active.ID != "r1" {
		t.Fatalf("active release changed after rejected switch: %+v err=%v", active, err)
	}

	dep1 := &models.Deployment{ID: "dep1", ProjectID: "p1", CommitSHA: "aaaa", ArtifactDigest: "d1", Status: models.StatusQueued, TriggerType: "manual", DeliveryID: "del1", StartedAt: time.Now().UTC()}
	dep2 := &models.Deployment{ID: "dep2", ProjectID: "p2", CommitSHA: "bbbb", ArtifactDigest: "d2", Status: models.StatusQueued, TriggerType: "manual", DeliveryID: "del2", StartedAt: time.Now().UTC()}
	for _, d := range []*models.Deployment{dep1, dep2} {
		if err := s.CreateDeployment(ctx, d); err != nil {
			t.Fatalf("create deployment %s: %v", d.ID, err)
		}
	}
	deps, err := s.ListDeployments(ctx, "p1")
	if err != nil || len(deps) != 1 || deps[0].ID != "dep1" {
		t.Fatalf("ListDeployments(p1) leaked or missed rows: %+v err=%v", deps, err)
	}
	if _, err := s.GetDeploymentByDeliveryID(ctx, "p1", "del2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant delivery lookup must fail, got %v", err)
	}

	for _, ev := range []*models.EnvVar{
		{ID: "ev1", ProjectID: "p1", Key: "TOKEN", Scope: "runtime", Ciphertext: []byte{1}, KeyVersion: 1},
		{ID: "ev2", ProjectID: "p2", Key: "TOKEN", Scope: "runtime", Ciphertext: []byte{2}, KeyVersion: 1},
	} {
		if err := s.UpsertEnvVar(ctx, ev); err != nil {
			t.Fatalf("upsert env %s: %v", ev.ID, err)
		}
	}
	envs, err := s.ListEnvVars(ctx, "p1")
	if err != nil || len(envs) != 1 || envs[0].ID != "ev1" {
		t.Fatalf("ListEnvVars(p1) leaked or missed rows: %+v err=%v", envs, err)
	}
	if err := s.DeleteEnvVar(ctx, "p1", "TOKEN", "runtime"); err != nil {
		t.Fatalf("delete own env: %v", err)
	}
	if err := s.DeleteEnvVar(ctx, "p1", "TOKEN", "runtime"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleting a missing/other tenant env must fail, got %v", err)
	}

	// Foreign keys must reject a domain for a non-existent project.
	if err := s.CreateDomain(ctx, &models.Domain{ID: "d3", ProjectID: "missing", Hostname: "three.example.com", TLSStatus: "pending", VerificationStatus: "unverified"}); err == nil {
		t.Fatal("expected foreign key violation for unknown project")
	}
	// Duplicate slugs must be rejected.
	if err := s.CreateProject(ctx, &models.Project{ID: "p3", Name: "dup", Slug: "p1", Branch: "main", Preset: models.PresetReactStatic, Status: "created", HealthCheckPath: "/", HealthCheckStatus: 200, RetentionCount: 3}); err == nil {
		t.Fatal("expected duplicate slug error")
	}
}

func TestPostgresSessionPersistence(t *testing.T) {
	s, ctx, _ := newTestStore(t)
	applyMigrations(t, ctx, s.pool, 1, 0)

	u := &models.User{ID: "u1", Email: "s@example.com", PasswordHash: "hash", Status: "active"}
	if err := s.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	sess := &models.Session{TokenHash: "hash-1", UserID: "u1", CSRFToken: "csrf", ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	if err := s.CreateSession(ctx, sess); err != nil {
		t.Fatalf("create session: %v", err)
	}
	got, err := s.GetSession(ctx, "hash-1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if got.UserID != "u1" || got.CSRFToken != "csrf" {
		t.Fatalf("session round-trip mismatch: %+v", got)
	}
	if err := s.CreateSession(ctx, sess); err == nil {
		t.Fatal("expected duplicate session token to be rejected")
	}
	if err := s.DeleteSession(ctx, "hash-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSession(ctx, "hash-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted session still readable: %v", err)
	}

	expired := &models.Session{TokenHash: "hash-2", UserID: "u1", CSRFToken: "csrf2", ExpiresAt: now.Add(-time.Hour), CreatedAt: now.Add(-2 * time.Hour)}
	if err := s.CreateSession(ctx, expired); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteExpiredSessions(ctx, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSession(ctx, "hash-2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired session was not deleted: %v", err)
	}
}

func TestPostgresGitHubConnection(t *testing.T) {
	s, ctx, _ := newTestStore(t)
	applyMigrations(t, ctx, s.pool, 1, 0)

	if _, err := s.GetGitHubConnection(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected no connection initially, got %v", err)
	}
	c := &models.GitHubConnection{Account: "octocat", TokenCiphertext: []byte{0xde, 0xad, 0xbe, 0xef}, KeyVersion: 2}
	if err := s.SaveGitHubConnection(ctx, c); err != nil {
		t.Fatalf("save connection: %v", err)
	}
	got, err := s.GetGitHubConnection(ctx)
	if err != nil {
		t.Fatalf("get connection: %v", err)
	}
	if got.Account != "octocat" || got.KeyVersion != 2 || string(got.TokenCiphertext) != string(c.TokenCiphertext) {
		t.Fatalf("connection round-trip mismatch: %+v", got)
	}
	// Upsert must keep a single default row.
	c.Account = "octocat2"
	c.TokenCiphertext = []byte{1}
	if err := s.SaveGitHubConnection(ctx, c); err != nil {
		t.Fatalf("update connection: %v", err)
	}
	got, err = s.GetGitHubConnection(ctx)
	if err != nil || got.Account != "octocat2" || string(got.TokenCiphertext) != "\x01" {
		t.Fatalf("connection update mismatch: %+v err=%v", got, err)
	}
	if err := s.DeleteGitHubConnection(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetGitHubConnection(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("connection not deleted: %v", err)
	}
}

func TestPostgresJobLeaseAndRecovery(t *testing.T) {
	s, ctx, _ := newTestStore(t)
	applyMigrations(t, ctx, s.pool, 1, 0)

	seedProject(t, ctx, s, "p1", "p1")
	seedProject(t, ctx, s, "p2", "p2")

	newDeployment := func(id, projectID string) *models.Deployment {
		d := &models.Deployment{ID: id, ProjectID: projectID, CommitSHA: "sha-" + id, ArtifactDigest: "digest-" + id, Status: models.StatusQueued, TriggerType: "manual", StartedAt: time.Now().UTC()}
		if err := s.CreateDeployment(ctx, d); err != nil {
			t.Fatalf("create deployment %s: %v", id, err)
		}
		return d
	}
	newJob := func(id, projectID, deploymentID string, created time.Time) *models.Job {
		j := &models.Job{ID: id, ProjectID: projectID, DeploymentID: deploymentID, Status: "pending", Attempts: 0, MaxAttempts: 3, CreatedAt: created, UpdatedAt: created}
		if err := s.EnqueueJob(ctx, j); err != nil {
			t.Fatalf("enqueue job %s: %v", id, err)
		}
		return j
	}

	newDeployment("dep1", "p1")
	newDeployment("dep2", "p1")
	newDeployment("dep3", "p2")
	now := time.Now().UTC()
	newJob("j1", "p1", "dep1", now)
	newJob("j2", "p1", "dep2", now.Add(time.Second))
	newJob("j3", "p2", "dep3", now.Add(2*time.Second))

	j1, err := s.AcquireNextJob(ctx, "worker-1")
	if err != nil || j1.ID != "j1" || j1.Attempts != 1 || j1.LeaseOwner != "worker-1" {
		t.Fatalf("first acquire = %+v err=%v", j1, err)
	}
	// A different project can run concurrently, so the next acquire returns j3
	// rather than j2 (which shares p1 with the running j1).
	j3, err := s.AcquireNextJob(ctx, "worker-2")
	if err != nil || j3.ID != "j3" {
		t.Fatalf("expected p2 job to be acquirable, got %+v err=%v", j3, err)
	}
	// No eligible job remains: j2 is blocked by the running j1.
	if _, err := s.AcquireNextJob(ctx, "worker-2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected same-project job to be blocked, got %v", err)
	}

	if err := s.CompleteJob(ctx, "j1", "completed"); err != nil {
		t.Fatal(err)
	}
	j2, err := s.AcquireNextJob(ctx, "worker-3")
	if err != nil || j2.ID != "j2" || j2.Attempts != 1 {
		t.Fatalf("expected j2 after j1 completed, got %+v err=%v", j2, err)
	}

	// Simulate a worker crash: the lease expires and the job is recovered.
	if _, err := s.pool.Exec(ctx, `UPDATE jobs SET lease_expires_at = NOW() - INTERVAL '1 minute' WHERE id = 'j2'`); err != nil {
		t.Fatal(err)
	}
	j2, err = s.AcquireNextJob(ctx, "worker-4")
	if err != nil || j2.ID != "j2" || j2.Attempts != 2 {
		t.Fatalf("expected expired j2 to be recovered with attempts=2, got %+v err=%v", j2, err)
	}

	// Exhaust attempts: the next expiry must dead-letter the job and fail the
	// deployment instead of leaving it running forever.
	if _, err := s.pool.Exec(ctx, `UPDATE jobs SET max_attempts = 2, lease_expires_at = NOW() - INTERVAL '1 minute' WHERE id = 'j2'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcquireNextJob(ctx, "worker-5"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dead-lettered job must not be reacquired, got %v", err)
	}
	dep, err := s.GetDeployment(ctx, "dep2")
	if err != nil {
		t.Fatal(err)
	}
	if dep.Status != models.StatusFailed {
		t.Fatalf("deployment status = %s, want FAILED after exhausted lease", dep.Status)
	}
	var status string
	if err := s.pool.QueryRow(ctx, `SELECT status FROM jobs WHERE id = 'j2'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "dead_letter" {
		t.Fatalf("job status = %s, want dead_letter", status)
	}
}

func TestPostgresSetActiveReleaseIsAtomic(t *testing.T) {
	s, ctx, _ := newTestStore(t)
	applyMigrations(t, ctx, s.pool, 1, 0)
	seedProject(t, ctx, s, "p1", "p1")
	for _, r := range []*models.Release{
		{ID: "r1", ProjectID: "p1", ArtifactPath: "/r1", ManifestJSON: `{}`, HealthStatus: "healthy"},
		{ID: "r2", ProjectID: "p1", ArtifactPath: "/r2", ManifestJSON: `{}`, HealthStatus: "healthy"},
	} {
		if err := s.CreateRelease(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetActiveRelease(ctx, "p1", "r1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetActiveRelease(ctx, "p1", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	active, err := s.GetActiveRelease(ctx, "p1")
	if err != nil || active.ID != "r1" {
		t.Fatalf("failed switch must leave r1 active, got %+v err=%v", active, err)
	}
	var count int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM releases WHERE project_id = 'p1' AND is_active`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected exactly one active release, got %d", count)
	}
}

func TestPostgresDatabaseFailureIsReported(t *testing.T) {
	s, ctx, _ := newTestStore(t)
	applyMigrations(t, ctx, s.pool, 1, 0)
	if _, err := s.CountUsers(ctx); err != nil {
		t.Fatalf("healthy database returned an error: %v", err)
	}
	s.pool.Close()
	// A closed/broken pool must surface an error instead of being swallowed.
	if _, err := s.CountUsers(ctx); err == nil {
		t.Fatal("expected an error after the pool was closed")
	}
}
