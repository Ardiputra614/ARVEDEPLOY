package store

import (
	"fmt"
	"testing"

	"github.com/arvedeploy/arvedeploy/internal/models"
)

// Every preset the API accepts must also pass the projects.preset CHECK
// constraint, including after the migrations are re-applied (the installer
// re-runs all of them on upgrade). A missing entry made Laravel project
// creation fail with 500 on PostgreSQL while memory-store tests passed.
func TestPostgresAcceptsEveryPreset(t *testing.T) {
	s, ctx, _ := newTestStore(t)
	applyMigrations(t, ctx, s.pool, 1, 0)
	applyMigrations(t, ctx, s.pool, 1, 0)
	for i, preset := range models.AllPresets {
		if !preset.Valid() {
			t.Fatalf("%s is listed but not valid", preset)
		}
		p := &models.Project{
			ID: fmt.Sprintf("p%d", i), Name: string(preset), Slug: fmt.Sprintf("s%d", i), Branch: "main",
			Preset: preset, Status: "created", HealthCheckPath: "/", HealthCheckStatus: 200, RetentionCount: 3,
		}
		if err := s.CreateProject(ctx, p); err != nil {
			t.Errorf("create %s project: %v", preset, err)
		}
	}
}
