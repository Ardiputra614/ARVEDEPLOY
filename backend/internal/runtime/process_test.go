package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestStartProcessRunsAndStopsRelease(t *testing.T) {
	releasesDir := t.TempDir()
	releaseDir := filepath.Join(releasesDir, "p1", "releases", "rel-1")
	if err := os.MkdirAll(releaseDir, 0o750); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nprintf '%s' \"$PORT\" > port.txt\nsleep 30\n"
	if err := os.WriteFile(filepath.Join(releaseDir, "app"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	m := &Manager{ReleasesDir: releasesDir}
	port, err := m.AllocatePort(41000, 41100)
	if err != nil {
		t.Fatalf("allocate port: %v", err)
	}
	state, err := m.StartProcess(context.Background(), "p1", "rel-1", releaseDir, "./app", nil, port)
	if err != nil {
		t.Fatalf("start process: %v", err)
	}
	defer func() { _ = m.StopProcess(state) }()

	if state.PID <= 0 || state.Port != port {
		t.Fatalf("unexpected state: %+v", state)
	}
	if !m.IsProcessRunning("p1", "rel-1") {
		t.Fatal("expected process to be alive")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		b, err := os.ReadFile(filepath.Join(releaseDir, "port.txt"))
		if err == nil {
			if string(b) != strconv.Itoa(port) {
				t.Fatalf("process saw PORT=%q, want %d", b, port)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("process did not write port file: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	if err := m.StopProcess(state); err != nil {
		t.Fatalf("stop process: %v", err)
	}
	if m.IsProcessRunning("p1", "rel-1") {
		t.Fatal("process must be stopped")
	}
	if _, err := m.LoadProcessState("p1", "rel-1"); err != nil {
		t.Fatalf("process state should remain for audit: %v", err)
	}
}

func TestStartProcessRejectsUnsafeEntrypoint(t *testing.T) {
	releasesDir := t.TempDir()
	releaseDir := filepath.Join(releasesDir, "p1", "releases", "rel-1")
	if err := os.MkdirAll(releaseDir, 0o750); err != nil {
		t.Fatal(err)
	}
	m := &Manager{ReleasesDir: releasesDir}

	for _, entrypoint := range []string{"../escape", "/bin/sh", "missing"} {
		if _, err := m.StartProcess(context.Background(), "p1", "rel-1", releaseDir, entrypoint, nil, 41000); err == nil {
			t.Fatalf("expected entrypoint %q to be rejected", entrypoint)
		}
	}
}

func TestStartProcessRejectsNonExecutableFile(t *testing.T) {
	releasesDir := t.TempDir()
	releaseDir := filepath.Join(releasesDir, "p1", "releases", "rel-1")
	if err := os.MkdirAll(releaseDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(releaseDir, "app"), []byte("not executable"), 0o640); err != nil {
		t.Fatal(err)
	}
	m := &Manager{ReleasesDir: releasesDir}
	if _, err := m.StartProcess(context.Background(), "p1", "rel-1", releaseDir, "app", nil, 41000); err == nil {
		t.Fatal("expected non-executable entrypoint to be rejected")
	}
}

func TestLoadProcessStateRejectsPathTraversal(t *testing.T) {
	m := &Manager{ReleasesDir: t.TempDir()}
	if _, err := m.LoadProcessState("../p1", "rel-1"); err == nil {
		t.Fatal("expected invalid project id error")
	}
	if _, err := m.LoadProcessState("p1", "../rel"); err == nil {
		t.Fatal("expected invalid release id error")
	}
}

func TestValidateEnvRejectsEnvironmentFileInjection(t *testing.T) {
	for _, value := range []string{"a'b", `a"b`, `a\b`} {
		if err := validateEnv([]string{"FOO=" + value}); err == nil {
			t.Fatalf("expected value %q to be rejected", value)
		}
	}
	if err := validateEnv([]string{"FOO=plain-value"}); err != nil {
		t.Fatalf("expected plain value to be accepted: %v", err)
	}
}

func TestProcessMatchesStateRejectsUnknownStartTicks(t *testing.T) {
	state := &ProcessState{PID: os.Getpid(), StartTicks: 0}
	if processMatchesState(state) {
		t.Fatal("expected a state without start ticks to be treated as not matching")
	}
}

func TestSystemdEnvOmitsHomeForStateDirectory(t *testing.T) {
	lines := systemdEnv([]string{"FOO=bar"}, "/srv/release", 30000)
	for _, line := range lines {
		if strings.HasPrefix(line, "HOME=") {
			t.Fatalf("systemd environment file must not set HOME: %v", lines)
		}
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "PORT=30000") || !strings.Contains(joined, "FOO=bar") {
		t.Fatalf("unexpected environment lines: %v", lines)
	}
}
