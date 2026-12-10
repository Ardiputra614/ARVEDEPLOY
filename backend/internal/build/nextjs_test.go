package build

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arvedeploy/arvedeploy/internal/models"
)

func writeNextApp(t *testing.T, workspace string, withLauncher bool) {
	t.Helper()
	app := filepath.Join(workspace, "out", "app")
	if err := os.MkdirAll(filepath.Join(app, ".next", "static"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "server.js"), []byte("require('http')"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, ".next", "static", "a.js"), []byte("js"), 0o640); err != nil {
		t.Fatal(err)
	}
	if withLauncher {
		if err := os.WriteFile(filepath.Join(app, "start"), []byte("#!/bin/sh\nexec node server.js\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNextJSSourceBuildStagesStandaloneApp(t *testing.T) {
	fr := &fakeRunner{onBuild: func(workspace string, spec Spec) error {
		if spec.Preset != models.PresetNextJSNode {
			t.Errorf("unexpected preset %s", spec.Preset)
		}
		writeNextApp(t, workspace, true)
		return nil
	}}
	eng, _, _ := newTestEngine(t, fr)
	proj := &models.Project{ID: "p1", RepoFullName: "acme/web", Branch: "main", Preset: models.PresetNextJSNode}
	res, err := eng.Build(context.Background(), proj, testSHA)
	if err != nil {
		t.Fatalf("build failed: %v", err)
	}
	if res.Manifest.Entrypoint != "start" || res.Manifest.Preset != models.PresetNextJSNode {
		t.Fatalf("unexpected manifest: %+v", res.Manifest)
	}
	for _, rel := range []string{"server.js", "start", ".next/static/a.js"} {
		if _, err := os.Stat(filepath.Join(res.StagingDir, "unpacked", rel)); err != nil {
			t.Errorf("staged app missing %s: %v", rel, err)
		}
	}
	if fi, _ := os.Stat(filepath.Join(res.StagingDir, "unpacked", "start")); fi.Mode().Perm()&0o111 == 0 {
		t.Error("staged launcher must stay executable")
	}
}

func TestNextJSSourceBuildRejectsMissingLauncherAndSymlinks(t *testing.T) {
	eng, _, _ := newTestEngine(t, &fakeRunner{onBuild: func(workspace string, _ Spec) error {
		writeNextApp(t, workspace, false)
		return nil
	}})
	proj := &models.Project{ID: "p1", RepoFullName: "acme/web", Branch: "main", Preset: models.PresetNextJSNode}
	if _, err := eng.Build(context.Background(), proj, testSHA); err == nil || !strings.Contains(err.Error(), "start") {
		t.Fatalf("expected missing launcher to be rejected, got %v", err)
	}

	eng, _, _ = newTestEngine(t, &fakeRunner{onBuild: func(workspace string, _ Spec) error {
		writeNextApp(t, workspace, true)
		return os.Symlink("/etc/passwd", filepath.Join(workspace, "out", "app", "leak"))
	}})
	if _, err := eng.Build(context.Background(), proj, testSHA); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink in Next.js output to be rejected, got %v", err)
	}
}
