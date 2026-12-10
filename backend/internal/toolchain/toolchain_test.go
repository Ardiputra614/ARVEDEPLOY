package toolchain

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestStatusParsesHelperAndMarksRunningInstall(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	var calls [][]string
	m := &Manager{Run: func(ctx context.Context, args ...string) ([]byte, error) {
		mu.Lock()
		calls = append(calls, args)
		mu.Unlock()
		if args[0] == "install" {
			<-release
			return []byte("php: 8.4"), nil
		}
		return []byte(`[{"name":"go","installed":true,"version":"1.22.12","path":"/opt/x/go","source":"arvedeploy","state":"ready","error":""},
{"name":"php","installed":false,"version":"","path":"","source":"","state":"missing","error":""}]`), nil
	}}
	done := make(chan error, 1)
	m.OnDone = func(name string, err error) { done <- err }

	if err := m.Install("php"); err != nil {
		t.Fatal(err)
	}
	if err := m.Install("php"); !errors.Is(err, ErrBusy) {
		t.Fatalf("second install must be rejected, got %v", err)
	}
	list, err := m.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if list[0].State != "ready" || list[1].State != "installing" {
		t.Fatalf("unexpected states: %+v", list)
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("install did not finish")
	}
	list, _ = m.Status(context.Background())
	if list[1].State != "missing" {
		t.Fatalf("finished install must no longer be reported as installing: %+v", list[1])
	}
}

func TestInstallRejectsUnknownToolchain(t *testing.T) {
	m := &Manager{Run: func(context.Context, ...string) ([]byte, error) { t.Fatal("helper must not run"); return nil, nil }}
	for _, name := range []string{"", "ruby", "php;rm", "../go"} {
		if err := m.Install(name); !errors.Is(err, ErrUnknown) {
			t.Errorf("%q: got %v", name, err)
		}
	}
}
