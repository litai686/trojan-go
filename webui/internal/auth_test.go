package internal

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func newAuthForTest(t *testing.T, mode string) *Auth {
	t.Helper()
	db, err := OpenDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if mode == DaemonServer {
		if _, err := InitServerDB(db); err != nil {
			t.Fatal(err)
		}
	} else {
		if _, err := InitClientDB(db); err != nil {
			t.Fatal(err)
		}
	}
	return NewAuth(db, mode)
}

func loginForTest(t *testing.T, auth *Auth) *http.Cookie {
	t.Helper()
	token, err := auth.Token()
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]string{"token": token})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(string(body)))
	rec := httptest.NewRecorder()
	auth.Login(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d, body = %s", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.Cookie {
			return c
		}
	}
	t.Fatal("login did not set session cookie")
	return nil
}

func sessionAuthenticated(auth *Auth, cookie *http.Cookie) bool {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return auth.Authenticate(req)
}

func TestSessionCookieNeverExpires(t *testing.T) {
	for _, mode := range []string{DaemonClient, DaemonServer} {
		t.Run(mode, func(t *testing.T) {
			auth := newAuthForTest(t, mode)
			cookie := loginForTest(t, auth)
			if cookie.MaxAge != sessionCookieMaxAge {
				t.Fatalf("cookie MaxAge = %d, want %d", cookie.MaxAge, sessionCookieMaxAge)
			}
			if !cookie.Expires.IsZero() {
				t.Fatalf("cookie should not carry an expiry, got %v", cookie.Expires)
			}
			if !sessionAuthenticated(auth, cookie) {
				t.Fatal("fresh session should be accepted")
			}
			var stored string
			if err := auth.DB.QueryRow("SELECT token_hash FROM web_sessions").Scan(&stored); err != nil {
				t.Fatal(err)
			}
			if stored == cookie.Value {
				t.Fatal("session token should not be stored in plaintext")
			}
		})
	}
}

func TestLogoutRevokesOnlyCurrentSession(t *testing.T) {
	auth := newAuthForTest(t, DaemonServer)
	first := loginForTest(t, auth)
	second := loginForTest(t, auth)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.AddCookie(first)
	rec := httptest.NewRecorder()
	auth.Logout(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout status = %d", rec.Code)
	}
	cleared := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.Cookie && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("logout should clear the session cookie")
	}
	if sessionAuthenticated(auth, first) {
		t.Fatal("logged out session should be rejected")
	}
	if !sessionAuthenticated(auth, second) {
		t.Fatal("logout should not revoke another session")
	}
}

func TestRotateAndSetTokenRevokeSessions(t *testing.T) {
	auth := newAuthForTest(t, DaemonClient)
	oldToken, err := auth.Token()
	if err != nil {
		t.Fatal(err)
	}
	cookie := loginForTest(t, auth)

	newToken, err := auth.Rotate()
	if err != nil {
		t.Fatal(err)
	}
	if newToken == oldToken {
		t.Fatal("rotate should generate a new token")
	}
	if sessionAuthenticated(auth, cookie) {
		t.Fatal("rotate should revoke existing sessions")
	}

	cookie = loginForTest(t, auth)
	if err := auth.SetToken(newToken); err != nil {
		t.Fatal(err)
	}
	if !sessionAuthenticated(auth, cookie) {
		t.Fatal("setting the same token should keep existing sessions")
	}

	if err := auth.SetToken("manual-token"); err != nil {
		t.Fatal(err)
	}
	if sessionAuthenticated(auth, cookie) {
		t.Fatal("changing the token should revoke existing sessions")
	}
}
