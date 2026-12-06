// Command logos runs the Logos Graph server and curriculum tooling.
//
//	logos serve              start the SSR web server
//	logos validate [dir]     check TOML curriculum against the pedagogy rules
//	logos seed [dir]         validate, then load TOML into SurrealDB
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/NandMade/logos-graph/internal/auth"
	"github.com/NandMade/logos-graph/internal/config"
	"github.com/NandMade/logos-graph/internal/curriculum"
	"github.com/NandMade/logos-graph/internal/store"
	"github.com/NandMade/logos-graph/internal/store/surreal"
	"github.com/NandMade/logos-graph/internal/web"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cfg, err := config.FromEnv()
	if err != nil {
		fatal(err)
	}
	dir := cfg.CurriculumDir
	if len(os.Args) > 2 {
		dir = os.Args[2]
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch os.Args[1] {
	case "serve":
		err = serve(ctx, cfg)
	case "validate":
		err = validate(dir)
	case "seed":
		err = seed(ctx, cfg, dir)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fatal(err)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: logos serve | validate [dir] | seed [dir]")
}

func fatal(err error) {
	slog.Error(err.Error())
	os.Exit(1)
}

func validate(dir string) error {
	c, rep, err := curriculum.LoadAndValidate(dir)
	if err != nil {
		return err
	}
	for _, i := range rep.Issues {
		fmt.Println(i)
	}
	fmt.Printf("%d nodes, %d errors, %d warnings\n", c.Len(), len(rep.Errors()), len(rep.Warnings()))
	if !rep.OK() {
		return errors.New("validation failed")
	}
	return nil
}

func seed(ctx context.Context, cfg config.Config, dir string) error {
	if err := validate(dir); err != nil {
		return err
	}
	nodes, err := curriculum.LoadDir(dir)
	if err != nil {
		return err
	}
	st := surreal.New(surreal.NewClient(cfg.Surreal))
	if err := st.ReplaceNodes(ctx, nodes); err != nil {
		return err
	}
	fmt.Printf("seeded %d nodes into %s (%s/%s)\n", len(nodes), cfg.Surreal.URL, cfg.Surreal.Namespace, cfg.Surreal.Database)
	return nil
}

func serve(ctx context.Context, cfg config.Config) error {
	var (
		progress  store.ProgressStore
		curricSrc store.CurriculumStore
		sessions  *auth.Sessions
		handlers  web.AuthHandlers
		err       error
	)
	switch cfg.Store {
	case "surreal":
		client := surreal.NewClient(cfg.Surreal)
		if err := client.Health(ctx); err != nil {
			return fmt.Errorf("surrealdb unreachable: %w", err)
		}
		s := surreal.New(client)
		progress, curricSrc = s, s
	default:
		progress = store.NewMemory()
	}

	load := func(ctx context.Context) (*curriculum.Curriculum, curriculum.Report, error) {
		if cfg.CurriculumSource == "db" {
			nodes, err := curricSrc.LoadNodes(ctx)
			if err != nil {
				return nil, curriculum.Report{}, err
			}
			c, err := curriculum.New(nodes)
			if err != nil {
				return nil, curriculum.Report{}, err
			}
			return c, curriculum.Validate(c), nil
		}
		return curriculum.LoadAndValidate(cfg.CurriculumDir)
	}

	key := cfg.SessionKey
	switch {
	case cfg.Auth0.Enabled():
		if len(key) < 32 {
			return errors.New("LOGOS_SESSION_KEY (base64, >= 32 bytes) is required with Auth0")
		}
		if sessions, err = auth.NewSessions(key, cfg.CookieSecure); err != nil {
			return err
		}
		a, err := auth.NewAuth0(ctx, cfg.Auth0, sessions)
		if err != nil {
			return err
		}
		a.OnLogin = func(ctx context.Context, u auth.User) error {
			return progress.UpsertUser(ctx, store.User{Sub: u.Sub, Email: u.Email, Name: u.Name, Roles: u.Roles})
		}
		handlers = a
	case cfg.DevLogin:
		if len(key) < 32 {
			key = make([]byte, 32)
			rand.Read(key)
		}
		if sessions, err = auth.NewSessions(key, false); err != nil {
			return err
		}
		handlers = auth.DevLogin{Sessions: sessions, OnLogin: func(r *http.Request, u auth.User) {
			_ = progress.UpsertUser(r.Context(), store.User{Sub: u.Sub, Email: u.Email, Name: u.Name, Roles: u.Roles})
		}}
		slog.Warn("LOGOS_DEV_LOGIN is on: /login signs anyone in as a local admin. Never use this in production.")
	default:
		slog.Info("auth disabled: public curriculum only (set AUTH0_* to enable progress tracking)")
	}

	srv, err := web.New(ctx, web.Options{
		Load: load, Sessions: sessions, Auth: handlers, Progress: progress, BaseURL: cfg.BaseURL,
	})
	if err != nil {
		return err
	}
	hs := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	errc := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", cfg.Addr, "store", cfg.Store, "curriculum", cfg.CurriculumSource, "nodes", srv.Snapshot().C.Len())
		errc <- hs.ListenAndServe()
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return hs.Shutdown(shutdownCtx)
	}
}
