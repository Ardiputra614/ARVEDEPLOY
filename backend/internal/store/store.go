package store

import (
	"context"
	"errors"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/models"
)

var (
	ErrNotFound      = errors.New("record not found")
	ErrDuplicate     = errors.New("duplicate record")
	ErrProjectLocked = errors.New("project already has an active deployment job")
)

type Store interface {
	// Users & RBAC
	GetUserByEmail(ctx context.Context, email string) (*models.User, error)
	GetUserByID(ctx context.Context, id string) (*models.User, error)
	GetUserByGitHubID(ctx context.Context, githubID int64) (*models.User, error)
	CreateUser(ctx context.Context, u *models.User) error
	CountUsers(ctx context.Context) (int, error)
	ListMemberships(ctx context.Context, userID string) ([]models.Membership, error)
	AddMembership(ctx context.Context, m *models.Membership) error

	// Sessions (server-side, restart-safe)
	CreateSession(ctx context.Context, s *models.Session) error
	GetSession(ctx context.Context, tokenHash string) (*models.Session, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteExpiredSessions(ctx context.Context, before time.Time) error

	// Projects
	ListProjects(ctx context.Context) ([]models.Project, error)
	GetProject(ctx context.Context, id string) (*models.Project, error)
	FindProjectByRepoBranch(ctx context.Context, repoFullName, branch string) (*models.Project, error)
	// ListProjectsByRepoBranch returns every deployable (not archived/paused)
	// project tracking repo+branch, so one push can deploy several projects.
	ListProjectsByRepoBranch(ctx context.Context, repoFullName, branch string) ([]models.Project, error)
	CreateProject(ctx context.Context, p *models.Project) error
	UpdateProject(ctx context.Context, p *models.Project) error

	// GitHub connection (token encrypted with the control-plane master key)
	SaveGitHubConnection(ctx context.Context, c *models.GitHubConnection) error
	GetGitHubConnection(ctx context.Context) (*models.GitHubConnection, error)
	DeleteGitHubConnection(ctx context.Context) error

	// GitHub App installations
	SaveGitHubInstallation(ctx context.Context, inst *models.GitHubInstallation) error
	GetGitHubInstallation(ctx context.Context, id int64) (*models.GitHubInstallation, error)
	ListGitHubInstallations(ctx context.Context) ([]models.GitHubInstallation, error)
	DeleteGitHubInstallation(ctx context.Context, id int64) error

	// Single-use auth flow state (OAuth state, device codes, install state)
	CreateAuthFlow(ctx context.Context, f *models.AuthFlow) error
	GetAuthFlow(ctx context.Context, idHash, kind string) (*models.AuthFlow, error)
	// ConsumeAuthFlow atomically deletes and returns an unexpired flow.
	ConsumeAuthFlow(ctx context.Context, idHash, kind string) (*models.AuthFlow, error)
	DeleteExpiredAuthFlows(ctx context.Context, before time.Time) error

	// Domains
	ListDomains(ctx context.Context, projectID string) ([]models.Domain, error)
	CreateDomain(ctx context.Context, d *models.Domain) error
	UpdateDomain(ctx context.Context, d *models.Domain) error
	DeleteDomain(ctx context.Context, projectID, domainID string) error

	// Deployments, Releases & Logs
	CreateDeployment(ctx context.Context, d *models.Deployment) error
	GetDeployment(ctx context.Context, id string) (*models.Deployment, error)
	GetDeploymentByDeliveryID(ctx context.Context, projectID, deliveryID string) (*models.Deployment, error)
	ListDeployments(ctx context.Context, projectID string) ([]models.Deployment, error)
	UpdateDeployment(ctx context.Context, d *models.Deployment) error
	AppendDeploymentLog(ctx context.Context, log *models.DeploymentLog) error
	ListDeploymentLogs(ctx context.Context, deploymentID string, afterSeq int64) ([]models.DeploymentLog, error)

	CreateRelease(ctx context.Context, r *models.Release) error
	UpdateRelease(ctx context.Context, r *models.Release) error
	GetRelease(ctx context.Context, id string) (*models.Release, error)
	GetActiveRelease(ctx context.Context, projectID string) (*models.Release, error)
	SetActiveRelease(ctx context.Context, projectID, releaseID string) error
	// LockProjectTraffic serialises changes to a project's live traffic and
	// active release across the API and worker processes (deploy switch,
	// rollback, restart after reboot, domain/TLS re-apply). The returned
	// function releases the lock and is safe to call more than once.
	LockProjectTraffic(ctx context.Context, projectID string) (func(), error)
	ListReleases(ctx context.Context, projectID string) ([]models.Release, error)

	// Env Vars (encrypted at rest)
	ListEnvVars(ctx context.Context, projectID string) ([]models.EnvVar, error)
	UpsertEnvVar(ctx context.Context, ev *models.EnvVar) error
	DeleteEnvVar(ctx context.Context, projectID, key, scope string) error

	// Jobs (durable queue)
	EnqueueJob(ctx context.Context, j *models.Job) error
	// CountPendingJobs returns the pending jobs of one project and of all
	// projects, used to bound the build queue.
	CountPendingJobs(ctx context.Context, projectID string) (project int, total int, err error)
	// SupersedeQueuedDeployments marks the project's still-queued deployments
	// (other than keepDeploymentID) as SUPERSEDED and cancels their pending
	// jobs, so a burst of pushes builds only the newest commit.
	SupersedeQueuedDeployments(ctx context.Context, projectID, keepDeploymentID string) (int, error)
	AcquireNextJob(ctx context.Context, workerID string) (*models.Job, error)
	CompleteJob(ctx context.Context, jobID, status string) error

	// Audit, Monitoring, Notifications
	RecordAudit(ctx context.Context, a *models.AuditLog) error
	ListAuditLogs(ctx context.Context, limit int) ([]models.AuditLog, error)
	AddNotification(ctx context.Context, n *models.Notification) error
	ListNotifications(ctx context.Context, limit int) ([]models.Notification, error)
	RecordMonitoringSample(ctx context.Context, s *models.MonitoringSample) error
	ListMonitoringSamples(ctx context.Context, projectID string, limit int) ([]models.MonitoringSample, error)
}
