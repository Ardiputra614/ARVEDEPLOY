package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

// nginx runs as another user (www-data), so every directory from the releases
// root down to a static file must be traversable by "other".
func TestPrepareStaticReleaseMakesWholePathTraversable(t *testing.T) {
	root := filepath.Join(t.TempDir(), "releases")
	rel := filepath.Join(root, "proj_x", "releases", "rel-1")
	if err := os.MkdirAll(filepath.Join(rel, "assets"), 0o750); err != nil {
		t.Fatal(err)
	}
	// Mimic the worker's umask 0027 on every level.
	for _, d := range []string{root, filepath.Join(root, "proj_x"), filepath.Join(root, "proj_x", "releases"), rel} {
		if err := os.Chmod(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(rel, "index.html"), []byte("ok"), 0o640); err != nil {
		t.Fatal(err)
	}
	m := &Manager{ReleasesDir: root}
	if err := m.PrepareStaticRelease("proj_x", rel); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{root, filepath.Join(root, "proj_x"), filepath.Join(root, "proj_x", "releases"), rel, filepath.Join(rel, "assets")} {
		fi, err := os.Stat(d)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm()&0o001 == 0 {
			t.Errorf("%s is %v; nginx cannot traverse it", d, fi.Mode().Perm())
		}
	}
	if fi, _ := os.Stat(filepath.Join(root, "proj_x", "releases")); fi.Mode().Perm()&0o004 != 0 {
		t.Errorf("releases directory must not be listable by others, got %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(filepath.Join(rel, "index.html")); fi.Mode().Perm()&0o004 == 0 {
		t.Errorf("static file must be readable by nginx, got %v", fi.Mode().Perm())
	}
}
