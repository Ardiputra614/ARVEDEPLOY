package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arvedeploy/arvedeploy/internal/models"
)

const releaseTestSHA = "abcdef0123456789abcdef0123456789abcdef01"

func TestMaterializeReleaseCopiesTree(t *testing.T) {
	releasesDir := t.TempDir()
	staging := filepath.Join(releasesDir, "p1", "staging", releaseTestSHA, "unpacked")
	if err := os.MkdirAll(filepath.Join(staging, "assets"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, "index.html"), []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, "assets", "app.js"), []byte("js"), 0o640); err != nil {
		t.Fatal(err)
	}

	m := &Manager{ReleasesDir: releasesDir}
	dir, err := m.MaterializeRelease("p1", releaseTestSHA, "rel-1")
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if want := filepath.Join(releasesDir, "p1", "releases", "rel-1"); dir != want {
		t.Fatalf("release dir = %s, want %s", dir, want)
	}
	for _, rel := range []string{"index.html", filepath.Join("assets", "app.js")} {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if len(data) == 0 {
			t.Fatalf("%s is empty", rel)
		}
	}
}

func TestMaterializeReleaseRejectsInvalidInputs(t *testing.T) {
	m := &Manager{ReleasesDir: t.TempDir()}
	cases := []struct {
		name      string
		projectID string
		sha       string
		releaseID string
	}{
		{"path traversal in project", "../p1", releaseTestSHA, "rel-1"},
		{"short sha", "p1", "abc123", "rel-1"},
		{"non-hex sha", "p1", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz", "rel-1"},
		{"path traversal in release", "p1", releaseTestSHA, "../rel"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := m.MaterializeRelease(tc.projectID, tc.sha, tc.releaseID); err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}
}

func TestMaterializeReleaseRejectsSymlink(t *testing.T) {
	releasesDir := t.TempDir()
	staging := filepath.Join(releasesDir, "p1", "staging", releaseTestSHA, "unpacked")
	if err := os.MkdirAll(staging, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(staging, "leak")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	m := &Manager{ReleasesDir: releasesDir}
	if _, err := m.MaterializeRelease("p1", releaseTestSHA, "rel-1"); err == nil {
		t.Fatal("expected symlink rejection")
	}
	if _, err := os.Stat(filepath.Join(releasesDir, "p1", "releases", "rel-1")); !os.IsNotExist(err) {
		t.Fatalf("release must not be published on failure, stat err=%v", err)
	}
}

func TestMaterializeReleaseRequiresStaging(t *testing.T) {
	m := &Manager{ReleasesDir: t.TempDir()}
	if _, err := m.MaterializeRelease("p1", releaseTestSHA, "rel-1"); err == nil {
		t.Fatal("expected missing staging error")
	}
}

func TestCleanupStagingRejectsTraversal(t *testing.T) {
	m := &Manager{ReleasesDir: t.TempDir()}
	if err := m.CleanupStaging("p1", "../../etc"); err == nil {
		t.Fatal("expected invalid staging path error")
	}
}

func TestSwitchStaticSymlinkValidatesTarget(t *testing.T) {
	releasesDir := t.TempDir()
	m := &Manager{ReleasesDir: releasesDir}
	if _, err := m.SwitchStaticSymlink("../p1", filepath.Join(releasesDir, "p1", "releases", "rel-1")); err == nil {
		t.Fatal("expected invalid project id error")
	}
	if _, err := m.SwitchStaticSymlink("p1", filepath.Join(releasesDir, "outside")); err == nil {
		t.Fatal("expected missing release directory error")
	}
	if _, err := m.SwitchStaticSymlink("p1", "/etc"); err == nil {
		t.Fatal("expected path escape rejection")
	}
}

func TestSwitchStaticSymlinkIsAtomic(t *testing.T) {
	releasesDir := t.TempDir()
	relOne := filepath.Join(releasesDir, "p1", "releases", "rel-1")
	relTwo := filepath.Join(releasesDir, "p1", "releases", "rel-2")
	for _, dir := range []string{relOne, relTwo} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	m := &Manager{ReleasesDir: releasesDir}
	prev, err := m.SwitchStaticSymlink("p1", relOne)
	if err != nil {
		t.Fatalf("first switch: %v", err)
	}
	if prev != "" {
		t.Fatalf("expected no previous target, got %q", prev)
	}
	prev, err = m.SwitchStaticSymlink("p1", relTwo)
	if err != nil {
		t.Fatalf("second switch: %v", err)
	}
	if prev != relOne {
		t.Fatalf("previous target = %q, want %q", prev, relOne)
	}
	current, err := os.Readlink(filepath.Join(releasesDir, "p1", "current"))
	if err != nil {
		t.Fatal(err)
	}
	if current != relTwo {
		t.Fatalf("current = %q, want %q", current, relTwo)
	}
}

func TestAppIdentityIsPerProject(t *testing.T) {
	a := appGroup("proj_aaaaaaaaaaaaaaaa")
	b := appGroup("proj_bbbbbbbbbbbbbbbb")
	if a == b {
		t.Fatalf("projects must not share an app group: %q", a)
	}
	if a == "arvedeploy-apps" || a == "arvedeploy-app-proj-aaaaaaaaaaaaaaaa" {
		t.Fatalf("unexpected shared/legacy app group: %q", a)
	}
	if len(a) > 32 {
		t.Fatalf("app group name too long for Linux: %q (%d)", a, len(a))
	}
	if appKey("proj_aaaaaaaaaaaaaaaa") != "aaaaaaaaaaaaaaaa" {
		t.Fatalf("unexpected app key: %q", appKey("proj_aaaaaaaaaaaaaaaa"))
	}
	if appGroup("proj_aaaaaaaaaaaaaaaa") != a {
		t.Fatal("app group must be deterministic")
	}
}

func TestRenderSystemdUnitUsesPerProjectIdentity(t *testing.T) {
	unit := RenderSystemdUnit("proj_aaaaaaaaaaaaaaaa", "/srv/rel", "app", 3000, models.PresetGoBinary, "/srv/env")
	for _, want := range []string{
		"DynamicUser=true",
		"SupplementaryGroups=arvedeploy-app-aaaaaaaaaaaaaaaa",
		"Environment=HOME=/var/lib/arvedeploy/apps/aaaaaaaaaaaaaaaa",
		"ReadOnlyPaths=/srv/rel",
		"ReadWritePaths=/var/lib/arvedeploy/apps/aaaaaaaaaaaaaaaa /var/cache/arvedeploy/apps/aaaaaaaaaaaaaaaa",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit missing %q:\n%s", want, unit)
		}
	}
	for _, bad := range []string{"SupplementaryGroups=arvedeploy-apps\n", "ReadWritePaths=/srv/rel", "User=arvedeploy-apps"} {
		if strings.Contains(unit, bad) {
			t.Errorf("unit must not contain %q:\n%s", bad, unit)
		}
	}
}

func TestPrepareStaticReleaseMakesFilesReadable(t *testing.T) {
	releasesDir := t.TempDir()
	rel := filepath.Join(releasesDir, "p1", "releases", "rel-1")
	if err := os.MkdirAll(filepath.Join(rel, "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(rel, "index.html")
	if err := os.WriteFile(index, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(rel, "assets", "run.sh")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	m := &Manager{ReleasesDir: releasesDir}
	if err := m.PrepareStaticRelease("p1", rel); err != nil {
		t.Fatalf("prepare static release: %v", err)
	}
	for path, want := range map[string]os.FileMode{
		filepath.Join(rel, "assets"): 0o755,
		index:                        0o644,
		bin:                          0o755,
	} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != want {
			t.Errorf("%s mode = %o, want %o", path, fi.Mode().Perm(), want)
		}
	}
	if fi, err := os.Stat(filepath.Join(releasesDir, "p1")); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm()&0o001 == 0 {
		t.Errorf("project directory must be traversable by nginx, mode=%o", fi.Mode().Perm())
	}
}

func TestPrepareStaticReleaseRejectsSymlink(t *testing.T) {
	releasesDir := t.TempDir()
	rel := filepath.Join(releasesDir, "p1", "releases", "rel-1")
	if err := os.MkdirAll(rel, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(rel, "leak")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	m := &Manager{ReleasesDir: releasesDir}
	if err := m.PrepareStaticRelease("p1", rel); err == nil {
		t.Fatal("expected symlink rejection")
	}
}
