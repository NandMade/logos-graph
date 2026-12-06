// Package config reads runtime settings from the environment (12-factor).
package config

import (
	"encoding/base64"
	"errors"
	"os"
	"strings"

	"github.com/NandMade/logos-graph/internal/auth"
	"github.com/NandMade/logos-graph/internal/store/surreal"
)

// Config is the full runtime configuration.
type Config struct {
	Addr             string // LOGOS_ADDR
	BaseURL          string // LOGOS_BASE_URL
	CurriculumDir    string // LOGOS_CURRICULUM_DIR
	Store            string // LOGOS_STORE: memory | surreal
	CurriculumSource string // LOGOS_CURRICULUM_SOURCE: toml | db
	SessionKey       []byte // LOGOS_SESSION_KEY (base64, >= 32 bytes decoded)
	CookieSecure     bool   // derived from BaseURL scheme
	DevLogin         bool   // LOGOS_DEV_LOGIN=1
	Surreal          surreal.Config
	Auth0            auth.Auth0Config
}

// FromEnv loads configuration with development-friendly defaults.
func FromEnv() (Config, error) {
	c := Config{
		Addr:             env("LOGOS_ADDR", ":8080"),
		BaseURL:          strings.TrimRight(os.Getenv("LOGOS_BASE_URL"), "/"),
		CurriculumDir:    env("LOGOS_CURRICULUM_DIR", "curriculum"),
		Store:            env("LOGOS_STORE", "memory"),
		CurriculumSource: env("LOGOS_CURRICULUM_SOURCE", "toml"),
		DevLogin:         os.Getenv("LOGOS_DEV_LOGIN") == "1",
		Surreal: surreal.Config{
			URL:       env("SURREAL_URL", "http://localhost:8000"),
			Namespace: env("SURREAL_NS", "logos"),
			Database:  env("SURREAL_DB", "curriculum"),
			User:      os.Getenv("SURREAL_USER"),
			Pass:      os.Getenv("SURREAL_PASS"),
		},
		Auth0: auth.Auth0Config{
			Domain:       os.Getenv("AUTH0_DOMAIN"),
			ClientID:     os.Getenv("AUTH0_CLIENT_ID"),
			ClientSecret: os.Getenv("AUTH0_CLIENT_SECRET"),
			CallbackURL:  os.Getenv("AUTH0_CALLBACK_URL"),
			LogoutURL:    os.Getenv("AUTH0_LOGOUT_URL"),
			Audience:     os.Getenv("AUTH0_AUDIENCE"),
			RolesClaim:   env("AUTH0_ROLES_CLAIM", "https://logosgraph.org/roles"),
		},
	}
	c.CookieSecure = strings.HasPrefix(c.BaseURL, "https://")
	if c.Auth0.LogoutURL == "" {
		c.Auth0.LogoutURL = c.BaseURL + "/"
	}
	if k := os.Getenv("LOGOS_SESSION_KEY"); k != "" {
		b, err := base64.StdEncoding.DecodeString(k)
		if err != nil {
			return c, errors.New("LOGOS_SESSION_KEY must be base64 (try: openssl rand -base64 48)")
		}
		c.SessionKey = b
	}
	switch c.Store {
	case "memory", "surreal":
	default:
		return c, errors.New("LOGOS_STORE must be memory or surreal")
	}
	switch c.CurriculumSource {
	case "toml", "db":
	default:
		return c, errors.New("LOGOS_CURRICULUM_SOURCE must be toml or db")
	}
	if c.CurriculumSource == "db" && c.Store != "surreal" {
		return c, errors.New("LOGOS_CURRICULUM_SOURCE=db requires LOGOS_STORE=surreal")
	}
	if c.DevLogin && c.CookieSecure {
		return c, errors.New("LOGOS_DEV_LOGIN is for local development only and cannot be used with an https LOGOS_BASE_URL")
	}
	if c.DevLogin && c.Auth0.Enabled() {
		return c, errors.New("set either Auth0 settings or LOGOS_DEV_LOGIN, not both")
	}
	return c, nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
