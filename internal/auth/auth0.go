package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Auth0Config configures the OIDC login flow.
type Auth0Config struct {
	Domain       string // tenant domain, e.g. logos.us.auth0.com
	ClientID     string
	ClientSecret string
	CallbackURL  string // e.g. https://logosgraph.org/callback
	LogoutURL    string // where Auth0 sends users after logout, e.g. https://logosgraph.org/
	Audience     string // optional API audience
	// RolesClaim is the namespaced custom claim an Auth0 Action adds to the ID
	// token, e.g. "https://logosgraph.org/roles".
	RolesClaim string
}

// Enabled reports whether enough config is present to turn auth on.
func (c Auth0Config) Enabled() bool {
	return c.Domain != "" && c.ClientID != "" && c.ClientSecret != "" && c.CallbackURL != ""
}

// Auth0 implements /login, /callback and /logout.
type Auth0 struct {
	cfg      Auth0Config
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	sessions *Sessions
	// OnLogin runs after a successful login (e.g. upsert the user record).
	OnLogin func(ctx context.Context, u User) error
}

// NewAuth0 discovers the tenant's OIDC configuration.
func NewAuth0(ctx context.Context, cfg Auth0Config, sessions *Sessions) (*Auth0, error) {
	issuer := "https://" + strings.TrimSuffix(strings.TrimPrefix(cfg.Domain, "https://"), "/") + "/"
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, fmt.Errorf("auth0 discovery: %w", err)
	}
	return &Auth0{
		cfg: cfg,
		oauth: oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			RedirectURL:  cfg.CallbackURL,
			Endpoint:     provider.Endpoint(),
			Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
		},
		verifier: provider.Verifier(&oidc.Config{ClientID: cfg.ClientID}),
		sessions: sessions,
	}, nil
}

// flow is the short-lived state kept in a signed cookie between /login and
// /callback.
type flow struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	ReturnTo string `json:"r"`
	Exp      int64  `json:"e"`
}

// Login starts the authorization-code + PKCE flow.
func (a *Auth0) Login(w http.ResponseWriter, r *http.Request) {
	f := flow{
		State:    randomToken(),
		Nonce:    randomToken(),
		Verifier: oauth2.GenerateVerifier(),
		ReturnTo: SafeReturnTo(r.URL.Query().Get("return_to")),
		Exp:      time.Now().Add(10 * time.Minute).Unix(),
	}
	sealed, err := a.sessions.Seal(FlowCookie, f)
	if err != nil {
		http.Error(w, "login unavailable", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, a.sessions.cookie(FlowCookie, sealed, 600))
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(f.Verifier), oidc.Nonce(f.Nonce)}
	if a.cfg.Audience != "" {
		opts = append(opts, oauth2.SetAuthURLParam("audience", a.cfg.Audience))
	}
	http.Redirect(w, r, a.oauth.AuthCodeURL(f.State, opts...), http.StatusFound)
}

// Callback completes login and issues the session cookie.
func (a *Auth0) Callback(w http.ResponseWriter, r *http.Request) {
	u, returnTo, err := a.complete(r)
	http.SetCookie(w, a.sessions.cookie(FlowCookie, "", -1))
	if err != nil {
		slog.Warn("auth0 callback failed", "err", err)
		http.Error(w, "login failed; please try again", http.StatusBadRequest)
		return
	}
	if a.OnLogin != nil {
		if err := a.OnLogin(r.Context(), *u); err != nil {
			slog.Error("on-login hook failed", "err", err)
		}
	}
	if err := a.sessions.Issue(w, *u); err != nil {
		http.Error(w, "login failed", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, returnTo, http.StatusFound)
}

func (a *Auth0) complete(r *http.Request) (*User, string, error) {
	if e := r.URL.Query().Get("error"); e != "" {
		return nil, "", fmt.Errorf("auth0 error: %s: %s", e, r.URL.Query().Get("error_description"))
	}
	c, err := r.Cookie(FlowCookie)
	if err != nil {
		return nil, "", errors.New("missing flow cookie")
	}
	var f flow
	if err := a.sessions.Open(FlowCookie, c.Value, &f); err != nil || time.Now().Unix() > f.Exp {
		return nil, "", errors.New("invalid or expired flow cookie")
	}
	if r.URL.Query().Get("state") != f.State {
		return nil, "", errors.New("state mismatch")
	}
	tok, err := a.oauth.Exchange(r.Context(), r.URL.Query().Get("code"), oauth2.VerifierOption(f.Verifier))
	if err != nil {
		return nil, "", fmt.Errorf("code exchange: %w", err)
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		return nil, "", errors.New("no id_token in token response")
	}
	idt, err := a.verifier.Verify(r.Context(), raw)
	if err != nil {
		return nil, "", fmt.Errorf("verify id_token: %w", err)
	}
	if idt.Nonce != f.Nonce {
		return nil, "", errors.New("nonce mismatch")
	}
	var claims map[string]any
	if err := idt.Claims(&claims); err != nil {
		return nil, "", err
	}
	u := &User{Sub: idt.Subject}
	u.Name, _ = claims["name"].(string)
	u.Email, _ = claims["email"].(string)
	if a.cfg.RolesClaim != "" {
		if rs, ok := claims[a.cfg.RolesClaim].([]any); ok {
			for _, x := range rs {
				if s, ok := x.(string); ok {
					u.Roles = append(u.Roles, s)
				}
			}
		}
	}
	return u, f.ReturnTo, nil
}

// Logout clears the local session and ends the Auth0 session.
func (a *Auth0) Logout(w http.ResponseWriter, r *http.Request) {
	a.sessions.Clear(w)
	q := url.Values{"client_id": {a.cfg.ClientID}, "returnTo": {a.cfg.LogoutURL}}
	http.Redirect(w, r, "https://"+strings.TrimPrefix(a.cfg.Domain, "https://")+"/v2/logout?"+q.Encode(), http.StatusFound)
}

func randomToken() string {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}
