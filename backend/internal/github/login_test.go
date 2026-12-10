package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func fakeLogin(t *testing.T, handler http.HandlerFunc) *Login {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &Login{BaseURL: srv.URL, ClientID: "Iv1.test", ClientSecret: "s3cret", Sleep: func(context.Context, time.Duration) error { return nil }}
}

func TestDeviceFlowPollsUntilApproved(t *testing.T) {
	polls := 0
	l := fakeLogin(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/login/device/code":
			_, _ = w.Write([]byte(`{"device_code":"dev123","user_code":"ABCD-1234","verification_uri":"https://github.com/login/device","expires_in":900,"interval":1}`))
		case "/login/oauth/access_token":
			if r.Form.Get("grant_type") != deviceGrantType || r.Form.Get("device_code") != "dev123" {
				t.Errorf("bad form: %v", r.Form)
			}
			polls++
			if polls == 1 {
				_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
				return
			}
			if polls == 2 {
				_, _ = w.Write([]byte(`{"error":"slow_down"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"gho_ok"}`))
		}
	})
	dc, err := l.StartDeviceFlow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if dc.UserCode != "ABCD-1234" || dc.VerificationURI != "https://github.com/login/device" {
		t.Fatalf("unexpected device code: %+v", dc)
	}
	token, err := l.PollDeviceFlow(context.Background(), dc)
	if err != nil {
		t.Fatal(err)
	}
	if token != "gho_ok" || polls != 3 {
		t.Fatalf("token=%q polls=%d", token, polls)
	}
}

func TestDeviceFlowDenied(t *testing.T) {
	l := fakeLogin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login/oauth/access_token" {
			_, _ = w.Write([]byte(`{"error":"access_denied"}`))
			return
		}
		_, _ = w.Write([]byte(`{"device_code":"d","user_code":"U","verification_uri":"https://x","expires_in":60,"interval":1}`))
	})
	dc, _ := l.StartDeviceFlow(context.Background())
	if _, err := l.PollDeviceFlow(context.Background(), dc); err != ErrAccessDenied {
		t.Fatalf("err = %v, want ErrAccessDenied", err)
	}
}

func TestDeviceFlowRejectsIncompleteResponse(t *testing.T) {
	l := fakeLogin(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"user_code":"U"}`))
	})
	if _, err := l.StartDeviceFlow(context.Background()); err == nil {
		t.Fatal("expected error for incomplete device code response")
	}
}

func TestAuthorizeURLAndCodeExchange(t *testing.T) {
	l := fakeLogin(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("client_secret") != "s3cret" || r.Form.Get("code") != "abc" {
			t.Errorf("bad exchange form: %v", r.Form)
		}
		_, _ = w.Write([]byte(`{"access_token":"gho_web"}`))
	})
	authURL, err := l.AuthorizeURL("st8", "https://arve.example.com/api/v1/auth/github/callback")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(u.Path, "/login/oauth/authorize") || u.Query().Get("state") != "st8" || u.Query().Get("client_id") != "Iv1.test" {
		t.Fatalf("unexpected authorize url: %s", authURL)
	}
	token, err := l.ExchangeCode(context.Background(), "abc", "https://arve.example.com/api/v1/auth/github/callback")
	if err != nil {
		t.Fatal(err)
	}
	if token != "gho_web" {
		t.Fatalf("token = %q", token)
	}
}

func TestWebFlowRequiresSecret(t *testing.T) {
	l := &Login{ClientID: "Iv1.test"}
	if _, err := l.ExchangeCode(context.Background(), "abc", "https://x"); err == nil {
		t.Fatal("expected error without client secret")
	}
}
