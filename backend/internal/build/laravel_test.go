package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeLaravelSkeleton(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"composer.json":         `{"require":{"laravel/framework":"^12.0"}}`,
		"artisan":               "<?php // artisan",
		"public/index.php":      "<?php // front controller",
		"routes/web.php":        "<?php",
		".env":                  "APP_KEY=local-secret",
		"storage/logs/dev.log":  "local log",
		"package.json":          "{}",
		"resources/js/app.js":   "console.log(1)",
		"node_modules/x/x.js":   "dev only",
		"bootstrap/cache/p.php": "<?php // stale",
	}
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o640); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBuildHelperBuildsLaravelApp(t *testing.T) {
	f := newFakeBuildTools(t)
	composer := filepath.Join(f.bin, "composer")
	writeFake(t, composer, `#!/bin/sh
echo "composer $*" >> .composer-calls
mkdir -p vendor/laravel
printf '<?php // autoload' > vendor/autoload.php
printf 'pkg' > vendor/laravel/framework.php
`)
	writeLaravelSkeleton(t, f.workspace)
	out, err := f.run(t, []string{"ARVEDEPLOY_COMPOSER_BIN=" + composer}, "run", f.workspace, "laravel", "", "")
	if err != nil {
		t.Fatalf("build failed: %v: %s", err, out)
	}
	calls, _ := os.ReadFile(filepath.Join(f.workspace, ".composer-calls"))
	for _, want := range []string{"install", "--no-dev", "--optimize-autoloader", "--no-interaction"} {
		if !strings.Contains(string(calls), want) {
			t.Errorf("composer call missing %q: %q", want, calls)
		}
	}
	npmCalls, _ := os.ReadFile(filepath.Join(f.workspace, ".npm-calls"))
	if !strings.Contains(string(npmCalls), "run build") {
		t.Errorf("Vite build must run when package.json exists: %q", npmCalls)
	}

	app := filepath.Join(f.workspace, "out", "app")
	for _, rel := range []string{"artisan", "public/index.php", "vendor/autoload.php", "routes/web.php", "start", ".arvedeploy-Caddyfile"} {
		if _, err := os.Stat(filepath.Join(app, filepath.FromSlash(rel))); err != nil {
			t.Errorf("release is missing %s: %v", rel, err)
		}
	}
	for _, rel := range []string{".env", "node_modules", ".git", "storage/logs", "bootstrap/cache/p.php", "out"} {
		if _, err := os.Stat(filepath.Join(app, filepath.FromSlash(rel))); err == nil {
			t.Errorf("release must not contain %s", rel)
		}
	}
	launcher, err := os.ReadFile(filepath.Join(app, "start"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"LARAVEL_STORAGE_PATH=", "APP_CONFIG_CACHE=", "php artisan migrate --force",
		"schedule:work", "flock", "queue:work", "exec frankenphp run --config", "/php/bin:",
	} {
		if !strings.Contains(string(launcher), want) {
			t.Errorf("launcher missing %q", want)
		}
	}
	caddy, _ := os.ReadFile(filepath.Join(app, ".arvedeploy-Caddyfile"))
	for _, want := range []string{"admin off", "bind 127.0.0.1", "php_server"} {
		if !strings.Contains(string(caddy), want) {
			t.Errorf("Caddyfile missing %q", want)
		}
	}
	if fi, _ := os.Stat(filepath.Join(app, "start")); fi.Mode().Perm()&0o111 == 0 {
		t.Error("launcher must be executable")
	}
	if err := stageAssembledApp(f.workspace, t.TempDir(), "Laravel",
		[]string{"start", "artisan", "vendor/autoload.php", "public/index.php", ".arvedeploy-Caddyfile"}); err != nil {
		t.Fatalf("engine staging rejected the helper output: %v", err)
	}
}

func TestBuildHelperRejectsNonLaravelRepo(t *testing.T) {
	f := newFakeBuildTools(t)
	if err := os.WriteFile(filepath.Join(f.workspace, "composer.json"), []byte("{}"), 0o640); err != nil {
		t.Fatal(err)
	}
	out, err := f.run(t, nil, "run", f.workspace, "laravel", "", "")
	if err == nil || !strings.Contains(out, "artisan not found") {
		t.Fatalf("expected a clear artisan error, got %v: %s", err, out)
	}
}
