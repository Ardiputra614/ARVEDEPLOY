package worker

import (
	"context"
	"errors"
	"fmt"

	"github.com/arvedeploy/arvedeploy/internal/models"
	"github.com/arvedeploy/arvedeploy/internal/runtime"
	"github.com/arvedeploy/arvedeploy/internal/store"
)

// ReconcileActive makes sure every project's active native release is running
// and that traffic points at it. Release processes run as transient systemd
// units (or child processes), which do not survive a host reboot or a worker
// restart, so this runs at worker start and periodically afterwards.
// It returns the number of releases that had to be (re)started.
func (w *Worker) ReconcileActive(ctx context.Context) (int, error) {
	projects, err := w.Store.ListProjects(ctx)
	if err != nil {
		return 0, err
	}
	restarted := 0
	var errs []error
	for i := range projects {
		proj := &projects[i]
		if proj.Status == "archived" || proj.Status == "paused" || !proj.Preset.IsNative() {
			continue
		}
		rel, err := w.Store.GetActiveRelease(ctx, proj.ID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", proj.ID, err))
			continue
		}
		if w.Runtime.IsProcessRunning(proj.ID, rel.ID) {
			continue
		}
		if err := w.restartActive(ctx, proj, rel); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", proj.ID, err))
			continue
		}
		restarted++
	}
	return restarted, errors.Join(errs...)
}

func (w *Worker) restartActive(ctx context.Context, proj *models.Project, rel *models.Release) error {
	entrypoint := runtime.ParseManifestEntrypoint(rel.ManifestJSON)
	if entrypoint == "" {
		detected, err := runtime.DetectEntrypoint(rel.ArtifactPath)
		if err != nil {
			return fmt.Errorf("detect entrypoint: %w", err)
		}
		entrypoint = detected
	}
	env, err := w.runtimeEnv(ctx, proj.ID)
	if err != nil {
		return fmt.Errorf("load runtime environment: %w", err)
	}
	state, err := w.Runtime.EnsureProcess(ctx, proj.ID, rel.ID, rel.ArtifactPath, entrypoint, env)
	if err != nil {
		return fmt.Errorf("start active release: %w", err)
	}
	if state.Port != rel.Port {
		rel.Port = state.Port
		if err := w.Store.UpdateRelease(ctx, rel); err != nil {
			return fmt.Errorf("persist release port: %w", err)
		}
	}
	if w.Health != nil {
		if err := w.Health.Check(ctx, proj, rel); err != nil {
			return fmt.Errorf("restarted release is unhealthy: %w", err)
		}
	}
	// A rollback or deploy may have changed the active release while this
	// restart was in flight. Re-check before touching traffic, otherwise this
	// restart would point nginx back at the old release after it was stopped.
	unlock, err := w.Store.LockProjectTraffic(ctx, proj.ID)
	if err != nil {
		return fmt.Errorf("lock project traffic: %w", err)
	}
	defer unlock()
	current, err := w.Store.GetActiveRelease(ctx, proj.ID)
	if err != nil {
		return fmt.Errorf("check active release: %w", err)
	}
	if current.ID != rel.ID {
		if err := w.Runtime.StopReleaseProcess(proj.ID, rel.ID); err != nil && w.Logger != nil {
			w.Logger.Warn("stop superseded restart", "project", proj.ID, "release", rel.ID, "error", err)
		}
		return nil
	}
	// Always re-apply traffic: the port may have changed, and nginx config may
	// be missing after a restore.
	if err := w.Switcher.Switch(ctx, proj, rel); err != nil {
		return fmt.Errorf("re-apply traffic: %w", err)
	}
	if w.Logger != nil {
		w.Logger.Info("restarted active release", "project", proj.ID, "release", rel.ID, "port", state.Port)
	}
	return nil
}
