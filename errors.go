package homedepot

import (
	"errors"
	"fmt"
)

// ErrMissingCustomerCookie is returned when the cookie jar does not contain a
// THD_CUSTOMER cookie — usually because the user exported cookies while
// logged out.
var ErrMissingCustomerCookie = errors.New("THD_CUSTOMER cookie not found in jar; export cookies while logged in to homedepot.com")

// ErrEmptyCookieFile is returned when the cookies file parses but has no
// entries.
var ErrEmptyCookieFile = errors.New("cookie file is empty")

// ErrRateLimited is returned when Home Depot's API rejects a request as
// rate-limited. Callers can back off and retry.
var ErrRateLimited = errors.New("home depot API rate-limited the request")

// AuthError signals the request was rejected as unauthenticated (typically
// 401 or 403). Usually means the exported cookies have expired or an MFA
// step-up has invalidated the session — the user needs to log in again and
// re-export cookies.
type AuthError struct {
	StatusCode int
	Body       string
}

func (e *AuthError) Error() string {
	return fmt.Sprintf("home depot auth failed (status %d): re-export cookies from a fresh logged-in session (body: %s)",
		e.StatusCode, truncate(e.Body, 200))
}

// APIError is a non-auth HTTP error from the Home Depot API.
type APIError struct {
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("home depot API returned status %d: %s", e.StatusCode, truncate(e.Body, 200))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
