package nginx

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateHostnameRejectsInjection(t *testing.T) {
	badHosts := []string{
		"example.com; return 200;",
		"bad host.com",
		"evil.com\nlocation / {}",
		"localhost",
		"../etc/passwd",
	}
	for _, h := range badHosts {
		if err := ValidateHostname(h); !errors.Is(err, ErrInvalidHostname) {
			t.Fatalf("expected %q to be rejected, got %v", h, err)
		}
	}
}

func TestRenderSiteConfigStatic(t *testing.T) {
	out, err := RenderSiteConfig(SiteConfig{
		Hostname:   "app.example.com",
		IsStatic:   true,
		StaticRoot: "/var/lib/arvedeploy/releases/proj1/current",
		EnableTLS:  false,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "server_name app.example.com;") {
		t.Fatalf("missing server_name in output:\n%s", out)
	}
	if !strings.Contains(out, "try_files $uri $uri/ /index.html;") {
		t.Fatalf("missing SPA try_files directive")
	}
}
