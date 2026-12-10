package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeWordPressOrg provides a curl that serves a tiny WordPress core archive,
// the version-check JSON and the per-file checksums JSON, and a php that
// stands in for the checksum verifier (fails when the JSON says "BAD").
func fakeWordPressOrg(t *testing.T, f *fakeBuildTools, badSum bool) {
	t.Helper()
	core := filepath.Join(f.root, "core", "wordpress")
	for name, body := range map[string]string{
		"wp-load.php":                           "<?php // core",
		"wp-settings.php":                       "<?php",
		"wp-config-sample.php":                  "<?php // sample",
		"wp-content/themes/twentyone/style.css": "/* default theme */",
	} {
		p := filepath.Join(core, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(f.root, "core.tgz")
	if out, err := exec.Command("tar", "-C", filepath.Dir(core), "-czf", archive, "wordpress").CombinedOutput(); err != nil {
		t.Fatalf("tar: %v %s", err, out)
	}
	sums := `{"checksums":{"wp-load.php":"ok"}}`
	if badSum {
		sums = `{"checksums":{"wp-load.php":"BAD"}}`
	}
	f.php = filepath.Join(f.bin, "php")
	writeFake(t, f.php, `#!/bin/sh
[ "$1" = .tmp/wpverify.php ] && [ -f .tmp/wpverify.php ] || { echo "verifier not called correctly: $*" >&2; exit 9; }
[ -f "$2/wp-load.php" ] || { echo "core dir missing" >&2; exit 9; }
if grep -q BAD "$3"; then echo "WordPress core checksum mismatch (1 files), e.g. wp-load.php" >&2; exit 1; fi
echo "verified core files"
`)
	f.curl = filepath.Join(f.bin, "curl")
	writeFake(t, f.curl, `#!/bin/sh
out=""; url=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    --retry) shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
case "$url" in
  *version-check*) body='{"offers":[{"response":"upgrade","current":"7.2","version":"7.2"},{"current":"6.9.12"}]}' ;;
  *core/checksums/1.0/?version=7.2*) body='`+sums+`' ;;
  *wordpress-7.2.tar.gz) cp "`+archive+`" "$out"; exit 0 ;;
  *) echo "unexpected url $url" >&2; exit 22 ;;
esac
if [ -n "$out" ]; then printf '%s' "$body" > "$out"; else printf '%s' "$body"; fi
`)
}

func TestBuildHelperBuildsWordPressFromWPContent(t *testing.T) {
	f := newFakeBuildTools(t)
	fakeWordPressOrg(t, f, false)
	for name, body := range map[string]string{
		"wp-content/themes/mine/style.css":   "/* Theme Name: Mine */",
		"wp-content/themes/mine/index.php":   "<?php echo 'mine';",
		"wp-content/uploads/2026/old.jpg":    "must not ship",
		"wp-content/plugins/thing/thing.php": "<?php",
	} {
		p := filepath.Join(f.workspace, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	out, err := f.run(t, nil, "run", f.workspace, "wordpress", "", "")
	if err != nil {
		t.Fatalf("build failed: %v: %s", err, out)
	}
	if !strings.Contains(out, "WordPress core 7.2") {
		t.Errorf("latest core (7.2, not the older offer) must be used:\n%s", out)
	}
	app := filepath.Join(f.workspace, "out", "app")
	for _, rel := range []string{
		"wp-load.php", "wp-config.php", "start", ".arvedeploy-Caddyfile", "arvedeploy-health.php",
		"wp-content/themes/mine/index.php", "wp-content/themes/twentyone/style.css",
		"wp-content/plugins/thing/thing.php", "wp-content/mu-plugins/arvedeploy-uploads.php",
	} {
		if _, err := os.Stat(filepath.Join(app, filepath.FromSlash(rel))); err != nil {
			t.Errorf("release is missing %s: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(app, "wp-content", "uploads")); err == nil {
		t.Error("uploads from Git must not be part of the release")
	}
	cfg, _ := os.ReadFile(filepath.Join(app, "wp-config.php"))
	for _, want := range []string{"getenv($key)", "'DB_DATABASE'", "DISALLOW_FILE_MODS", "HTTP_X_FORWARDED_PROTO", "/wordpress/salts.php", "wp-settings.php"} {
		if !strings.Contains(string(cfg), want) {
			t.Errorf("wp-config.php missing %q", want)
		}
	}
	caddy, _ := os.ReadFile(filepath.Join(app, ".arvedeploy-Caddyfile"))
	for _, want := range []string{"bind 127.0.0.1", "handle_path /wp-content/uploads/*", "{$HOME}/wordpress/uploads", "route {", "respond @internal 404", "php_server"} {
		if !strings.Contains(string(caddy), want) {
			t.Errorf("Caddyfile missing %q", want)
		}
	}
	launcher, _ := os.ReadFile(filepath.Join(app, "start"))
	for _, want := range []string{"salts.php", "wp-cron.php", "flock -n", "exec frankenphp run"} {
		if !strings.Contains(string(launcher), want) {
			t.Errorf("launcher missing %q", want)
		}
	}
	if err := stageAssembledApp(f.workspace, t.TempDir(), "WordPress",
		[]string{"start", "wp-load.php", "wp-config.php", "arvedeploy-health.php", ".arvedeploy-Caddyfile"}); err != nil {
		t.Fatalf("engine staging rejected the helper output: %v", err)
	}
}

func TestBuildHelperRejectsWordPressCoreWithBadChecksum(t *testing.T) {
	f := newFakeBuildTools(t)
	fakeWordPressOrg(t, f, true)
	if err := os.MkdirAll(filepath.Join(f.workspace, "wp-content", "themes"), 0o750); err != nil {
		t.Fatal(err)
	}
	out, err := f.run(t, nil, "run", f.workspace, "wordpress", "", "")
	if err == nil || !strings.Contains(out, "checksum mismatch") {
		t.Fatalf("a core archive with the wrong checksum must be rejected, got %v: %s", err, out)
	}
}

func TestBuildHelperKeepsFullWordPressRepoConfig(t *testing.T) {
	f := newFakeBuildTools(t)
	for name, body := range map[string]string{
		"wp-load.php":   "<?php",
		"wp-config.php": "<?php // mine",
	} {
		if err := os.WriteFile(filepath.Join(f.workspace, name), []byte(body), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := f.run(t, nil, "run", f.workspace, "wordpress", "", ""); err != nil {
		t.Fatalf("build failed: %v: %s", err, out)
	}
	cfg, _ := os.ReadFile(filepath.Join(f.workspace, "out", "app", "wp-config.php"))
	if string(cfg) != "<?php // mine" {
		t.Fatalf("a wp-config.php from the repository must be kept, got %q", cfg)
	}
}

func TestBuildHelperRejectsNonWordPressRepo(t *testing.T) {
	f := newFakeBuildTools(t)
	out, err := f.run(t, nil, "run", f.workspace, "wordpress", "", "")
	if err == nil || !strings.Contains(out, "wp-content") {
		t.Fatalf("expected a clear layout error, got %v: %s", err, out)
	}
}
