package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/crypto"
	"github.com/arvedeploy/arvedeploy/internal/github"
	"github.com/arvedeploy/arvedeploy/internal/models"
	"github.com/arvedeploy/arvedeploy/internal/store"
)

func TestTokenProviderUsesInstallationTokenOrLegacyToken(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/app/installations/7/access_tokens" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"token": "ghs_install", "expires_at": time.Now().Add(time.Hour)})
	}))
	defer srv.Close()
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	app := &github.App{ID: 1, PrivateKey: key, Client: github.New(srv.URL)}
	masterKey := []byte(strings.Repeat("k", 32))
	st := store.NewMemoryStore()

	provide := tokenProvider(st, app, masterKey)
	if tok, err := provide(ctx, &models.Project{ID: "p"}); err != nil || tok != "" {
		t.Fatalf("public repo without credentials: %q %v", tok, err)
	}
	if _, err := provide(ctx, &models.Project{ID: "p", GitHubInstallationID: 7}); err == nil {
		t.Fatal("unlinked installation must be rejected")
	}
	_ = st.SaveGitHubInstallation(ctx, &models.GitHubInstallation{ID: 7, AccountLogin: "acme"})
	if tok, err := provide(ctx, &models.Project{ID: "p", GitHubInstallationID: 7}); err != nil || tok != "ghs_install" {
		t.Fatalf("installation token: %q %v", tok, err)
	}
	sealed, _ := crypto.EncryptAESGCM(masterKey, []byte("ghp_legacy"))
	_ = st.SaveGitHubConnection(ctx, &models.GitHubConnection{Account: "octo", TokenCiphertext: sealed})
	if tok, err := provide(ctx, &models.Project{ID: "p"}); err != nil || tok != "ghp_legacy" {
		t.Fatalf("legacy token: %q %v", tok, err)
	}
	if _, err := tokenProvider(st, nil, masterKey)(ctx, &models.Project{ID: "p", GitHubInstallationID: 7}); err == nil {
		t.Fatal("installation project without app config must fail")
	}
}
