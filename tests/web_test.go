package tests

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/NandMade/logos-graph/internal/auth"
	"github.com/NandMade/logos-graph/internal/curriculum"
	"github.com/NandMade/logos-graph/internal/store"
	"github.com/NandMade/logos-graph/internal/web"
)

type harness struct {
	t        *testing.T
	srv      *web.Server
	sessions *auth.Sessions
	progress *store.Memory
	load     func(ctx context.Context) (*curriculum.Curriculum, curriculum.Report, error)
}

func sampleLoader(ctx context.Context) (*curriculum.Curriculum, curriculum.Report, error) {
	return curriculum.LoadAndValidate(repoPath("curriculum"))
}

func newHarness(t *testing.T, withAuth bool) *harness {
	t.Helper()
	h := &harness{t: t, progress: store.NewMemory(), load: sampleLoader}
	opts := web.Options{
		Load:     func(ctx context.Context) (*curriculum.Curriculum, curriculum.Report, error) { return h.load(ctx) },
		Progress: h.progress,
		BaseURL:  "https://logos.test",
	}
	if withAuth {
		h.sessions = newSessions(t)
		opts.Sessions = h.sessions
		opts.Auth = auth.DevLogin{Sessions: h.sessions}
	}
	srv, err := web.New(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	h.srv = srv
	return h
}

func (h *harness) do(method, target string, form url.Values, u *auth.User) *http.Response {
	h.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, target, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if u != nil {
		req.AddCookie(sessionCookie(h.t, h.sessions, *u))
	}
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	return rec.Result()
}

func (h *harness) get(target string, u *auth.User) (int, string) {
	resp := h.do("GET", target, nil, u)
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// csrfFor reads the token the server renders for u.
func (h *harness) csrfFor(u *auth.User) string {
	_, body := h.get("/progress", u)
	m := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(body)
	if m == nil {
		h.t.Fatal("no csrf token rendered")
	}
	return m[1]
}

var (
	parent = &auth.User{Sub: "auth0|parent", Name: "Pat", Roles: []string{auth.RoleParent}}
	other  = &auth.User{Sub: "auth0|other", Name: "Oz", Roles: []string{auth.RoleParent}}
	admin  = &auth.User{Sub: "auth0|admin", Name: "Ada", Roles: []string{auth.RoleParent, auth.RoleAdmin}}
)

func TestPublicPagesAreFullyServerRendered(t *testing.T) {
	h := newHarness(t, true)
	snap := h.srv.Snapshot()

	code, body := h.get("/curriculum", nil)
	if code != 200 {
		t.Fatalf("/curriculum = %d", code)
	}
	for _, n := range snap.C.Nodes() {
		if !strings.Contains(body, `href="/nodes/`+n.ID+`"`) {
			t.Errorf("crawlers can't reach %s from /curriculum", n.ID)
		}
	}
	for _, want := range []string{`id="sequence-view"`, `id="graph-view"`, "<details open>", "Before:", "Sign in"} {
		if !strings.Contains(body, want) {
			t.Errorf("/curriculum missing %q", want)
		}
	}
	if !regexp.MustCompile(`id="graph-view"[^>]* hidden`).MatchString(body) {
		t.Error("default view should be sequential, with the graph hidden server-side")
	}

	_, body = h.get("/curriculum?view=graph", nil)
	if !regexp.MustCompile(`id="sequence-view"[^>]* hidden`).MatchString(body) {
		t.Error("?view=graph should hide the sequential view server-side")
	}
}

func TestNodePageShowsPedagogy(t *testing.T) {
	h := newHarness(t, false)
	code, body := h.get("/nodes/origins-of-life-and-design", nil)
	if code != 200 {
		t.Fatalf("status %d", code)
	}
	for _, want := range []string{
		"<html", `<link rel="canonical" href="https://logos.test/nodes/origins-of-life-and-design">`,
		">Before<", ">After<", "Biblical account", "Secular account", "Intelligent Design",
		"Evolutionary theory", "Its strongest case", "Where they agree", "Where they part ways",
		"Probability and Chance", "Nature Journal",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("node page missing %q", want)
		}
	}
	_, body = h.get("/nodes/geometry-of-the-field", nil)
	if !strings.Contains(body, "The problem that demands this math") || !strings.Contains(body, "First Cities and the Cubit") {
		t.Error("math page should show its demand and the domain that unlocked it")
	}
	_, body = h.get("/nodes/athens-and-the-liberal-arts", nil)
	if !strings.Contains(body, "arithmetic, geometry, science, philosophy") {
		t.Error("pivot page should list the revised Quadrivium")
	}
}

func TestFragmentForDrillDown(t *testing.T) {
	h := newHarness(t, false)
	resp := h.do("GET", "/nodes/counting-the-garden?fragment=1", nil, nil)
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || strings.Contains(string(b), "<html") || !strings.Contains(string(b), `<article class="node`) {
		t.Fatalf("fragment should be the bare article, got %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Robots-Tag") != "noindex" {
		t.Error("fragments must be noindex; the full page is canonical")
	}
}

func TestNotFoundAndCrawlerFiles(t *testing.T) {
	h := newHarness(t, false)
	if code, _ := h.get("/nodes/no-such-node", nil); code != 404 {
		t.Errorf("unknown node = %d", code)
	}
	_, sm := h.get("/sitemap.xml", nil)
	for _, n := range h.srv.Snapshot().C.Nodes() {
		if !strings.Contains(sm, "https://logos.test/nodes/"+n.ID) {
			t.Errorf("sitemap missing %s", n.ID)
		}
	}
	_, robots := h.get("/robots.txt", nil)
	if !strings.Contains(robots, "Disallow: /progress") || !strings.Contains(robots, "Sitemap: https://logos.test/sitemap.xml") {
		t.Errorf("robots.txt: %s", robots)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := newHarness(t, false)
	resp := h.do("GET", "/", nil, nil)
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Error("missing CSP")
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing nosniff")
	}
}

func TestTemplatesEscapeCurriculumText(t *testing.T) {
	h := newHarness(t, false)
	h.load = func(ctx context.Context) (*curriculum.Curriculum, curriculum.Report, error) {
		nodes := sampleNodes(t)
		byID(nodes, "counting-the-garden").Title = `<script>alert("x")</script>`
		c, err := curriculum.New(nodes)
		return c, curriculum.Validate(c), err
	}
	if err := h.srv.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, body := h.get("/curriculum", nil)
	if strings.Contains(body, `<script>alert`) || !strings.Contains(body, "&lt;script&gt;") {
		t.Error("curriculum text must be HTML-escaped")
	}
}

func TestAuthDisabled(t *testing.T) {
	h := newHarness(t, false)
	_, body := h.get("/curriculum", nil)
	if strings.Contains(body, "Sign in") {
		t.Error("no sign-in link when auth is off")
	}
	if code, _ := h.get("/login", nil); code != 404 {
		t.Errorf("/login with auth off = %d", code)
	}
}

func TestProgressTracking(t *testing.T) {
	h := newHarness(t, true)
	tok := h.csrfFor(parent)

	resp := h.do("POST", "/progress/students", url.Values{"csrf": {tok}, "name": {"Ada"}, "grade": {"3"}}, parent)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("add student = %d", resp.StatusCode)
	}
	students, _ := h.progress.Students(context.Background(), parent.Sub)
	if len(students) != 1 {
		t.Fatalf("students = %v", students)
	}
	sid := students[0].ID

	resp = h.do("POST", "/progress/"+sid+"/geometry-of-the-field",
		url.Values{"csrf": {tok}, "status": {"completed"}, "return_to": {"/nodes/geometry-of-the-field"}}, parent)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/nodes/geometry-of-the-field" {
		t.Fatalf("set progress = %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	pr, _ := h.progress.Progress(context.Background(), parent.Sub, sid)
	if pr["geometry-of-the-field"].Status != store.StatusCompleted {
		t.Fatalf("progress not saved: %+v", pr)
	}
	_, body := h.get("/nodes/geometry-of-the-field", parent)
	if !strings.Contains(body, "Now: Completed") {
		t.Error("node page should show the student's status")
	}

	// Wrong CSRF token, another guardian's student, a bad status, and an
	// off-site return_to are all refused or neutralised.
	if r := h.do("POST", "/progress/"+sid+"/geometry-of-the-field", url.Values{"csrf": {"bad"}, "status": {"completed"}}, parent); r.StatusCode != 403 {
		t.Errorf("bad csrf = %d", r.StatusCode)
	}
	otherTok := h.csrfFor(other)
	if r := h.do("POST", "/progress/"+sid+"/geometry-of-the-field", url.Values{"csrf": {otherTok}, "status": {"planned"}}, other); r.StatusCode != 404 {
		t.Errorf("other guardian = %d", r.StatusCode)
	}
	if r := h.do("POST", "/progress/"+sid+"/geometry-of-the-field", url.Values{"csrf": {tok}, "status": {"mastered"}}, parent); r.StatusCode != 400 {
		t.Errorf("bad status = %d", r.StatusCode)
	}
	r := h.do("POST", "/progress/"+sid+"/geometry-of-the-field", url.Values{"csrf": {tok}, "status": {"planned"}, "return_to": {"https://evil.test"}}, parent)
	if r.Header.Get("Location") != "/" {
		t.Errorf("open redirect: %s", r.Header.Get("Location"))
	}
}

func TestAdmin(t *testing.T) {
	h := newHarness(t, true)
	if code, _ := h.get("/admin", parent); code != 403 {
		t.Errorf("parent /admin = %d", code)
	}
	if code, _ := h.get("/admin", admin); code != 200 {
		t.Errorf("admin /admin = %d", code)
	}

	// A broken curriculum must not replace the live one.
	before := h.srv.Snapshot()
	h.load = func(ctx context.Context) (*curriculum.Curriculum, curriculum.Report, error) {
		nodes := sampleNodes(t)
		byID(nodes, "geometry-of-the-field").Demand = nil
		c, err := curriculum.New(nodes)
		return c, curriculum.Validate(c), err
	}
	_, page := h.get("/admin", admin)
	tok := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(page)[1]
	resp := h.do("POST", "/admin/reload", url.Values{"csrf": {tok}}, admin)
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(resp.Header.Get("Location"), "Reload+failed") {
		t.Fatalf("reload = %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	if h.srv.Snapshot() != before {
		t.Error("invalid curriculum replaced the live snapshot")
	}
}

func TestStartupRefusesInvalidCurriculum(t *testing.T) {
	_, err := web.New(context.Background(), web.Options{Load: func(ctx context.Context) (*curriculum.Curriculum, curriculum.Report, error) {
		nodes := sampleNodes(t)
		byID(nodes, "counting-the-garden").Before.Summary = ""
		c, err := curriculum.New(nodes)
		return c, curriculum.Validate(c), err
	}})
	if err == nil {
		t.Fatal("server should refuse to start with validation errors")
	}
	_, err = web.New(context.Background(), web.Options{Load: func(ctx context.Context) (*curriculum.Curriculum, curriculum.Report, error) {
		return nil, curriculum.Report{}, errors.New("db down")
	}})
	if err == nil {
		t.Fatal("loader errors should propagate")
	}
}
