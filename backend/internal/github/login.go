package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultLoginURL = "https://github.com"

const deviceGrantType = "urn:ietf:params:oauth:grant-type:device_code"

var (
	ErrAuthorizationPending = errors.New("authorization pending")
	ErrAccessDenied         = errors.New("github login was denied")
	ErrDeviceCodeExpired    = errors.New("github device code expired")
)

// Login talks to github.com for user sign-in. It supports the device flow
// (CLI and headless dashboards) and the web authorization-code flow.
// Both use the GitHub App's client ID; the client secret is needed only for
// the web flow.
type Login struct {
	BaseURL      string
	ClientID     string
	ClientSecret string
	HTTP         *http.Client
	Sleep        func(context.Context, time.Duration) error
}

// DeviceCode is returned to the user: show UserCode and send them to VerificationURI.
type DeviceCode struct {
	DeviceCode      string        `json:"device_code"`
	UserCode        string        `json:"user_code"`
	VerificationURI string        `json:"verification_uri"`
	ExpiresIn       int           `json:"expires_in"`
	Interval        int           `json:"interval"`
	pollInterval    time.Duration `json:"-"`
}

func (l *Login) base() string {
	if strings.TrimSpace(l.BaseURL) == "" {
		return defaultLoginURL
	}
	return strings.TrimRight(l.BaseURL, "/")
}

func (l *Login) httpClient() *http.Client {
	if l.HTTP != nil {
		return l.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (l *Login) postForm(ctx context.Context, path string, form url.Values, out any) error {
	if strings.TrimSpace(l.ClientID) == "" {
		return errors.New("github client id is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.base()+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ARVEDEPLOY")
	resp, err := l.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("github login request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("github login returned status %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

// StartDeviceFlow requests a device and user code.
func (l *Login) StartDeviceFlow(ctx context.Context) (*DeviceCode, error) {
	var dc DeviceCode
	if err := l.postForm(ctx, "/login/device/code", url.Values{"client_id": {l.ClientID}}, &dc); err != nil {
		return nil, err
	}
	if dc.DeviceCode == "" || dc.UserCode == "" || dc.VerificationURI == "" {
		return nil, errors.New("github returned an incomplete device code response")
	}
	interval := dc.Interval
	if interval <= 0 {
		interval = 5
	}
	dc.pollInterval = time.Duration(interval) * time.Second
	return &dc, nil
}

// PollDeviceFlow waits until the user approves, denies, or the code expires,
// and returns the user access token. It honors slow_down by adding 5 seconds.
func (l *Login) PollDeviceFlow(ctx context.Context, dc *DeviceCode) (string, error) {
	interval := dc.pollInterval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	deadline := time.Now().Add(time.Duration(dc.ExpiresIn) * time.Second)
	if dc.ExpiresIn <= 0 {
		deadline = time.Now().Add(15 * time.Minute)
	}
	sleep := l.Sleep
	if sleep == nil {
		sleep = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		}
	}
	for {
		if time.Now().After(deadline) {
			return "", ErrDeviceCodeExpired
		}
		if err := sleep(ctx, interval); err != nil {
			return "", err
		}
		token, err := l.exchangeDeviceCode(ctx, dc.DeviceCode)
		switch {
		case err == nil:
			return token, nil
		case errors.Is(err, ErrAuthorizationPending):
			continue
		case errors.Is(err, errSlowDown):
			interval += 5 * time.Second
			continue
		default:
			return "", err
		}
	}
}

// ErrSlowDown means the caller polled too fast and must add 5 seconds.
var ErrSlowDown = errors.New("github asked to slow down polling")

var errSlowDown = ErrSlowDown

// ExchangeDeviceCode makes one token request for a device code. It returns
// ErrAuthorizationPending or ErrSlowDown while the user has not finished,
// which lets an HTTP API poll on behalf of a browser one request at a time.
func (l *Login) ExchangeDeviceCode(ctx context.Context, deviceCode string) (string, error) {
	if strings.TrimSpace(deviceCode) == "" {
		return "", errors.New("missing device code")
	}
	return l.exchangeDeviceCode(ctx, deviceCode)
}

func (l *Login) exchangeDeviceCode(ctx context.Context, deviceCode string) (string, error) {
	var body struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	form := url.Values{
		"client_id":   {l.ClientID},
		"device_code": {deviceCode},
		"grant_type":  {deviceGrantType},
	}
	if err := l.postForm(ctx, "/login/oauth/access_token", form, &body); err != nil {
		return "", err
	}
	if body.AccessToken != "" {
		return body.AccessToken, nil
	}
	switch body.Error {
	case "authorization_pending":
		return "", ErrAuthorizationPending
	case "slow_down":
		return "", errSlowDown
	case "expired_token":
		return "", ErrDeviceCodeExpired
	case "access_denied":
		return "", ErrAccessDenied
	case "":
		return "", errors.New("github returned no access token")
	default:
		return "", fmt.Errorf("github device login failed: %s", body.Error)
	}
}

// AuthorizeURL builds the web sign-in URL. state must be single-use and
// checked on callback to prevent login CSRF.
func (l *Login) AuthorizeURL(state, redirectURI string) (string, error) {
	if strings.TrimSpace(l.ClientID) == "" {
		return "", errors.New("github client id is not configured")
	}
	if strings.TrimSpace(redirectURI) == "" || strings.TrimSpace(state) == "" {
		return "", errors.New("redirect uri and state are required")
	}
	q := url.Values{
		"client_id":    {l.ClientID},
		"redirect_uri": {redirectURI},
		"state":        {state},
	}
	return l.base() + "/login/oauth/authorize?" + q.Encode(), nil
}

// ExchangeCode trades the callback code for a user access token.
func (l *Login) ExchangeCode(ctx context.Context, code, redirectURI string) (string, error) {
	if l.ClientSecret == "" {
		return "", errors.New("github client secret is not configured")
	}
	if code == "" {
		return "", errors.New("missing authorization code")
	}
	var body struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	form := url.Values{
		"client_id":     {l.ClientID},
		"client_secret": {l.ClientSecret},
		"code":          {code},
		"redirect_uri":  {redirectURI},
	}
	if err := l.postForm(ctx, "/login/oauth/access_token", form, &body); err != nil {
		return "", err
	}
	if body.AccessToken == "" {
		return "", fmt.Errorf("github code exchange failed: %s", body.Error)
	}
	return body.AccessToken, nil
}
