package store

import (
	"context"
	"sort"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/models"
)

func (m *MemoryStore) GetUserByGitHubID(_ context.Context, githubID int64) (*models.User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if githubID == 0 {
		return nil, ErrNotFound
	}
	for _, u := range m.users {
		if u.GitHubID == githubID {
			cp := u
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (m *MemoryStore) ListProjectsByRepoBranch(_ context.Context, repoFullName, branch string) ([]models.Project, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []models.Project
	for _, p := range m.projects {
		if p.RepoFullName == repoFullName && p.Branch == branch && p.Status != "archived" && p.Status != "paused" {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *MemoryStore) SaveGitHubInstallation(_ context.Context, inst *models.GitHubInstallation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	if existing, ok := m.installations[inst.ID]; ok {
		inst.CreatedAt = existing.CreatedAt
		if inst.CreatedBy == "" {
			inst.CreatedBy = existing.CreatedBy
		}
	} else {
		inst.CreatedAt = now
	}
	inst.UpdatedAt = now
	m.installations[inst.ID] = *inst
	return nil
}

func (m *MemoryStore) GetGitHubInstallation(_ context.Context, id int64) (*models.GitHubInstallation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	inst, ok := m.installations[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &inst, nil
}

func (m *MemoryStore) ListGitHubInstallations(_ context.Context) ([]models.GitHubInstallation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]models.GitHubInstallation, 0, len(m.installations))
	for _, inst := range m.installations {
		out = append(out, inst)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *MemoryStore) DeleteGitHubInstallation(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.installations, id)
	return nil
}

func (m *MemoryStore) CreateAuthFlow(_ context.Context, f *models.AuthFlow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.authFlows[f.IDHash]; exists {
		return ErrDuplicate
	}
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Now().UTC()
	}
	cp := *f
	cp.Payload = append([]byte(nil), f.Payload...)
	m.authFlows[f.IDHash] = cp
	return nil
}

func (m *MemoryStore) GetAuthFlow(_ context.Context, idHash, kind string) (*models.AuthFlow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	f, ok := m.authFlows[idHash]
	if !ok || f.Kind != kind || !time.Now().UTC().Before(f.ExpiresAt) {
		return nil, ErrNotFound
	}
	cp := f
	cp.Payload = append([]byte(nil), f.Payload...)
	return &cp, nil
}

func (m *MemoryStore) ConsumeAuthFlow(_ context.Context, idHash, kind string) (*models.AuthFlow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.authFlows[idHash]
	if !ok || f.Kind != kind {
		return nil, ErrNotFound
	}
	delete(m.authFlows, idHash)
	if !time.Now().UTC().Before(f.ExpiresAt) {
		return nil, ErrNotFound
	}
	return &f, nil
}

func (m *MemoryStore) DeleteExpiredAuthFlows(_ context.Context, before time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, f := range m.authFlows {
		if f.ExpiresAt.Before(before) {
			delete(m.authFlows, k)
		}
	}
	return nil
}

func (m *MemoryStore) CountPendingJobs(_ context.Context, projectID string) (int, int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	project, total := 0, 0
	for _, j := range m.jobs {
		if j.Status != "pending" {
			continue
		}
		total++
		if j.ProjectID == projectID {
			project++
		}
	}
	return project, total, nil
}

func (m *MemoryStore) SupersedeQueuedDeployments(_ context.Context, projectID, keepDeploymentID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	n := 0
	for id, j := range m.jobs {
		if j.ProjectID != projectID || j.Status != "pending" || j.DeploymentID == keepDeploymentID {
			continue
		}
		dep, ok := m.deployments[j.DeploymentID]
		if !ok || dep.Status != models.StatusQueued {
			continue
		}
		j.Status = "completed"
		j.UpdatedAt = now
		m.jobs[id] = j
		dep.Status = models.StatusSuperseded
		dep.ErrorMessage = "superseded by a newer push"
		dep.FinishedAt = &now
		m.deployments[dep.ID] = dep
		n++
	}
	return n, nil
}
