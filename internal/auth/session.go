// Package auth provides signed-cookie sessions, request middleware, and the
// Auth0 (OIDC) login flow. Public pages never require a session.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Roles carried in sessions. Assign them in Auth0 (RBAC) and expose them via a
// namespaced custom claim; see docs/AUTH0.md.
const (
	RoleParent = "parent"
	RoleAdmin  = "admin"
)

// User is the authenticated identity stored in the session cookie.
type User struct {
	Sub   string   `json:"sub"`
	Name  string   `json:"name,omitempty"`
	Email string   `json:"email,omitempty"`
	Roles []string `json:"roles,omitempty"`
	Exp   int64    `json:"exp"`
}

// HasRole reports whether the user has role r.
func (u *User) HasRole(r string) bool {
	if u == nil {
		return false
	}
	for _, x := range u.Roles {
		if x == r {
			return true
		}
	}
	return false
}

// IsAdmin is a template convenience.
func (u *User) IsAdmin() bool { return u.HasRole(RoleAdmin) }

// Sessions issues and verifies HMAC-signed cookies. Cookies hold only identity
// claims; nothing secret.
type Sessions struct {
	key    []byte
	Secure bool
	TTL    time.Duration
	Now    func() time.Time
}

// Cookie names.
const (
	SessionCookie = "lg_session"
	FlowCookie    = "lg_oidc"
)

var errBadCookie = errors.New("invalid or expired cookie")

// NewSessions requires a key of at least 32 bytes.
func NewSessions(key []byte, secure bool) (*Sessions, error) {
	if len(key) < 32 {
		return nil, errors.New("session key must be at least 32 bytes")
	}
	return &Sessions{key: key, Secure: secure, TTL: 7 * 24 * time.Hour, Now: time.Now}, nil
}

// Seal signs v as "payload.sig" (both base64url).
func (s *Sessions) Seal(purpose string, v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	p := base64.RawURLEncoding.EncodeToString(b)
	return p + "." + s.sign(purpose, p), nil
}

// Open verifies and decodes a sealed value.
func (s *Sessions) Open(purpose, sealed string, v any) error {
	p, sig, ok := strings.Cut(sealed, ".")
	if !ok || subtle.ConstantTimeCompare([]byte(sig), []byte(s.sign(purpose, p))) != 1 {
		return errBadCookie
	}
	b, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return errBadCookie
	}
	return json.Unmarshal(b, v)
}

func (s *Sessions) sign(purpose, payload string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(purpose))
	m.Write([]byte{0})
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Issue sets the session cookie for u.
func (s *Sessions) Issue(w http.ResponseWriter, u User) error {
	u.Exp = s.Now().Add(s.TTL).Unix()
	v, err := s.Seal(SessionCookie, u)
	if err != nil {
		return err
	}
	http.SetCookie(w, s.cookie(SessionCookie, v, int(s.TTL.Seconds())))
	return nil
}

// Clear deletes the session cookie.
func (s *Sessions) Clear(w http.ResponseWriter) {
	http.SetCookie(w, s.cookie(SessionCookie, "", -1))
}

// Read returns the user in the request's session cookie, if valid.
func (s *Sessions) Read(r *http.Request) (*User, bool) {
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return nil, false
	}
	var u User
	if err := s.Open(SessionCookie, c.Value, &u); err != nil || u.Sub == "" || s.Now().Unix() > u.Exp {
		return nil, false
	}
	return &u, true
}

func (s *Sessions) cookie(name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode,
	}
}

// CSRFToken is bound to the session (sub + expiry) so it rotates with it.
func (s *Sessions) CSRFToken(u *User) string {
	if u == nil {
		return ""
	}
	return s.sign("csrf", u.Sub+"|"+itoa(u.Exp))
}

// CheckCSRF validates a form token for u.
func (s *Sessions) CheckCSRF(u *User, token string) bool {
	want := s.CSRFToken(u)
	return want != "" && subtle.ConstantTimeCompare([]byte(want), []byte(token)) == 1
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// --- request context -------------------------------------------------------

type ctxKey struct{}

// WithUser stores u on ctx.
func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// UserFrom returns the user on ctx, or nil for anonymous visitors.
func UserFrom(ctx context.Context) *User { u, _ := ctx.Value(ctxKey{}).(*User); return u }

// Middleware attaches the session user (if any) to every request. It never
// blocks: public pages stay public.
func (s *Sessions) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, ok := s.Read(r); ok {
			r = r.WithContext(WithUser(r.Context(), u))
		}
		next.ServeHTTP(w, r)
	})
}

// RequireUser redirects anonymous GETs to /login (returning afterwards) and
// rejects other anonymous methods with 401.
func RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if UserFrom(r.Context()) == nil {
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				http.Redirect(w, r, "/login?return_to="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
				return
			}
			http.Error(w, "login required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireRole is RequireUser plus a role check (403 when missing).
func RequireRole(role string, next http.Handler) http.Handler {
	return RequireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !UserFrom(r.Context()).HasRole(role) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// SafeReturnTo keeps post-login redirects on this site.
func SafeReturnTo(s string) string {
	if s == "" || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.HasPrefix(s, "/\\") {
		return "/"
	}
	return s
}
