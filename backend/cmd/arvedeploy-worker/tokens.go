package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/arvedeploy/arvedeploy/internal/config"
	"github.com/arvedeploy/arvedeploy/internal/crypto"
	"github.com/arvedeploy/arvedeploy/internal/github"
	"github.com/arvedeploy/arvedeploy/internal/models"
	"github.com/arvedeploy/arvedeploy/internal/store"
)

func loadGitHubApp(cfg *config.Config) (*github.App, error) {
	if !cfg.GitHubAppConfigured() {
		return nil, nil
	}
	pemBytes, err := os.ReadFile(cfg.GitHubAppKeyPath)
	if err != nil {
		return nil, fmt.Errorf("read GitHub App private key: %w", err)
	}
	key, err := github.ParseAppPrivateKey(pemBytes)
	if err != nil {
		return nil, err
	}
	return &github.App{ID: cfg.GitHubAppID, Slug: cfg.GitHubAppSlug, PrivateKey: key, Client: github.New(cfg.GitHubAPIURL)}, nil
}

// tokenProvider returns the clone credential for a project. Projects bound to
// a GitHub App installation get a short-lived installation token; other
// projects fall back to the legacy encrypted token, or no token (public repo).
func tokenProvider(st store.Store, app *github.App, masterKey []byte) func(context.Context, *models.Project) (string, error) {
	return func(ctx context.Context, project *models.Project) (string, error) {
		if project != nil && project.GitHubInstallationID > 0 {
			if app == nil {
				return "", errors.New("project uses a GitHub App installation but the GitHub App is not configured")
			}
			if _, err := st.GetGitHubInstallation(ctx, project.GitHubInstallationID); err != nil {
				return "", fmt.Errorf("GitHub App installation %d is no longer linked", project.GitHubInstallationID)
			}
			token, _, err := app.InstallationToken(ctx, project.GitHubInstallationID)
			if err != nil {
				return "", fmt.Errorf("mint installation token: %w", err)
			}
			return token, nil
		}
		conn, err := st.GetGitHubConnection(ctx)
		if errors.Is(err, store.ErrNotFound) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		if len(masterKey) != 32 {
			return "", errors.New("master key is required to decrypt the GitHub credential")
		}
		plain, err := crypto.DecryptAESGCM(masterKey, conn.TokenCiphertext)
		if err != nil {
			return "", errors.New("stored GitHub credential cannot be decrypted")
		}
		return string(plain), nil
	}
}
