package tests

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NandMade/logos-graph/internal/auth"
)

func newSessions(t *testing.T) *auth.Sessions {
	t.Helper()
	s, err := auth.NewSessions([]byte(strings.Repeat("k", 32)), false)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// sessionCookie issues a session for u and returns the cookie a browser would send.
func sessionCookie(t *testing.T, s *auth.Sessions, u auth.User) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := s.Issue(rec, u); err != nil {
		t.Fatal(err)
	}
	return rec.Result().Cookies()[0]
}

func TestSessionKeyLength(t *testing.T) {
	if _, err := auth.NewSessions([]byte("short"), false); err == nil {
		t.Fatal("short keys must be rejected")
	}
}

func TestSessionRoundTripAndTamper(t *testing.T) {
	s := newSessions(t)
	c := sessionCookie(t, s, auth.User{Sub: "auth0|1", Roles: []string{auth.RoleParent}})
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Error("session cookie must be HttpOnly and SameSite=Lax")
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(c)
	u, ok := s.Read(req)
	if !ok || u.Sub != "auth0|1" || !u.HasRole(auth.RoleParent) || u.IsAdmin() {
		t.Fatalf("round trip failed: %+v %v", u, ok)
	}

	// Flip a byte in the payload: signature must fail.
	bad := *c
	bad.Value = "x" + c.Value[1:]
	req = httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&bad)
	if _, ok := s.Read(req); ok {
		t.Fatal("tampered cookie accepted")
	}

	// A different key must not validate it.
	other, _ := auth.NewSessions([]byte(strings.Repeat("z", 32)), false)
	req = httptest.NewRequest("GET", "/", nil)
	req.AddCookie(c)
	if _, ok := other.Read(req); ok {
		t.Fatal("cookie validated under the wrong key")
	}
}

func TestSessionExpiry(t *testing.T) {
	s := newSessions(t)
	now := time.Now()
	s.Now = func() time.Time { return now }
	c := sessionCookie(t, s, auth.User{Sub: "u"})
	s.Now = func() time.Time { return now.Add(s.TTL + time.Minute) }
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(c)
	if _, ok := s.Read(req); ok {
		t.Fatal("expired session accepted")
	}
}

func TestSealPurposeSeparation(t *testing.T) {
	s := newSessions(t)
	v, _ := s.Seal(auth.FlowCookie, map[string]string{"sub": "attacker"})
	var u auth.User
	if err := s.Open(auth.SessionCookie, v, &u); err == nil {
		t.Fatal("a login-flow cookie must not be usable as a session")
	}
}

func TestCSRF(t *testing.T) {
	s := newSessions(t)
	a := &auth.User{Sub: "a", Exp: 1}
	b := &auth.User{Sub: "b", Exp: 1}
	tok := s.CSRFToken(a)
	if !s.CheckCSRF(a, tok) || s.CheckCSRF(b, tok) || s.CheckCSRF(a, "") || s.CheckCSRF(nil, tok) {
		t.Fatal("CSRF token must be bound to the session user")
	}
}

func TestSafeReturnTo(t *testing.T) {
	for in, want := range map[string]string{
		"/progress":           "/progress",
		"":                    "/",
		"https://evil.test":   "/",
		"//evil.test/x":       "/",
		"/\\evil.test":        "/",
		"/nodes/a?view=graph": "/nodes/a?view=graph",
	} {
		if got := auth.SafeReturnTo(in); got != want {
			t.Errorf("SafeReturnTo(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRequireUserAndRole(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })

	rec := httptest.NewRecorder()
	auth.RequireUser(ok).ServeHTTP(rec, httptest.NewRequest("GET", "/progress?student=1", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/login?return_to=%2Fprogress%3Fstudent%3D1" {
		t.Fatalf("anonymous GET should redirect to login, got %d %q", rec.Code, rec.Header().Get("Location"))
	}

	rec = httptest.NewRecorder()
	auth.RequireUser(ok).ServeHTTP(rec, httptest.NewRequest("POST", "/progress/x/y", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous POST should be 401, got %d", rec.Code)
	}

	parent := httptest.NewRequest("GET", "/admin", nil)
	parent = parent.WithContext(auth.WithUser(parent.Context(), &auth.User{Sub: "p", Roles: []string{auth.RoleParent}}))
	rec = httptest.NewRecorder()
	auth.RequireRole(auth.RoleAdmin, ok).ServeHTTP(rec, parent)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin should get 403, got %d", rec.Code)
	}
}
