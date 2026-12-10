package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/models"
)

func TestMemoryStoreSessionLifecycle(t *testing.T) {
	st := NewMemoryStore()
	ctx := context.Background()
	now := time.Now().UTC()
	sess := &models.Session{
		TokenHash: "hash-1",
		UserID:    "u1",
		CSRFToken: "csrf-1",
		ExpiresAt: now.Add(time.Hour),
		CreatedAt: now,
	}

	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatalf("create session: %v", err)
	}
	got, err := st.GetSession(ctx, "hash-1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if got.UserID != "u1" || got.CSRFToken != "csrf-1" {
		t.Fatalf("unexpected session: %+v", got)
	}

	if err := st.DeleteSession(ctx, "hash-1"); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	if _, err := st.GetSession(ctx, "hash-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestMemoryStoreRejectsDuplicateSession(t *testing.T) {
	st := NewMemoryStore()
	ctx := context.Background()
	sess := &models.Session{TokenHash: "dup", UserID: "u1", ExpiresAt: time.Now().UTC().Add(time.Hour)}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, sess); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("expected ErrDuplicate, got %v", err)
	}
}

func TestMemoryStoreDeletesExpiredSessions(t *testing.T) {
	st := NewMemoryStore()
	ctx := context.Background()
	now := time.Now().UTC()
	_ = st.CreateSession(ctx, &models.Session{TokenHash: "old", UserID: "u1", ExpiresAt: now.Add(-time.Minute)})
	_ = st.CreateSession(ctx, &models.Session{TokenHash: "fresh", UserID: "u1", ExpiresAt: now.Add(time.Hour)})

	if err := st.DeleteExpiredSessions(ctx, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSession(ctx, "old"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected expired session to be deleted, got %v", err)
	}
	if _, err := st.GetSession(ctx, "fresh"); err != nil {
		t.Fatalf("expected fresh session to remain, got %v", err)
	}
}
