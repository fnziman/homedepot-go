// Package homedepot is a Go client for Home Depot's internal customer order
// history API (the same endpoints the homedepot.com purchase-history page
// itself calls). Authentication is cookie replay: the caller exports their
// browser cookies to a JSON file after logging in, and the client decodes
// the THD_CUSTOMER cookie for the auth token.
//
// The API is unofficial and endpoint drift is possible. Callers should treat
// 4xx responses as either auth expiration (AuthError) or schema changes.
//
// This client is inspired by the schema mapping in
// https://github.com/joshellissh/homedepot-history (MIT).
package homedepot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// Configurable defaults.
const (
	DefaultBaseURL  = "https://www.homedepot.com"
	DefaultTimezone = "America/New_York"

	defaultTimeout  = 30 * time.Second
	defaultPageSize = 100
	pagePauseDelay  = 200 * time.Millisecond
)

// Config is the constructor parameter for NewClient / NewClientWithCredentials.
// Every field is optional; sensible defaults are applied for empty values.
//
// Design intent: matches the ClientConfig / Config pattern used by the sibling
// clients walmart-client-go and costco-go so callers (itemize) can wire all
// three the same way.
type Config struct {
	// CookieFile is the path to a JSON cookie jar exported from a logged-in
	// browser session. Only consulted by NewClient. Empty means use the
	// canonical location (DefaultCookiePath()).
	CookieFile string

	// Logger receives structured client-side diagnostics. Nil means a no-op
	// logger — callers who want visibility should always pass a real
	// *slog.Logger (typically the caller's own scoped provider logger).
	Logger *slog.Logger

	// HTTPClient overrides the default outbound HTTP client. Useful for
	// injecting a transport with rate limiting or tracing. Nil means the
	// default (30s timeout).
	HTTPClient *http.Client

	// BaseURL overrides the API host. Empty means DefaultBaseURL. Primarily
	// used by tests pointing at an httptest.Server.
	BaseURL string

	// Timezone is the IANA timezone string sent on every request. Empty means
	// DefaultTimezone.
	Timezone string

	// PageSize is the /orderhistory page size. Zero or negative means 100.
	PageSize int
}

// Client is the Home Depot API client.
type Client struct {
	baseURL  string
	http     *http.Client
	logger   *slog.Logger
	creds    Credentials
	cookies  []Cookie
	timezone string
	pageSize int
}

// NewClient reads cookies from cfg.CookieFile (defaulting to
// DefaultCookiePath() when empty), decodes the THD_CUSTOMER cookie for auth,
// and returns a ready-to-use Client. This is the canonical constructor.
func NewClient(cfg Config) (*Client, error) {
	path := cfg.CookieFile
	if path == "" {
		p, err := DefaultCookiePath()
		if err != nil {
			return nil, err
		}
		path = p
	}
	creds, cookies, err := LoadFromFile(path)
	if err != nil {
		return nil, err
	}
	return NewClientWithCredentials(creds, cookies, cfg), nil
}

// NewClientWithCredentials builds a Client from already-loaded credentials +
// cookies. Use this when cookies come from somewhere other than a JSON file
// on disk (a secret manager, an env var, a unit test, etc.). cfg.CookieFile
// is ignored on this path.
func NewClientWithCredentials(creds Credentials, cookies []Cookie, cfg Config) *Client {
	c := &Client{
		baseURL:  DefaultBaseURL,
		http:     &http.Client{Timeout: defaultTimeout},
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		creds:    creds,
		cookies:  cookies,
		timezone: DefaultTimezone,
		pageSize: defaultPageSize,
	}
	if cfg.Logger != nil {
		c.logger = cfg.Logger
	}
	if cfg.HTTPClient != nil {
		c.http = cfg.HTTPClient
	}
	if cfg.BaseURL != "" {
		c.baseURL = cfg.BaseURL
	}
	if cfg.Timezone != "" {
		c.timezone = cfg.Timezone
	}
	if cfg.PageSize > 0 {
		c.pageSize = cfg.PageSize
	}
	return c
}

// UserID returns the userId extracted from the THD_CUSTOMER cookie.
func (c *Client) UserID() string { return c.creds.UserID }

// HealthCheck issues a small /orderhistory call to verify auth works. It
// returns nil on success and an AuthError, ErrRateLimited, or APIError on
// the various failure modes.
func (c *Client) HealthCheck(ctx context.Context) error {
	end := time.Now().UTC()
	start := end.Add(-24 * time.Hour)
	_, err := c.fetchHistoryPage(ctx, start, end, 1, 1)
	return err
}

// doPost issues a POST with the shared auth headers and cookies attached.
// Non-2xx responses are mapped to AuthError / ErrRateLimited / APIError.
func (c *Client) doPost(ctx context.Context, path string, body any) ([]byte, error) {
	reqBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	url := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("channelId", "1")
	req.Header.Set("channel", "desktop")
	req.Header.Set("X-Client-App", "PHX-Desktop")
	req.Header.Set("Client", "ocm_pd_experience_customer-account-orders-purchases")
	req.Header.Set("Authorization", c.creds.AuthToken)
	for _, ck := range c.cookies {
		req.AddCookie(&http.Cookie{Name: ck.Name, Value: ck.Value})
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	switch resp.StatusCode {
	case http.StatusOK:
		return respBody, nil
	case http.StatusTooManyRequests:
		return nil, ErrRateLimited
	case http.StatusUnauthorized, http.StatusForbidden:
		// Home Depot has been observed returning 403 for both auth failures
		// and rate limits. Sniff the body to disambiguate.
		if bytes.Contains(bytes.ToLower(respBody), []byte("rate limit")) {
			return nil, ErrRateLimited
		}
		return nil, &AuthError{StatusCode: resp.StatusCode, Body: string(respBody)}
	default:
		return nil, &APIError{StatusCode: resp.StatusCode, Body: string(respBody)}
	}
}
