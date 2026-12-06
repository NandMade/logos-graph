// Package web is the SSR HTTP layer. Every public page is fully rendered on
// the server; Alpine.js only enhances (view switching, drill-down panel).
package web

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/NandMade/logos-graph/internal/auth"
	"github.com/NandMade/logos-graph/internal/curriculum"
	"github.com/NandMade/logos-graph/internal/store"
	assets "github.com/NandMade/logos-graph/web"
)

// Loader produces a fresh, validated curriculum (from TOML or SurrealDB).
type Loader func(ctx context.Context) (*curriculum.Curriculum, curriculum.Report, error)

// AuthHandlers is the login flow (implemented by *auth.Auth0). Nil disables
// sign-in; the public site works regardless.
type AuthHandlers interface {
	Login(http.ResponseWriter, *http.Request)
	Callback(http.ResponseWriter, *http.Request)
	Logout(http.ResponseWriter, *http.Request)
}

// Options configures a Server.
type Options struct {
	Load     Loader
	Sessions *auth.Sessions      // required when Auth is set
	Auth     AuthHandlers        // optional
	Progress store.ProgressStore // optional; needed for progress tracking
	BaseURL  string              // canonical origin, e.g. https://logosgraph.org
	Logger   *slog.Logger
}

// Snapshot is the immutable curriculum state served to requests.
type Snapshot struct {
	C        *curriculum.Curriculum
	Report   curriculum.Report
	Tree     []*curriculum.TreeNode
	LoadedAt time.Time
}

// Server serves the site.
type Server struct {
	opts  Options
	tpl   *templates
	snap  atomic.Pointer[Snapshot]
	log   *slog.Logger
	mux   *http.ServeMux
	start time.Time
}

// New loads the curriculum once and builds routes. A curriculum with
// validation errors is refused at startup.
func New(ctx context.Context, opts Options) (*Server, error) {
	if opts.Load == nil {
		return nil, errors.New("web: Options.Load is required")
	}
	if opts.Auth != nil && opts.Sessions == nil {
		return nil, errors.New("web: Sessions are required when Auth is set")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	tpl, err := parseTemplates(assets.Templates)
	if err != nil {
		return nil, err
	}
	s := &Server{opts: opts, tpl: tpl, log: opts.Logger, start: time.Now()}
	if err := s.Reload(ctx); err != nil {
		return nil, err
	}
	s.routes()
	return s, nil
}

// Reload swaps in a freshly loaded curriculum if it validates.
func (s *Server) Reload(ctx context.Context) error {
	c, rep, err := s.opts.Load(ctx)
	if err != nil {
		return err
	}
	if !rep.OK() {
		for _, i := range rep.Errors() {
			s.log.Error("curriculum validation", "issue", i.String())
		}
		return errors.New("curriculum has validation errors; run `logos validate`")
	}
	s.snap.Store(&Snapshot{C: c, Report: rep, Tree: c.Tree(), LoadedAt: time.Now()})
	return nil
}

// Snapshot returns the current curriculum snapshot.
func (s *Server) Snapshot() *Snapshot { return s.snap.Load() }

// AuthEnabled reports whether sign-in is configured.
func (s *Server) AuthEnabled() bool { return s.opts.Auth != nil }

func (s *Server) routes() {
	mux := http.NewServeMux()
	static, _ := fs.Sub(assets.Static, "static")
	mux.Handle("GET /static/", cacheStatic(http.StripPrefix("/static/", http.FileServerFS(static))))

	// Public, crawlable pages.
	mux.HandleFunc("GET /{$}", s.handleHome)
	mux.HandleFunc("GET /curriculum", s.handleCurriculum)
	mux.HandleFunc("GET /nodes/{slug}", s.handleNode)
	mux.HandleFunc("GET /sitemap.xml", s.handleSitemap)
	mux.HandleFunc("GET /robots.txt", s.handleRobots)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })

	// Auth.
	mux.HandleFunc("GET /login", s.authRoute(func(a AuthHandlers) http.HandlerFunc { return a.Login }))
	mux.HandleFunc("GET /callback", s.authRoute(func(a AuthHandlers) http.HandlerFunc { return a.Callback }))
	mux.HandleFunc("POST /logout", s.handleLogout)

	// Signed-in tools.
	mux.Handle("GET /progress", auth.RequireUser(http.HandlerFunc(s.handleProgress)))
	mux.Handle("POST /progress/students", auth.RequireUser(http.HandlerFunc(s.handleAddStudent)))
	mux.Handle("POST /progress/{student}/{slug}", auth.RequireUser(http.HandlerFunc(s.handleSetProgress)))
	mux.Handle("GET /admin", auth.RequireRole(auth.RoleAdmin, http.HandlerFunc(s.handleAdmin)))
	mux.Handle("POST /admin/reload", auth.RequireRole(auth.RoleAdmin, http.HandlerFunc(s.handleReload)))

	s.mux = mux
}

// ServeHTTP implements http.Handler with session loading, security headers
// and panic recovery.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			s.log.Error("panic", "err", rec, "path", r.URL.Path)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
	}()
	h := http.Handler(s.mux)
	if s.opts.Sessions != nil {
		h = s.opts.Sessions.Middleware(h)
	}
	securityHeaders(w)
	h.ServeHTTP(w, r)
}

func securityHeaders(w http.ResponseWriter) {
	h := w.Header()
	// Alpine's standard build evaluates expressions with Function(), hence
	// 'unsafe-eval'. Switch to @alpinejs/csp to drop it (see docs/FRONTEND.md).
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-eval'; style-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'self'; form-action 'self' https:")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
}

func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/vendor/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=300")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authRoute(pick func(AuthHandlers) http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.opts.Auth == nil {
			s.renderError(w, r, http.StatusNotFound, "Sign-in is not configured on this server. The curriculum is public; no account is needed to read it.")
			return
		}
		pick(s.opts.Auth)(w, r)
	}
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	if s.opts.Sessions == nil || u == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if !s.opts.Sessions.CheckCSRF(u, r.PostFormValue("csrf")) {
		http.Error(w, "invalid form token", http.StatusForbidden)
		return
	}
	if s.opts.Auth != nil {
		s.opts.Auth.Logout(w, r)
		return
	}
	s.opts.Sessions.Clear(w)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
