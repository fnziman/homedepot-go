package homedepot

import (
	"errors"
	"path/filepath"
	"testing"
)

// fakeCustomerCookie is a THD_CUSTOMER value whose first (base64) segment
// decodes to {"u":"test-user-000","i":"fake-auth-token","t":"acct-000"}.
// Used across every test — no real user data is ever committed.
const fakeCustomerCookie = "eyJ1IjoidGVzdC11c2VyLTAwMCIsImkiOiJmYWtlLWF1dGgtdG9rZW4iLCJ0IjoiYWNjdC0wMDAifQ==.stub.stub"

func TestDecodeCustomerCookie_Valid(t *testing.T) {
	creds, err := DecodeCustomerCookie(fakeCustomerCookie)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if creds.UserID != "test-user-000" {
		t.Errorf("UserID = %q, want %q", creds.UserID, "test-user-000")
	}
	if creds.AuthToken != "fake-auth-token" {
		t.Errorf("AuthToken = %q, want %q", creds.AuthToken, "fake-auth-token")
	}
	if creds.CustomerAccountID != "acct-000" {
		t.Errorf("CustomerAccountID = %q, want %q", creds.CustomerAccountID, "acct-000")
	}
}

func TestDecodeCustomerCookie_StripsWhitespace(t *testing.T) {
	// Reference impl strips whitespace from u and t. Build a payload with
	// embedded whitespace to verify we do the same.
	// {"u":" test user 000 ","i":"tok","t":" acct 000 "}
	// base64: eyJ1IjoiIHRlc3QgdXNlciAwMDAgIiwiaSI6InRvayIsInQiOiIgYWNjdCAwMDAgIn0=
	cookie := "eyJ1IjoiIHRlc3QgdXNlciAwMDAgIiwiaSI6InRvayIsInQiOiIgYWNjdCAwMDAgIn0=.stub"
	creds, err := DecodeCustomerCookie(cookie)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if creds.UserID != "testuser000" {
		t.Errorf("UserID = %q, want %q", creds.UserID, "testuser000")
	}
	if creds.CustomerAccountID != "acct000" {
		t.Errorf("CustomerAccountID = %q, want %q", creds.CustomerAccountID, "acct000")
	}
}

func TestDecodeCustomerCookie_Empty(t *testing.T) {
	_, err := DecodeCustomerCookie("")
	if !errors.Is(err, ErrMissingCustomerCookie) {
		t.Errorf("expected ErrMissingCustomerCookie, got %v", err)
	}
}

func TestDecodeCustomerCookie_MalformedBase64(t *testing.T) {
	_, err := DecodeCustomerCookie("!!!not-base64!!!.stub")
	if err == nil {
		t.Fatal("expected error for garbage input")
	}
}

func TestDecodeCustomerCookie_MissingRequiredFields(t *testing.T) {
	// {"u":"","i":"","t":"acct-000"} — u and i are required
	// base64: eyJ1IjoiIiwiaSI6IiIsInQiOiJhY2N0LTAwMCJ9
	cookie := "eyJ1IjoiIiwiaSI6IiIsInQiOiJhY2N0LTAwMCJ9.stub"
	_, err := DecodeCustomerCookie(cookie)
	if err == nil {
		t.Fatal("expected error when u/i are empty")
	}
}

func TestExtractCustomerCookie(t *testing.T) {
	cookies := []Cookie{
		{Name: "session-id", Value: "sess-000"},
		{Name: "THD_CUSTOMER", Value: fakeCustomerCookie},
		{Name: "other", Value: "x"},
	}
	got, err := ExtractCustomerCookie(cookies)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != fakeCustomerCookie {
		t.Errorf("got %q, want %q", got, fakeCustomerCookie)
	}
}

func TestExtractCustomerCookie_Missing(t *testing.T) {
	_, err := ExtractCustomerCookie([]Cookie{{Name: "session-id", Value: "x"}})
	if !errors.Is(err, ErrMissingCustomerCookie) {
		t.Errorf("expected ErrMissingCustomerCookie, got %v", err)
	}
}

func TestLoadCookies_BareArray(t *testing.T) {
	cookies, err := LoadCookies(filepath.Join("testdata", "cookies_valid.json"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cookies) != 2 {
		t.Fatalf("expected 2 cookies, got %d", len(cookies))
	}
	if cookies[0].Name != "THD_CUSTOMER" {
		t.Errorf("cookies[0].Name = %q, want THD_CUSTOMER", cookies[0].Name)
	}
}

func TestLoadCookies_Wrapped(t *testing.T) {
	cookies, err := LoadCookies(filepath.Join("testdata", "cookies_wrapped.json"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cookies) != 1 {
		t.Fatalf("expected 1 cookie, got %d", len(cookies))
	}
}

func TestLoadFromFile_HappyPath(t *testing.T) {
	creds, cookies, err := LoadFromFile(filepath.Join("testdata", "cookies_valid.json"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if creds.UserID != "test-user-000" {
		t.Errorf("UserID = %q, want test-user-000", creds.UserID)
	}
	if len(cookies) != 2 {
		t.Errorf("expected 2 cookies threaded through, got %d", len(cookies))
	}
}

func TestLoadFromFile_NoCustomer(t *testing.T) {
	_, _, err := LoadFromFile(filepath.Join("testdata", "cookies_no_customer.json"))
	if !errors.Is(err, ErrMissingCustomerCookie) {
		t.Errorf("expected ErrMissingCustomerCookie, got %v", err)
	}
}

func TestLoadFromFile_Nonexistent(t *testing.T) {
	_, _, err := LoadFromFile(filepath.Join("testdata", "does-not-exist.json"))
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestDefaultCookiePath(t *testing.T) {
	p, err := DefaultCookiePath()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !filepath.IsAbs(p) {
		t.Errorf("expected absolute path, got %q", p)
	}
	if filepath.Base(p) != "cookies.json" {
		t.Errorf("expected filename cookies.json, got %q", filepath.Base(p))
	}
}
