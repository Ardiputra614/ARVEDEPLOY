package api

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/crypto"
	"github.com/arvedeploy/arvedeploy/internal/models"
	"github.com/arvedeploy/arvedeploy/internal/nginx"
	"github.com/arvedeploy/arvedeploy/internal/store"
)

var errQueueFull = errors.New("build queue is full; try again after the running deployments finish")

// checkQueueCapacity enforces ARVEDEPLOY_MAX_QUEUED_JOBS (all projects) and,
// when perProject is true, ARVEDEPLOY_MAX_QUEUED_PER_PROJECT. Zero disables a
// limit.
func (s *Server) checkQueueCapacity(ctx context.Context, projectID string, perProject bool) error {
	if s.Cfg.MaxQueuedJobs == 0 && (!perProject || s.Cfg.MaxQueuedPerProject == 0) {
		return nil
	}
	project, total, err := s.Store.CountPendingJobs(ctx, projectID)
	if err != nil {
		return err
	}
	if s.Cfg.MaxQueuedJobs > 0 && total >= s.Cfg.MaxQueuedJobs {
		return errQueueFull
	}
	if perProject && s.Cfg.MaxQueuedPerProject > 0 && project >= s.Cfg.MaxQueuedPerProject {
		return fmt.Errorf("project already has %d queued deployments; wait for them to finish", project)
	}
	return nil
}

// projectInstallation validates or resolves the GitHub App installation for a
// project repository. Zero is returned when the GitHub App is not in use.
func (s *Server) projectInstallation(ctx context.Context, repoFullName string, requested int64) (int64, error) {
	if requested < 0 {
		return 0, errors.New("invalid github_installation_id")
	}
	if requested > 0 {
		if s.GitHubApp == nil {
			return 0, errors.New("github_installation_id requires the GitHub App to be configured")
		}
		if repoFullName == "" {
			return 0, errors.New("github_installation_id requires repo_full_name")
		}
		if _, err := s.Store.GetGitHubInstallation(ctx, requested); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return 0, errors.New("GitHub App installation is not linked to ARVEDEPLOY")
			}
			return 0, err
		}
		return requested, nil
	}
	return s.resolveInstallationForRepo(ctx, repoFullName), nil
}

// assignAppsDomain gives a new project <slug>.<ARVEDEPLOY_APPS_DOMAIN> so it is
// reachable right after its first deployment, like a preview URL.
func (s *Server) assignAppsDomain(ctx context.Context, p *models.Project) {
	if s.Cfg.AppsDomain == "" {
		return
	}
	hostname := p.Slug + "." + s.Cfg.AppsDomain
	if err := nginx.ValidateHostname(hostname); err != nil {
		s.Logger.Warn("apps domain hostname is invalid", "hostname", hostname, "error", err)
		return
	}
	idHex, _ := crypto.RandomHex(8)
	dom := &models.Domain{
		ID:                 "dom_" + idHex,
		ProjectID:          p.ID,
		Hostname:           hostname,
		TLSStatus:          "pending",
		VerificationStatus: "verified",
		CreatedAt:          time.Now().UTC(),
	}
	if err := s.Store.CreateDomain(ctx, dom); err != nil {
		s.Logger.Warn("could not assign apps domain", "hostname", hostname, "error", err)
		return
	}
	_ = s.Store.RecordAudit(ctx, &models.AuditLog{
		ID: "aud_" + idHex, ActorID: "system", Action: "domain.create",
		ResourceType: "domain", ResourceID: dom.ID, MetadataJSON: fmt.Sprintf(`{"hostname":%q,"auto":true}`, hostname), CreatedAt: dom.CreatedAt,
	})
}
