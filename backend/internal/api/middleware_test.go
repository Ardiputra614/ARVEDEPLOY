package api

import (
	"fmt"
	"testing"
	"time"
)

func TestRateLimiterBlocksAfterLimit(t *testing.T) {
	rl := NewRateLimiter(2, time.Minute)
	if !rl.Allow("ip") || !rl.Allow("ip") {
		t.Fatal("expected first two requests to be allowed")
	}
	if rl.Allow("ip") {
		t.Fatal("expected third request to be blocked")
	}
	if !rl.Allow("other") {
		t.Fatal("expected other keys to be independent")
	}
}

func TestRateLimiterResetsAfterWindow(t *testing.T) {
	rl := NewRateLimiter(1, 20*time.Millisecond)
	if !rl.Allow("ip") {
		t.Fatal("expected first request to be allowed")
	}
	if rl.Allow("ip") {
		t.Fatal("expected second request to be blocked")
	}
	time.Sleep(30 * time.Millisecond)
	if !rl.Allow("ip") {
		t.Fatal("expected request after window to be allowed")
	}
}

func TestRateLimiterBoundsKeyCount(t *testing.T) {
	rl := NewRateLimiter(1, time.Hour)
	rl.maxKeys = 32
	for i := 0; i < 200; i++ {
		rl.Allow(fmt.Sprintf("ip-%d", i))
	}
	rl.mu.Lock()
	got := len(rl.buckets)
	rl.mu.Unlock()
	if got > rl.maxKeys {
		t.Fatalf("bucket map grew to %d, want <= %d", got, rl.maxKeys)
	}
}

func TestRateLimiterRemovesExpiredBeforeEviction(t *testing.T) {
	rl := NewRateLimiter(1, 10*time.Millisecond)
	rl.maxKeys = 2
	rl.Allow("old")
	time.Sleep(20 * time.Millisecond)
	rl.Allow("new-1")
	rl.Allow("new-2")
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if _, ok := rl.buckets["old"]; ok {
		t.Fatal("expired bucket should have been removed")
	}
	if len(rl.buckets) != 2 {
		t.Fatalf("expected 2 active buckets, got %d", len(rl.buckets))
	}
}
