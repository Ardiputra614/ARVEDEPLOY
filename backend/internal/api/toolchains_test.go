package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/arvedeploy/arvedeploy/internal/models"
	"github.com/arvedeploy/arvedeploy/internal/store"
	"github.com/arvedeploy/arvedeploy/internal/toolchain"
)

func TestToolchainEndpoints(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()
	_ = st.AddMembership(ctx, &models.Membership{ID: "m1", UserID: "owner", Role: models.RoleOwner, ScopeType: "global"})
	_ = st.AddMembership(ctx, &models.Membership{ID: "m2", UserID: "dev", Role: models.RoleDeveloper, ScopeType: "global"})
	srv := newTestServer(t, st)

	var mu sync.Mutex
	var installs []string
	done := make(chan struct{}, 1)
	srv.Toolchains = &toolchain.Manager{
		Run: func(_ context.Context, args ...string) ([]byte, error) {
			if args[0] == "install" {
				mu.Lock()
				installs = append(installs, args[1])
				mu.Unlock()
				return nil, nil
			}
			return []byte(`[{"name":"php","installed":false,"state":"missing"}]`), nil
		},
		OnDone: func(string, error) { done <- struct{}{} },
	}
	type sess struct {
		cookie *http.Cookie
		csrf   string
	}
	sessions := map[string]sess{}
	for _, u := range []string{"owner", "dev"} {
		c, csrf := attachSession(t, srv, u)
		sessions[u] = sess{c, csrf}
	}
	call := func(user, method, path string) *httptest.ResponseRecorder {
		cookie, csrf := sessions[user].cookie, sessions[user].csrf
		req := httptest.NewRequest(method, path, nil)
		req.AddCookie(cookie)
		req.Header.Set("X-CSRF-Token", csrf)
		rec := httptest.NewRecorder()
		srv.Router().ServeHTTP(rec, req)
		return rec
	}

	rec := call("dev", http.MethodGet, "/api/v1/toolchains")
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
	}
	var body struct{ Toolchains []toolchain.Toolchain }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Toolchains) != 1 || body.Toolchains[0].State != "missing" {
		t.Fatalf("unexpected body %s (%v)", rec.Body.String(), err)
	}

	if rec := call("dev", http.MethodPost, "/api/v1/toolchains/php/install"); rec.Code != http.StatusForbidden {
		t.Fatalf("developer must not install toolchains, got %d", rec.Code)
	}
	if rec := call("owner", http.MethodPost, "/api/v1/toolchains/ruby/install"); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown toolchain must be rejected, got %d", rec.Code)
	}
	if rec := call("owner", http.MethodPost, "/api/v1/toolchains/php/install"); rec.Code != http.StatusAccepted {
		t.Fatalf("owner install: %d %s", rec.Code, rec.Body.String())
	}
	<-done
	mu.Lock()
	defer mu.Unlock()
	if len(installs) != 1 || installs[0] != "php" {
		t.Fatalf("helper installs = %v", installs)
	}
}
