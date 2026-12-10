package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/github"
	"github.com/arvedeploy/arvedeploy/internal/models"
	"github.com/arvedeploy/arvedeploy/internal/store"
)

func newGitHubTestServer(t *testing.T, st store.Store, token string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	authorized := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"login": "octocat"})
	})
	mux.HandleFunc("/user/repos", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"full_name": "acme/web", "private": true, "default_branch": "main", "permissions": map[string]bool{"push": true}},
			{"full_name": "acme/api", "private": false, "default_branch": "trunk"},
		})
	})
	mux.HandleFunc("/repos/acme/web/branches", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"name": "main", "protected": true},
			{"name": "release/v1"},
		})
	})
	return httptest.NewServer(mux)
}

func seedGitHubOwner(t *testing.T, st *store.MemoryStore, role models.RoleName) {
	t.Helper()
	if err := st.AddMembership(context.Background(), &models.Membership{
		ID: "m-" + string(role), UserID: "u1", Role: role, ScopeType: "global",
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGitHubConnectionStoresEncryptedTokenOnly(t *testing.T) {
	token := strings.Repeat("g", 40)
	gh := newGitHubTestServer(t, store.NewMemoryStore(), token)
	defer gh.Close()
	st := store.NewMemoryStore()
	seedGitHubOwner(t, st, models.RoleOwner)
	srv := newTestServer(t, st)
	srv.GitHub = github.New(gh.URL)
	cookie, csrf := attachSession(t, srv, "u1")

	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/github/connection", nil)
	getReq.AddCookie(cookie)
	getRec := httptest.NewRecorder()
	srv.Router().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), `"connected":false`) {
		t.Fatalf("expected disconnected state, got %d: %s", getRec.Code, getRec.Body.String())
	}

	body := strings.NewReader(`{"token":"` + token + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/github/connection", body)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("connect failed: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), token) {
		t.Fatal("response leaked the GitHub token")
	}

	conn, err := st.GetGitHubConnection(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if conn.Account != "octocat" {
		t.Fatalf("unexpected account %q", conn.Account)
	}
	if string(conn.TokenCiphertext) == token || strings.Contains(string(conn.TokenCiphertext), token) {
		t.Fatal("token was stored in plaintext")
	}

	getRec = httptest.NewRecorder()
	srv.Router().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), `"account":"octocat"`) {
		t.Fatalf("expected connected account, got %d: %s", getRec.Code, getRec.Body.String())
	}
	if strings.Contains(getRec.Body.String(), token) {
		t.Fatal("connection response leaked the GitHub token")
	}

	// Audit logs must not contain the credential.
	audits, _ := st.ListAuditLogs(context.Background(), 20)
	for _, a := range audits {
		if strings.Contains(a.MetadataJSON, token) {
			t.Fatal("audit log leaked the GitHub token")
		}
	}
}

func TestGitHubConnectRejectsInvalidToken(t *testing.T) {
	token := strings.Repeat("g", 40)
	gh := newGitHubTestServer(t, store.NewMemoryStore(), token)
	defer gh.Close()
	st := store.NewMemoryStore()
	seedGitHubOwner(t, st, models.RoleOwner)
	srv := newTestServer(t, st)
	srv.GitHub = github.New(gh.URL)
	cookie, csrf := attachSession(t, srv, "u1")

	for _, payload := range []string{
		`{"token":"short"}`,
		`{"token":"` + token[:20] + ` ` + token[20:] + `"}`,
		`{"token":"` + strings.Repeat("x", 40) + `"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/github/connection", strings.NewReader(payload))
		req.AddCookie(cookie)
		req.Header.Set("X-CSRF-Token", csrf)
		rec := httptest.NewRecorder()
		srv.Router().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %q, got %d: %s", payload, rec.Code, rec.Body.String())
		}
		if _, err := st.GetGitHubConnection(context.Background()); err == nil {
			t.Fatal("invalid token must not be stored")
		}
	}
}

func TestGitHubListReposAndBranches(t *testing.T) {
	token := strings.Repeat("g", 40)
	gh := newGitHubTestServer(t, store.NewMemoryStore(), token)
	defer gh.Close()
	st := store.NewMemoryStore()
	seedGitHubOwner(t, st, models.RoleOwner)
	srv := newTestServer(t, st)
	srv.GitHub = github.New(gh.URL)
	cookie, csrf := attachSession(t, srv, "u1")

	connect := httptest.NewRequest(http.MethodPost, "/api/v1/github/connection", strings.NewReader(`{"token":"`+token+`"}`))
	connect.AddCookie(cookie)
	connect.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, connect)
	if rec.Code != http.StatusOK {
		t.Fatalf("connect failed: %d %s", rec.Code, rec.Body.String())
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/github/repos", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list repos failed: %d %s", rec.Code, rec.Body.String())
	}
	var reposResp struct {
		Repositories []github.Repo `json:"repositories"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reposResp); err != nil {
		t.Fatal(err)
	}
	if len(reposResp.Repositories) != 2 || reposResp.Repositories[0].FullName != "acme/web" {
		t.Fatalf("unexpected repositories: %+v", reposResp.Repositories)
	}
	if strings.Contains(rec.Body.String(), token) {
		t.Fatal("repository response leaked the token")
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/github/branches?repo=acme/web", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list branches failed: %d %s", rec.Code, rec.Body.String())
	}
	var branchResp struct {
		Branches []github.Branch `json:"branches"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &branchResp); err != nil {
		t.Fatal(err)
	}
	if len(branchResp.Branches) != 2 || branchResp.Branches[0].Name != "main" {
		t.Fatalf("unexpected branches: %+v", branchResp.Branches)
	}

	// Traversal-shaped repository names are rejected before any API call.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/github/branches?repo=../etc", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid repo, got %d", rec.Code)
	}
}

func TestGitHubConnectionRequiresOwner(t *testing.T) {
	token := strings.Repeat("g", 40)
	gh := newGitHubTestServer(t, store.NewMemoryStore(), token)
	defer gh.Close()
	st := store.NewMemoryStore()
	seedGitHubOwner(t, st, models.RoleDeveloper)
	srv := newTestServer(t, st)
	srv.GitHub = github.New(gh.URL)
	cookie, csrf := attachSession(t, srv, "u1")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/github/connection", strings.NewReader(`{"token":"`+token+`"}`))
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for developer, got %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := st.GetGitHubConnection(context.Background()); err == nil {
		t.Fatal("developer must not be able to store a GitHub connection")
	}
}

func TestGitHubDisconnectRemovesCredential(t *testing.T) {
	st := store.NewMemoryStore()
	seedGitHubOwner(t, st, models.RoleOwner)
	srv := newTestServer(t, st)
	cookie, csrf := attachSession(t, srv, "u1")
	if err := st.SaveGitHubConnection(context.Background(), &models.GitHubConnection{
		ID: "default", Account: "octocat", TokenCiphertext: []byte("cipher"), KeyVersion: 1, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/github/connection", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("disconnect failed: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := st.GetGitHubConnection(context.Background()); err != store.ErrNotFound {
		t.Fatalf("expected credential to be removed, got %v", err)
	}
}

func TestProjectBuildSettingsValidation(t *testing.T) {
	st := store.NewMemoryStore()
	seedGitHubOwner(t, st, models.RoleOwner)
	srv := newTestServer(t, st)
	cookie, csrf := attachSession(t, srv, "u1")

	create := func(payload string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/projects", strings.NewReader(payload))
		req.AddCookie(cookie)
		req.Header.Set("X-CSRF-Token", csrf)
		rec := httptest.NewRecorder()
		srv.Router().ServeHTTP(rec, req)
		return rec
	}

	rec := create(`{"name":"Web","slug":"web","preset":"react-static","repo_full_name":"acme/web","branch":"main","output_dir":"build/client"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", rec.Code, rec.Body.String())
	}
	var project models.Project
	if err := json.Unmarshal(rec.Body.Bytes(), &project); err != nil {
		t.Fatal(err)
	}
	if project.OutputDir != "build/client" {
		t.Fatalf("output_dir not persisted: %q", project.OutputDir)
	}

	rec = create(`{"name":"Bad","slug":"bad","preset":"react-static","repo_full_name":"acme/bad","branch":"main","output_dir":"../etc"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected traversal output_dir to be rejected, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = create(`{"name":"API","slug":"api","preset":"go-binary","repo_full_name":"acme/api","branch":"main","build_target":"cmd/api"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create go project failed: %d %s", rec.Code, rec.Body.String())
	}
	var goProject models.Project
	if err := json.Unmarshal(rec.Body.Bytes(), &goProject); err != nil {
		t.Fatal(err)
	}
	if goProject.BuildTarget != "./cmd/api" {
		t.Fatalf("build_target not persisted: %q", goProject.BuildTarget)
	}

	for _, preset := range []string{"go-container", "go-react-embedded"} {
		rec = create(`{"name":"Unsupported","slug":"unsupported","preset":"` + preset + `"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("preset %s must be rejected, got %d: %s", preset, rec.Code, rec.Body.String())
		}
	}

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/projects/"+goProject.ID, strings.NewReader(`{"build_target":"../escape"}`))
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec = httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected traversal build_target to be rejected, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestTriggerSourceDeploymentAllowsEmptyCommit(t *testing.T) {
	st := store.NewMemoryStore()
	seedGitHubOwner(t, st, models.RoleOwner)
	_ = st.CreateProject(context.Background(), &models.Project{
		ID: "p1", Name: "Web", Slug: "web", RepoFullName: "acme/web", Branch: "main",
		Preset: models.PresetReactStatic, Status: "ready",
	})
	srv := newTestServer(t, st)
	cookie, csrf := attachSession(t, srv, "u1")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/p1/deployments", strings.NewReader(`{}`))
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected source deployment to be accepted, got %d: %s", rec.Code, rec.Body.String())
	}
	deps, _ := st.ListDeployments(context.Background(), "p1")
	if len(deps) != 1 || deps[0].CommitSHA != "" {
		t.Fatalf("expected queued deployment without a commit sha, got %+v", deps)
	}
}
