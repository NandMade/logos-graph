package web

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/NandMade/logos-graph/internal/auth"
	"github.com/NandMade/logos-graph/internal/curriculum"
)

type templates struct {
	pages map[string]*template.Template
}

func parseTemplates(fsys fs.FS) (*templates, error) {
	pages, err := fs.Glob(fsys, "templates/pages/*.html")
	if err != nil {
		return nil, err
	}
	t := &templates{pages: map[string]*template.Template{}}
	for _, p := range pages {
		name := strings.TrimSuffix(path.Base(p), ".html")
		tpl, err := template.New("layout.html").Funcs(funcs).ParseFS(fsys,
			"templates/layout.html", "templates/partials/*.html", p)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", p, err)
		}
		t.pages[name] = tpl
	}
	return t, nil
}

// page is the data every full page receives.
type page struct {
	Title       string
	Description string
	Canonical   string
	NoIndex     bool
	User        *auth.User
	CSRF        string
	AuthEnabled bool
	Path        string
	Data        any
}

func (s *Server) newPage(r *http.Request, title, desc string, data any) page {
	u := auth.UserFrom(r.Context())
	p := page{
		Title: title, Description: desc, User: u, Data: data,
		AuthEnabled: s.AuthEnabled(), Path: r.URL.Path,
		Canonical: s.baseURL(r) + r.URL.Path,
	}
	if s.opts.Sessions != nil {
		p.CSRF = s.opts.Sessions.CSRFToken(u)
	}
	return p
}

func (s *Server) baseURL(r *http.Request) string {
	if s.opts.BaseURL != "" {
		return strings.TrimRight(s.opts.BaseURL, "/")
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// render executes a full page (layout) or, with block != "", one named
// template from that page's set (used for drill-down fragments).
func (s *Server) render(w http.ResponseWriter, status int, pageName, block string, data any) {
	tpl, ok := s.tpl.pages[pageName]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}
	name := "layout.html"
	if block != "" {
		name = block
	}
	var buf bytes.Buffer // render fully before writing so errors don't produce half pages
	if err := tpl.ExecuteTemplate(&buf, name, data); err != nil {
		s.log.Error("render", "page", pageName, "block", block, "err", err)
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

func (s *Server) renderError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	p := s.newPage(r, http.StatusText(status), msg, msg)
	p.NoIndex = true
	s.render(w, status, "error", "", p)
}

var lensTitles = map[string]string{
	curriculum.LensBiblical:          "Biblical account",
	curriculum.LensSecular:           "Secular account",
	curriculum.LensIntelligentDesign: "Intelligent Design",
	curriculum.LensEvolutionary:      "Evolutionary theory",
}

var modalityLabels = map[string]string{
	"video": "Watch", "audio": "Listen", "primary_source": "Primary source",
	"hands_on": "Hands-on", "field": "Outdoors", "interactive": "Interactive",
	"art": "Art", "music": "Music", "reading": "Read",
}

var edgeLabels = map[string]string{
	curriculum.EdgeRequires:      "builds on",
	curriculum.EdgeUnlocks:       "unlocks",
	curriculum.EdgeContributesTo: "adds to",
	curriculum.EdgeSeeAlso:       "see also",
}

// viaLabels describe a child from its parent's side in the graph view.
var viaLabels = map[string]string{
	curriculum.EdgeUnlocks:  "unlocks",
	curriculum.EdgeRequires: "leads to",
}

var statusLabels = map[string]string{
	"": "Not started", "planned": "Planned", "in_progress": "In progress", "completed": "Completed",
}

var funcs = template.FuncMap{
	"lensTitle":     func(k string) string { return lookup(lensTitles, k) },
	"modalityLabel": func(k string) string { return lookup(modalityLabels, k) },
	"edgeLabel":     func(k string) string { return lookup(edgeLabels, k) },
	"statusLabel":   func(k string) string { return lookup(statusLabels, k) },
	"viaLabel":      func(k string) string { return lookup(viaLabels, k) },
	"excerpt":       excerpt,
	"humanize":      func(s string) string { return strings.ReplaceAll(s, "_", " ") },
	"join":          strings.Join,
	"add":           func(a, b int) int { return a + b },
	"grades":        func() []string { return curriculum.Grades },
	"dict": func(kv ...any) (map[string]any, error) {
		if len(kv)%2 != 0 {
			return nil, fmt.Errorf("dict: odd number of args")
		}
		m := make(map[string]any, len(kv)/2)
		for i := 0; i < len(kv); i += 2 {
			k, ok := kv[i].(string)
			if !ok {
				return nil, fmt.Errorf("dict: key %v is not a string", kv[i])
			}
			m[k] = kv[i+1]
		}
		return m, nil
	},
}

func lookup(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return humanizeKey(k)
}

func humanizeKey(k string) string {
	k = strings.ReplaceAll(k, "_", " ")
	if k == "" {
		return k
	}
	return strings.ToUpper(k[:1]) + k[1:]
}
