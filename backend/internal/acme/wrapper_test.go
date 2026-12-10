package acme

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func wrapperPath(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve test path")
	}
	// backend/internal/acme -> repository root
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "scripts", "arvedeploy-certbot")
}

func fakeCertbot(t *testing.T) (bin, capture string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, "certbot")
	capture = filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$CAPTURE_FILE\"\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, capture
}

func runWrapper(t *testing.T, bin, capture string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{wrapperPath(t)}, args...)...)
	cmd.Env = append(os.Environ(),
		"ARVEDEPLOY_CERTBOT_REAL="+bin,
		"CAPTURE_FILE="+capture,
	)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestCertbotWrapperAllowsWebrootIssuance(t *testing.T) {
	bin, capture := fakeCertbot(t)
	args := []string{
		"certonly", "--webroot", "-w", "/var/www/certbot",
		"-d", "panel.example.com", "-d", "app.example.com",
		"--non-interactive", "--agree-tos", "-m", "ops@example.com",
		"--keep-until-expiring", "--cert-name", "arvedeploy-panel", "--staging",
	}
	if out, err := runWrapper(t, bin, capture, args...); err != nil {
		t.Fatalf("expected success, got %v: %s", err, out)
	}
	got, err := os.ReadFile(capture)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "panel.example.com") {
		t.Fatalf("fake certbot did not receive domain: %s", got)
	}
}

func TestCertbotWrapperAllowsEqualsWebroot(t *testing.T) {
	bin, capture := fakeCertbot(t)
	args := []string{
		"certonly", "--webroot-path=/var/www/certbot",
		"-d", "panel.example.com", "--non-interactive",
	}
	if out, err := runWrapper(t, bin, capture, args...); err != nil {
		t.Fatalf("expected success, got %v: %s", err, out)
	}
}

func TestCertbotWrapperRejectsUnsafeArguments(t *testing.T) {
	bin, capture := fakeCertbot(t)
	cases := [][]string{
		{"certonly", "--config", "/tmp/evil.ini", "--webroot", "-w", "/var/www/certbot", "-d", "panel.example.com"},
		{"certonly", "--webroot", "-w", "/var/www/certbot", "-d", "panel.example.com", "--deploy-hook", "/bin/sh"},
		{"certonly", "--config=/tmp/evil.ini", "--webroot", "-w", "/var/www/certbot", "-d", "panel.example.com"},
		{"certonly", "--webroot", "-w", "/var/www/certbot", "-d", "panel.example.com", "--nginx"},
		{"certonly", "--webroot-path=/etc", "-d", "panel.example.com"},
		{"certonly", "--webroot", "-w", "/var/www/certbot", "-d", "panel.example.com", "--unknown-flag"},
		{"certonly", "--webroot", "-w", "/etc", "-d", "panel.example.com"},
		{"certonly", "--webroot", "-w", "/var/www/certbot", "-d", "*.example.com"},
		{"certonly", "--webroot", "-w", "/var/www/certbot", "-d", "../../etc/passwd"},
		{"certonly", "--webroot", "-w", "/var/www/certbot"},
		{"certonly", "--webroot", "-d", "panel.example.com"},
		{"certonly", "--webroot", "-w", "/var/www/certbot", "-d", "panel.example.com", "--cert-name", "../../etc/passwd"},
		{"certonly", "--webroot", "-w", "/var/www/certbot", "-d", "panel.example.com", "-m", "not-an-email"},
		{"renew", "--webroot", "-w", "/var/www/certbot", "-d", "panel.example.com"},
	}
	for _, args := range cases {
		if out, err := runWrapper(t, bin, capture, args...); err == nil {
			t.Errorf("expected rejection for %v, got success: %s", args, out)
		}
	}
	if _, err := os.Stat(capture); err == nil {
		t.Fatalf("fake certbot must not run for rejected arguments")
	}
}
