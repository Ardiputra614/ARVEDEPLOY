package store

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"testing"
	"time"
)

type trafficLocker interface {
	LockProjectTraffic(ctx context.Context, projectID string) (func(), error)
}

// assertTrafficLockSerialises checks that b cannot take a's lock until a
// releases it, that other projects are independent, and that a cancelled
// wait returns an error instead of the lock.
func assertTrafficLockSerialises(t *testing.T, a, b trafficLocker, project string) {
	t.Helper()
	ctx := context.Background()
	unlockA, err := a.LockProjectTraffic(ctx, project)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}

	other, err := b.LockProjectTraffic(ctx, project+"-other")
	if err != nil {
		t.Fatalf("lock on another project must not block: %v", err)
	}
	other()

	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if unlock, err := b.LockProjectTraffic(short, project); err == nil {
		unlock()
		t.Fatal("second holder got the lock while the first still held it")
	}

	got := make(chan func(), 1)
	go func() {
		unlock, err := b.LockProjectTraffic(ctx, project)
		if err != nil {
			t.Errorf("waiting lock: %v", err)
			got <- nil
			return
		}
		got <- unlock
	}()
	select {
	case <-got:
		t.Fatal("lock was granted before release")
	case <-time.After(150 * time.Millisecond):
	}
	unlockA()
	unlockA() // idempotent
	select {
	case unlockB := <-got:
		if unlockB == nil {
			t.FailNow()
		}
		unlockB()
	case <-time.After(5 * time.Second):
		t.Fatal("lock was not granted after release")
	}
}

func TestMemoryTrafficLockSerialises(t *testing.T) {
	m := NewMemoryStore()
	assertTrafficLockSerialises(t, m, m, "proj_mem")
}

func TestPostgresTrafficLockSerialisesAcrossConnections(t *testing.T) {
	// Two stores with separate pools stand in for the API and worker processes.
	api, _, _ := newTestStore(t)
	worker, _, _ := newTestStore(t)
	assertTrafficLockSerialises(t, api, worker, fmt.Sprintf("proj_%d", time.Now().UnixNano()))
}

// Lock holders query through the main pool. With the main pool at a single
// connection, holding locks for several projects must not starve queries.
func TestPostgresTrafficLockDoesNotUseMainPool(t *testing.T) {
	base, ctx, schema := newTestStore(t)
	cfg := base.pool.Config().Copy()
	cfg.MaxConns = 1
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	main, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(main.Close)
	lockCfg := cfg.Copy()
	lockCfg.MaxConns = 4
	locks, err := pgxpool.NewWithConfig(ctx, lockCfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(locks.Close)
	s := &PostgresStore{pool: main, lockPool: locks}

	prefix := fmt.Sprintf("proj_pool_%d_", time.Now().UnixNano())
	for i := 0; i < 3; i++ {
		unlock, err := s.LockProjectTraffic(ctx, fmt.Sprintf("%s%d", prefix, i))
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
	}
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var one int
	if err := s.pool.QueryRow(short, `SELECT 1`).Scan(&one); err != nil || one != 1 {
		t.Fatalf("query while holding locks: %v", err)
	}
}
