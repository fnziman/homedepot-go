package homedepot

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// testCreds is what fakeCustomerCookie decodes into.
var testCreds = Credentials{
	UserID:            "test-user-000",
	AuthToken:         "fake-auth-token",
	CustomerAccountID: "acct-000",
}

// newTestClient returns a Client wired to the given handler and stub creds.
func newTestClient(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	client := NewClientWithCredentials(
		testCreds,
		[]Cookie{{Name: "THD_CUSTOMER", Value: fakeCustomerCookie}, {Name: "session-id", Value: "sess-000"}},
		Config{BaseURL: srv.URL},
	)
	return client, srv
}

func TestDoPost_SetsRequiredHeadersAndCookies(t *testing.T) {
	var gotReq *http.Request
	client, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotReq = r
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	defer srv.Close()

	_, err := client.doPost(context.Background(), "/some/path", map[string]string{"hello": "world"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Required Home Depot headers.
	wantHeaders := map[string]string{
		"Accept":       "application/json",
		"Content-Type": "application/json",
		"Channelid":    "1",
		"Channel":      "desktop",
		"X-Client-App": "PHX-Desktop",
		"Client":       "ocm_pd_experience_customer-account-orders-purchases",
		"Authorization": "fake-auth-token",
	}
	for k, want := range wantHeaders {
		if got := gotReq.Header.Get(k); got != want {
			t.Errorf("header %s = %q, want %q", k, got, want)
		}
	}

	// Cookies.
	wantCookies := map[string]string{
		"THD_CUSTOMER": fakeCustomerCookie,
		"session-id":   "sess-000",
	}
	for _, ck := range gotReq.Cookies() {
		if want, ok := wantCookies[ck.Name]; ok {
			if ck.Value != want {
				t.Errorf("cookie %s = %q, want %q", ck.Name, ck.Value, want)
			}
			delete(wantCookies, ck.Name)
		}
	}
	for name := range wantCookies {
		t.Errorf("expected cookie %s was not sent", name)
	}

	// Method.
	if gotReq.Method != http.MethodPost {
		t.Errorf("method = %s, want POST", gotReq.Method)
	}
}

func TestDoPost_Unauthorized_ReturnsAuthError(t *testing.T) {
	client, srv := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"invalid session"}`)
	})
	defer srv.Close()

	_, err := client.doPost(context.Background(), "/x", struct{}{})
	var authErr *AuthError
	if !errors.As(err, &authErr) {
		t.Fatalf("expected *AuthError, got %T: %v", err, err)
	}
	if authErr.StatusCode != http.StatusUnauthorized {
		t.Errorf("StatusCode = %d, want 401", authErr.StatusCode)
	}
	if !strings.Contains(authErr.Error(), "re-export cookies") {
		t.Errorf("error message should hint at cookie re-export; got %q", authErr.Error())
	}
}

func TestDoPost_Forbidden_WithoutRateLimitBody_ReturnsAuthError(t *testing.T) {
	client, srv := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `not authorized`)
	})
	defer srv.Close()

	_, err := client.doPost(context.Background(), "/x", struct{}{})
	var authErr *AuthError
	if !errors.As(err, &authErr) {
		t.Fatalf("expected *AuthError for plain 403, got %T: %v", err, err)
	}
}

func TestDoPost_Forbidden_WithRateLimitBody_ReturnsRateLimited(t *testing.T) {
	client, srv := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"API rate limit exceeded, retry later"}`)
	})
	defer srv.Close()

	_, err := client.doPost(context.Background(), "/x", struct{}{})
	if !errors.Is(err, ErrRateLimited) {
		t.Errorf("expected ErrRateLimited on 403 with rate-limit body, got %v", err)
	}
}

func TestDoPost_TooManyRequests(t *testing.T) {
	client, srv := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})
	defer srv.Close()

	_, err := client.doPost(context.Background(), "/x", struct{}{})
	if !errors.Is(err, ErrRateLimited) {
		t.Errorf("expected ErrRateLimited on 429, got %v", err)
	}
}

func TestDoPost_ServerError_ReturnsAPIError(t *testing.T) {
	client, srv := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `oops`)
	})
	defer srv.Close()

	_, err := client.doPost(context.Background(), "/x", struct{}{})
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.StatusCode != http.StatusInternalServerError {
		t.Errorf("StatusCode = %d, want 500", apiErr.StatusCode)
	}
}

func TestClient_UserID(t *testing.T) {
	client := NewClientWithCredentials(testCreds, nil, Config{})
	if got := client.UserID(); got != "test-user-000" {
		t.Errorf("UserID() = %q, want test-user-000", got)
	}
}

func TestNewClient_LoadsFromCookieFile(t *testing.T) {
	client, err := NewClient(Config{CookieFile: "testdata/cookies_valid.json"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client.UserID() != "test-user-000" {
		t.Errorf("UserID() = %q, want test-user-000", client.UserID())
	}
}
