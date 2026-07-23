package homedepot

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Cookie is a single browser cookie the client will send on every request.
// Only Name and Value are strictly needed; Domain and Path are preserved for
// documentation but not used when serializing the outbound request.
type Cookie struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Domain string `json:"domain,omitempty"`
	Path   string `json:"path,omitempty"`
}

// Credentials is the identity + auth token extracted from the THD_CUSTOMER
// cookie. UserID is used to build the request URL; AuthToken is sent in the
// Authorization header on every request; CustomerAccountID is required for
// in-store order-details lookups.
type Credentials struct {
	UserID            string
	AuthToken         string
	CustomerAccountID string
}

// DefaultCookiePath returns the canonical on-disk location for the exported
// cookies file: $HOME/.homedepot-api/cookies.json.
func DefaultCookiePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".homedepot-api", "cookies.json"), nil
}

// LoadCookies reads and parses a cookie file from disk. Two JSON shapes are
// accepted so the file works with both bare-array exports and explicitly
// wrapped ones:
//
//	[{"name": "...", "value": "..."}, ...]
//	{"cookies": [{"name": "...", "value": "..."}, ...]}
func LoadCookies(path string) ([]Cookie, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read cookies %q: %w", path, err)
	}
	return parseCookies(data)
}

type cookieFileWrapped struct {
	Cookies []Cookie `json:"cookies"`
}

func parseCookies(data []byte) ([]Cookie, error) {
	var arr []Cookie
	if err := json.Unmarshal(data, &arr); err == nil && len(arr) > 0 {
		return arr, nil
	}
	var wrapped cookieFileWrapped
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return nil, fmt.Errorf("parse cookies: %w", err)
	}
	if len(wrapped.Cookies) == 0 {
		return nil, ErrEmptyCookieFile
	}
	return wrapped.Cookies, nil
}

// ExtractCustomerCookie returns the value of the THD_CUSTOMER cookie from a
// jar, or ErrMissingCustomerCookie if it is not present.
func ExtractCustomerCookie(cookies []Cookie) (string, error) {
	for _, c := range cookies {
		if c.Name == "THD_CUSTOMER" {
			return c.Value, nil
		}
	}
	return "", ErrMissingCustomerCookie
}

// DecodeCustomerCookie decodes a THD_CUSTOMER cookie value into Credentials.
//
// The cookie value is a dot-separated triple; the first segment is
// base64-encoded JSON of the form {"u": userId, "i": authToken, "t":
// customerAccountId}. Whitespace inside u and t is stripped (matches the
// reference implementation's behavior).
func DecodeCustomerCookie(value string) (Credentials, error) {
	if value == "" {
		return Credentials{}, ErrMissingCustomerCookie
	}
	first := strings.SplitN(value, ".", 2)[0]
	raw, err := decodeBase64Segment(first)
	if err != nil {
		return Credentials{}, fmt.Errorf("decode THD_CUSTOMER: %w", err)
	}
	var payload struct {
		U string `json:"u"`
		I string `json:"i"`
		T string `json:"t"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return Credentials{}, fmt.Errorf("parse THD_CUSTOMER payload: %w", err)
	}
	if payload.U == "" || payload.I == "" {
		return Credentials{}, fmt.Errorf("THD_CUSTOMER payload missing required fields (u or i)")
	}
	return Credentials{
		UserID:            stripWhitespace(payload.U),
		AuthToken:         payload.I,
		CustomerAccountID: stripWhitespace(payload.T),
	}, nil
}

// decodeBase64Segment handles both standard and URL-safe base64, with or
// without padding — real-world THD_CUSTOMER cookies have shown up in every
// variation.
func decodeBase64Segment(s string) ([]byte, error) {
	pad := func(v string) string {
		m := len(v) % 4
		if m == 0 {
			return v
		}
		return v + strings.Repeat("=", 4-m)
	}
	padded := pad(s)
	if data, err := base64.StdEncoding.DecodeString(padded); err == nil {
		return data, nil
	}
	if data, err := base64.URLEncoding.DecodeString(padded); err == nil {
		return data, nil
	}
	if data, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return data, nil
	}
	return base64.RawURLEncoding.DecodeString(s)
}

func stripWhitespace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r':
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// LoadFromFile is the convenience one-shot: reads the cookie jar at path,
// finds THD_CUSTOMER, decodes it, and returns everything the client needs.
func LoadFromFile(path string) (Credentials, []Cookie, error) {
	cookies, err := LoadCookies(path)
	if err != nil {
		return Credentials{}, nil, err
	}
	value, err := ExtractCustomerCookie(cookies)
	if err != nil {
		return Credentials{}, nil, err
	}
	creds, err := DecodeCustomerCookie(value)
	if err != nil {
		return Credentials{}, nil, err
	}
	return creds, cookies, nil
}
