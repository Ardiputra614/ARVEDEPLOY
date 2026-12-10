package store

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// LockProjectTraffic takes a session-level advisory lock on a dedicated
// connection, so the API (rollback, domains) and the worker (deploy, restart,
// TLS) cannot interleave traffic switches for the same project.
func (s *PostgresStore) LockProjectTraffic(ctx context.Context, projectID string) (func(), error) {
	pool := s.lockPool
	if pool == nil {
		pool = s.pool
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire connection for traffic lock: %w", err)
	}
	const key = `hashtextextended('arvedeploy:traffic:' || $1, 0)`
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(`+key+`)`, projectID); err != nil {
		// The session may hold the lock if the error came after it was
		// granted; closing the connection always drops it.
		_ = conn.Conn().Close(context.Background())
		conn.Release()
		return nil, fmt.Errorf("take traffic lock: %w", err)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock(`+key+`)`, projectID); err != nil {
				_ = conn.Conn().Close(context.Background())
			}
			conn.Release()
		})
	}, nil
}

// memoryTrafficLocks holds one single-slot channel per (store, project).
var memoryTrafficLocks sync.Map

type memoryLockKey struct {
	store     *MemoryStore
	projectID string
}

// LockProjectTraffic serialises traffic changes inside one process; the
// memory store is only used single-process (development and tests).
func (m *MemoryStore) LockProjectTraffic(ctx context.Context, projectID string) (func(), error) {
	v, _ := memoryTrafficLocks.LoadOrStore(memoryLockKey{m, projectID}, make(chan struct{}, 1))
	ch := v.(chan struct{})
	select {
	case ch <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	var once sync.Once
	return func() { once.Do(func() { <-ch }) }, nil
}
