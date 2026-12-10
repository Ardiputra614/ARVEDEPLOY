package rbac

import (
	"errors"

	"github.com/arvedeploy/arvedeploy/internal/models"
)

var ErrForbidden = errors.New("forbidden: insufficient permissions")

type Permission string

const (
	PermServerManage     Permission = "server:manage"
	PermProjectCreate    Permission = "project:create"
	PermProjectRead      Permission = "project:read"
	PermProjectUpdate    Permission = "project:update"
	PermDeployTrigger    Permission = "deploy:trigger"
	PermDeployRollback   Permission = "deploy:rollback"
	PermDomainManage     Permission = "domain:manage"
	PermEnvManage        Permission = "env:manage"
	PermEnvReadMasked    Permission = "env:read_masked"
	PermMonitoringRead   Permission = "monitoring:read"
	PermAuditRead        Permission = "audit:read"
	PermMembershipManage Permission = "membership:manage"
)

var rolePermissions = map[models.RoleName]map[Permission]bool{
	models.RoleOwner: {
		PermServerManage: true, PermProjectCreate: true, PermProjectRead: true,
		PermProjectUpdate: true, PermDeployTrigger: true, PermDeployRollback: true,
		PermDomainManage: true, PermEnvManage: true, PermEnvReadMasked: true,
		PermMonitoringRead: true, PermAuditRead: true, PermMembershipManage: true,
	},
	models.RoleAdmin: {
		PermProjectCreate: true, PermProjectRead: true, PermProjectUpdate: true,
		PermDeployTrigger: true, PermDeployRollback: true, PermDomainManage: true,
		PermEnvManage: true, PermEnvReadMasked: true, PermMonitoringRead: true,
		PermAuditRead: true,
	},
	models.RoleDeveloper: {
		PermProjectRead: true, PermDeployTrigger: true, PermEnvReadMasked: true,
		PermMonitoringRead: true,
	},
	models.RoleViewer: {
		PermProjectRead: true, PermEnvReadMasked: true, PermMonitoringRead: true,
	},
}

// Authorize checks if the user's memberships grant the requested permission on the target scope.
// Project-scoped memberships never grant access to other projects or global server management.
func Authorize(memberships []models.Membership, perm Permission, projectID string) error {
	for _, m := range memberships {
		perms, ok := rolePermissions[m.Role]
		if !ok || !perms[perm] {
			continue
		}
		if m.ScopeType == "global" {
			return nil
		}
		if m.ScopeType == "project" && projectID != "" && m.ScopeID == projectID {
			return nil
		}
	}
	return ErrForbidden
}
