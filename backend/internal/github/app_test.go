package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestJWTIsRS256SignedWithAppID(t *testing.T) {
	key := testKey(t)
	now := time.Unix(1_700_000_000, 0)
	app := &App{ID: 42, PrivateKey: key, Now: func() time.Time { return now }}
	jwt, err := app.JWT()
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("want 3 parts, got %d", len(parts))
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig); err != nil {
		t.Fatalf("signature does not verify: %v", err)
	}
	claimsJSON, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims map[string]any
	if err := json.Unmarshal(claimsJSON, &claims); err != nil {
		t.Fatal(err)
	}
	if claims["iss"] != "42" {
		t.Fatalf("iss = %v, want 42", claims["iss"])
	}
	if exp := int64(claims["exp"].(float64)); exp-now.Unix() > 600 {
		t.Fatalf("exp must be within 10 minutes, got %d seconds", exp-now.Unix())
	}
}

func TestJWTRequiresIDAndKey(t *testing.T) {
	if _, err := (&App{ID: 0, PrivateKey: testKey(t)}).JWT(); err == nil {
		t.Fatal("expected error without app id")
	}
	if _, err := (&App{ID: 1}).JWT(); err == nil {
		t.Fatal("expected error without private key")
	}
}

func TestParseAppPrivateKeyPKCS1AndPKCS8(t *testing.T) {
	key := testKey(t)
	pkcs1 := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	pkcs8Bytes, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8 := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8Bytes})
	for name, data := range map[string][]byte{"pkcs1": pkcs1, "pkcs8": pkcs8} {
		got, err := ParseAppPrivateKey(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.N.Cmp(key.N) != 0 {
			t.Fatalf("%s: parsed key differs", name)
		}
	}
	if _, err := ParseAppPrivateKey([]byte("not a key")); err == nil {
		t.Fatal("expected error for non-PEM input")
	}
}

func TestInstallationTokenAndRepos(t *testing.T) {
	key := testKey(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/app/installations/7/access_tokens":
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				t.Errorf("missing bearer")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "ghs_test", "expires_at": time.Now().Add(time.Hour)})
		case r.Method == http.MethodGet && r.URL.Path == "/installation/repositories":
			if got := r.Header.Get("Authorization"); got != "Bearer ghs_test" {
				t.Errorf("repo list used %q, want installation token", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"repositories": []map[string]any{
				{"full_name": "acme/web", "default_branch": "main", "private": true},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	app := &App{ID: 1, Slug: "arvedeploy", PrivateKey: key, Client: New(srv.URL)}
	repos, err := app.InstallationRepos(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 || repos[0].FullName != "acme/web" || repos[0].DefaultBranch != "main" {
		t.Fatalf("unexpected repos: %+v", repos)
	}
}

func TestInstallationTokenRejectsUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	app := &App{ID: 1, PrivateKey: testKey(t), Client: New(srv.URL)}
	if _, _, err := app.InstallationToken(context.Background(), 7); err != ErrUnauthorized {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}

func TestInstallURL(t *testing.T) {
	app := &App{Slug: "arve deploy"}
	got, err := app.InstallURL("st&ate")
	if err != nil {
		t.Fatal(err)
	}
	want := "https://github.com/apps/arve%20deploy/installations/new?state=st%26ate"
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if _, err := (&App{}).InstallURL("x"); err == nil {
		t.Fatal("expected error without slug")
	}
}

func TestInstallationTokenIsCached(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(map[string]any{"token": "ghs_cached", "expires_at": time.Now().Add(time.Hour)})
	}))
	defer srv.Close()
	app := &App{ID: 1, PrivateKey: testKey(t), Client: New(srv.URL)}
	for i := 0; i < 3; i++ {
		if tok, _, err := app.InstallationToken(context.Background(), 9); err != nil || tok != "ghs_cached" {
			t.Fatalf("token = %q, %v", tok, err)
		}
	}
	if calls != 1 {
		t.Fatalf("expected one token request, got %d", calls)
	}
}

func TestGetInstallationAndCurrentUser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/installations/5":
			_, _ = w.Write([]byte(`{"id":5,"account":{"login":"acme","type":"Organization"}}`))
		case "/user":
			_, _ = w.Write([]byte(`{"id":42,"login":"octo","name":"Octo"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	app := &App{ID: 1, PrivateKey: testKey(t), Client: New(srv.URL)}
	inst, err := app.GetInstallation(context.Background(), 5)
	if err != nil || inst.Account.Login != "acme" || inst.Account.Type != "Organization" {
		t.Fatalf("installation = %+v, %v", inst, err)
	}
	if _, err := app.GetInstallation(context.Background(), 6); err != ErrNotFound {
		t.Fatalf("unknown installation err = %v", err)
	}
	u, err := New(srv.URL).CurrentUser(context.Background(), "gho_x")
	if err != nil || u.ID != 42 || u.Login != "octo" {
		t.Fatalf("user = %+v, %v", u, err)
	}
}
