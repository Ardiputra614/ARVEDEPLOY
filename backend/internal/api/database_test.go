package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/arvedeploy/arvedeploy/internal/crypto"
	"github.com/arvedeploy/arvedeploy/internal/models"
	"github.com/arvedeploy/arvedeploy/internal/store"
	"github.com/arvedeploy/arvedeploy/internal/toolchain"
)

func TestProvisionDatabaseFlow(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()
	_ = st.CreateProject(ctx, &models.Project{ID: "proj_ab12", Name: "Blog", Slug: "blog", Preset: models.PresetLaravel, Status: "active"})
	_ = st.AddMembership(ctx, &models.Membership{ID: "m1", UserID: "owner", Role: models.RoleOwner, ScopeType: "global"})
	_ = st.AddMembership(ctx, &models.Membership{ID: "m2", UserID: "dev", Role: models.RoleDeveloper, ScopeType: "global"})
	srv := newTestServer(t, st)

	var mu sync.Mutex
	mariadbReady := false
	var calls []string
	installed := make(chan struct{}, 4)
	srv.Toolchains = &toolchain.Manager{
		Run: func(_ context.Context, args ...string) ([]byte, error) {
			mu.Lock()
			defer mu.Unlock()
			calls = append(calls, strings.Join(args, " "))
			switch args[0] {
			case "status":
				if mariadbReady {
					return []byte(`[{"name":"mariadb","installed":true,"version":"MariaDB 10.11.8 (running)","state":"ready"}]`), nil
				}
				return []byte(`[{"name":"mariadb","installed":false,"state":"missing"}]`), nil
			case "install":
				return nil, nil
			case "create":
				return []byte("{\"host\":\"127.0.0.1\",\"port\":3306,\"database\":\"arv_ab12\",\"username\":\"arv_ab12\",\"password\":\"Secret123Secret123Secret123Secre\"}\n"), nil
			}
			return nil, nil
		},
		OnDone: func(string, error) { installed <- struct{}{} },
	}
	sessions := map[string][2]string{}
	for _, u := range []string{"owner", "dev"} {
		c, csrf := attachSession(t, srv, u)
		sessions[u] = [2]string{c.Value, csrf}
	}
	post := func(user string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/proj_ab12/database", nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: sessions[user][0]})
		req.Header.Set("X-CSRF-Token", sessions[user][1])
		rec := httptest.NewRecorder()
		srv.Router().ServeHTTP(rec, req)
		return rec
	}

	if rec := post("dev"); rec.Code != http.StatusForbidden {
		t.Fatalf("developer must not create databases, got %d", rec.Code)
	}
	if rec := post("owner"); rec.Code != http.StatusAccepted {
		t.Fatalf("missing MariaDB must start an install (202), got %d %s", rec.Code, rec.Body.String())
	}
	<-installed
	mu.Lock()
	mariadbReady = true
	mu.Unlock()

	rec := post("owner")
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"database":"arv_ab12"`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "Secret123") {
		t.Fatal("the password must not be returned")
	}
	vars, _ := st.ListEnvVars(ctx, "proj_ab12")
	got := map[string]string{}
	for _, v := range vars {
		plain, err := crypto.DecryptAESGCM(srv.MasterKey, v.Ciphertext)
		if err != nil {
			t.Fatal(err)
		}
		got[v.Key] = string(plain)
		if v.Key == "DB_PASSWORD" && strings.Contains(v.MaskedVal, "Secret123") {
			t.Fatal("masked value leaks the password")
		}
	}
	want := map[string]string{"DB_CONNECTION": "mysql", "DB_HOST": "127.0.0.1", "DB_PORT": "3306",
		"DB_DATABASE": "arv_ab12", "DB_USERNAME": "arv_ab12", "DB_PASSWORD": "Secret123Secret123Secret123Secre"}
	if _, ok := got["ARVEDEPLOY_DATABASE"]; ok {
		t.Error("reserved ARVEDEPLOY_ variables must not be stored (the runtime refuses them)")
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}

	mu.Lock()
	before := len(calls)
	mu.Unlock()
	if rec := post("owner"); rec.Code != http.StatusOK {
		t.Fatalf("second call must report the existing database, got %d", rec.Code)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, c := range calls[before:] {
		if strings.HasPrefix(c, "create") {
			t.Fatal("second call must not reset the password")
		}
	}
}
