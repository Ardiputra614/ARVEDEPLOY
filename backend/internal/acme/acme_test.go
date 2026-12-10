package acme

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRunner struct {
	called bool
	name   string
	args   []string
	err    error
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) error {
	f.called = true
	f.name = name
	f.args = args
	return f.err
}

func TestIssueInvokesCertbotWithWebroot(t *testing.T) {
	runner := &fakeRunner{}
	issuer := &Issuer{Email: "ops@example.com", CertRoot: t.TempDir(), Webroot: "/var/www/certbot", Runner: runner}
	expiry, err := issuer.Issue(context.Background(), "app.example.com")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !expiry.IsZero() {
		t.Fatalf("expected zero expiry when no certificate file exists, got %v", expiry)
	}
	if !runner.called || runner.name != "certbot" {
		t.Fatalf("expected certbot to run, got %+v", runner)
	}
	joined := strings.Join(runner.args, " ")
	for _, want := range []string{"certonly", "--webroot", "-d app.example.com", "-m ops@example.com", "--non-interactive", "--agree-tos"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected args to contain %q, got %q", want, joined)
		}
	}
}

func TestIssueRejectsInvalidHostname(t *testing.T) {
	runner := &fakeRunner{}
	issuer := &Issuer{Email: "ops@example.com", Runner: runner}
	if _, err := issuer.Issue(context.Background(), "evil; rm -rf /"); err == nil {
		t.Fatal("expected invalid hostname to be rejected")
	}
	if runner.called {
		t.Fatal("certbot must not run for an invalid hostname")
	}
}

func TestIssueRequiresEmail(t *testing.T) {
	issuer := &Issuer{Runner: &fakeRunner{}}
	if _, err := issuer.Issue(context.Background(), "app.example.com"); err == nil {
		t.Fatal("expected missing ACME email to fail")
	}
}

func TestCertificateExpiryParsesFullchain(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fullchain.pem")
	expiry, err := writeSelfSignedCert(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := certificateExpiry(path)
	if err != nil {
		t.Fatalf("parse expiry: %v", err)
	}
	if !got.Equal(expiry) {
		t.Fatalf("expected expiry %v, got %v", expiry, got)
	}
}

func writeSelfSignedCert(path string) (time.Time, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return time.Time{}, err
	}
	notAfter := time.Now().Add(90 * 24 * time.Hour).UTC().Truncate(time.Second)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "app.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return time.Time{}, err
	}
	f, err := os.Create(path)
	if err != nil {
		return time.Time{}, err
	}
	defer f.Close()
	if err := pem.Encode(f, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
		return time.Time{}, err
	}
	return notAfter, nil
}
