package main

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/arvedeploy/arvedeploy/internal/config"
	"github.com/arvedeploy/arvedeploy/internal/crypto"
	"github.com/arvedeploy/arvedeploy/internal/models"
	"github.com/arvedeploy/arvedeploy/internal/store"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestBootstrapAdminCreatesOwner(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := &config.Config{
		Env:                    "development",
		BootstrapAdminEmail:    "owner@example.com",
		BootstrapAdminPassword: "correct-horse-battery",
	}

	if err := bootstrapAdmin(context.Background(), st, cfg, testLogger()); err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}

	count, err := st.CountUsers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected 1 user, got %d", count)
	}

	user, err := st.GetUserByEmail(context.Background(), cfg.BootstrapAdminEmail)
	if err != nil {
		t.Fatalf("bootstrap user not found: %v", err)
	}
	if !crypto.VerifyPassword(cfg.BootstrapAdminPassword, user.PasswordHash) {
		t.Fatal("bootstrap password hash does not verify")
	}

	memberships, err := st.ListMemberships(context.Background(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(memberships) != 1 || memberships[0].Role != models.RoleOwner {
		t.Fatalf("expected owner membership, got %+v", memberships)
	}
	if memberships[0].ScopeType != "global" {
		t.Fatalf("expected global scope, got %q", memberships[0].ScopeType)
	}
}

func TestBootstrapAdminFailsClosedInProduction(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := &config.Config{Env: "production"}

	if err := bootstrapAdmin(context.Background(), st, cfg, testLogger()); err == nil {
		t.Fatal("expected production bootstrap without credentials to fail")
	}
	count, _ := st.CountUsers(context.Background())
	if count != 0 {
		t.Fatalf("expected no user to be created, got %d", count)
	}
}

func TestBootstrapAdminSkipsDevelopmentWithoutCredentials(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := &config.Config{Env: "development"}

	if err := bootstrapAdmin(context.Background(), st, cfg, testLogger()); err != nil {
		t.Fatalf("development bootstrap without credentials should be a no-op: %v", err)
	}
	count, _ := st.CountUsers(context.Background())
	if count != 0 {
		t.Fatalf("expected no user to be created, got %d", count)
	}
}

func TestBootstrapAdminDoesNotTouchExistingUsers(t *testing.T) {
	st := store.NewMemoryStore()
	existing := &models.User{ID: "usr_existing", Email: "existing@example.com", PasswordHash: "hash", Status: "active"}
	if err := st.CreateUser(context.Background(), existing); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Env:                    "production",
		BootstrapAdminEmail:    "other@example.com",
		BootstrapAdminPassword: "correct-horse-battery",
	}
	if err := bootstrapAdmin(context.Background(), st, cfg, testLogger()); err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}

	count, _ := st.CountUsers(context.Background())
	if count != 1 {
		t.Fatalf("expected existing user to be untouched, got %d users", count)
	}
	if _, err := st.GetUserByEmail(context.Background(), cfg.BootstrapAdminEmail); err == nil {
		t.Fatal("bootstrap user must not be created when users already exist")
	}
}
