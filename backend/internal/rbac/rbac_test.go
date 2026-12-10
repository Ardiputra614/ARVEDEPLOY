package rbac

import (
	"errors"
	"testing"

	"github.com/arvedeploy/arvedeploy/internal/models"
)

func TestCrossProjectIsolation(t *testing.T) {
	memberships := []models.Membership{
		{UserID: "u1", Role: models.RoleAdmin, ScopeType: "project", ScopeID: "proj-a"},
	}

	if err := Authorize(memberships, PermDeployTrigger, "proj-a"); err != nil {
		t.Fatalf("expected proj-a access to succeed, got %v", err)
	}
	if err := Authorize(memberships, PermDeployTrigger, "proj-b"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected proj-b access to be forbidden, got %v", err)
	}
	if err := Authorize(memberships, PermServerManage, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected global server manage to be forbidden for project admin, got %v", err)
	}
}

func TestRoleHierarchy(t *testing.T) {
	viewer := []models.Membership{{UserID: "u2", Role: models.RoleViewer, ScopeType: "project", ScopeID: "proj-a"}}
	if err := Authorize(viewer, PermProjectRead, "proj-a"); err != nil {
		t.Fatalf("viewer should read project: %v", err)
	}
	if err := Authorize(viewer, PermDeployTrigger, "proj-a"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("viewer must not trigger deployment")
	}

	owner := []models.Membership{{UserID: "u3", Role: models.RoleOwner, ScopeType: "global"}}
	if err := Authorize(owner, PermServerManage, ""); err != nil {
		t.Fatalf("owner should manage server: %v", err)
	}
}
