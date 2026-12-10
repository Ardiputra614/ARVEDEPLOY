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

var (
	ErrUnauthorized = errors.New("github token is invalid or expired")
	ErrForbidden    = errors.New("github token lacks the required permission")
	ErrNotFound     = errors.New("github repository was not found")
)

const defaultBaseURL = "https://api.github.com"

// Repo is the subset of a GitHub repository returned to the dashboard.
type Repo struct {
	FullName      string          `json:"full_name"`
	Private       bool            `json:"private"`
	Archived      bool            `json:"archived"`
	DefaultBranch string          `json:"default_branch"`
	Permissions   map[string]bool `json:"permissions,omitempty"`
}

// Branch is the subset of a GitHub branch returned to the dashboard.
type Branch struct {
	Name      string `json:"name"`
	Protected bool   `json:"protected"`
}

// Client is a minimal GitHub REST client. BaseURL is injectable for tests and
// for GitHub Enterprise-compatible endpoints.
type Client struct {
	BaseURL  string
	HTTP     *http.Client
	MaxPages int
}

func New(baseURL string) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultBaseURL
	}
	return &Client{
		BaseURL:  strings.TrimRight(baseURL, "/"),
		HTTP:     &http.Client{Timeout: 20 * time.Second},
		MaxPages: 3,
	}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (c *Client) get(ctx context.Context, token, path string, query url.Values, out any) (*http.Response, error) {
	base := c.BaseURL
	if base == "" {
		base = defaultBaseURL
	}
	u := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "ARVEDEPLOY")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("github api request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			return resp, ErrUnauthorized
		case http.StatusForbidden:
			return resp, ErrForbidden
		case http.StatusNotFound:
			return resp, ErrNotFound
		default:
			return resp, fmt.Errorf("github api returned status %d", resp.StatusCode)
		}
	}
	if out != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
			return resp, fmt.Errorf("decode github response: %w", err)
		}
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<20))
	}
	return resp, nil
}

// Identify returns the login for the authenticated token.
func (c *Client) Identify(ctx context.Context, token string) (string, error) {
	var body struct {
		Login string `json:"login"`
	}
	if _, err := c.get(ctx, token, "/user", nil, &body); err != nil {
		return "", err
	}
	if body.Login == "" {
		return "", errors.New("github api returned an empty account login")
	}
	return body.Login, nil
}

// User is the authenticated GitHub account behind a user access token.
type User struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
}

// CurrentUser returns the account for a user access token.
func (c *Client) CurrentUser(ctx context.Context, token string) (*User, error) {
	var u User
	if _, err := c.get(ctx, token, "/user", nil, &u); err != nil {
		return nil, err
	}
	if u.ID <= 0 || u.Login == "" {
		return nil, errors.New("github api returned an incomplete user")
	}
	return &u, nil
}

// ListRepos returns repositories visible to the token, newest first, up to
// MaxPages*100 entries.
func (c *Client) ListRepos(ctx context.Context, token string) ([]Repo, error) {
	pages := c.MaxPages
	if pages <= 0 {
		pages = 1
	}
	var all []Repo
	for page := 1; page <= pages; page++ {
		q := url.Values{
			"per_page":    {"100"},
			"page":        {fmt.Sprint(page)},
			"sort":        {"updated"},
			"affiliation": {"owner,collaborator,organization_member"},
		}
		var batch []Repo
		if _, err := c.get(ctx, token, "/user/repos", q, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < 100 {
			break
		}
	}
	return all, nil
}

// ListBranches returns branches for owner/name, up to MaxPages*100 entries.
func (c *Client) ListBranches(ctx context.Context, token, owner, name string) ([]Branch, error) {
	if err := validateRepoPart(owner); err != nil {
		return nil, err
	}
	if err := validateRepoPart(name); err != nil {
		return nil, err
	}
	pages := c.MaxPages
	if pages <= 0 {
		pages = 1
	}
	var all []Branch
	for page := 1; page <= pages; page++ {
		q := url.Values{"per_page": {"100"}, "page": {fmt.Sprint(page)}}
		var batch []Branch
		if _, err := c.get(ctx, token, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name)+"/branches", q, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < 100 {
			break
		}
	}
	return all, nil
}

func validateRepoPart(v string) error {
	if v == "" || v == "." || v == ".." || strings.Contains(v, "..") || len(v) > 100 {
		return errors.New("invalid repository name")
	}
	for _, r := range v {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
		default:
			return errors.New("invalid repository name")
		}
	}
	return nil
}
