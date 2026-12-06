package web

import (
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/NandMade/logos-graph/internal/auth"
	"github.com/NandMade/logos-graph/internal/curriculum"
	"github.com/NandMade/logos-graph/internal/store"
)

// --- home ------------------------------------------------------------------

type homeView struct {
	Units, Math, Projects int
	FirstGrade, LastGrade string
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	snap := s.Snapshot()
	v := homeView{}
	lo, hi := len(curriculum.Grades), -1
	for _, n := range snap.C.Nodes() {
		switch n.Kind {
		case curriculum.KindUnit:
			v.Units++
		case curriculum.KindMath:
			v.Math++
		case curriculum.KindProject:
			v.Projects++
		}
		for _, g := range n.Grades {
			i := curriculum.GradeIndex(g)
			lo, hi = min(lo, i), max(hi, i)
		}
	}
	if hi >= 0 {
		v.FirstGrade, v.LastGrade = curriculum.Grades[lo], curriculum.Grades[hi]
	}
	s.render(w, http.StatusOK, "home", "", s.newPage(r,
		"Logos Graph — a K-12 crawl through the human knowledge graph",
		"A free, contextual K-12 homeschool curriculum: every unit shows life before and after a discovery, math branches from real problems, and students build lasting projects.",
		v))
}

// --- curriculum (sequential + recursive graph views) -------------------------

type projectView struct {
	Node         *curriculum.Node
	Contributors []curriculum.EdgeRef
}

type curriculumView struct {
	View     string // "sequence" | "graph"
	Groups   []curriculum.GradeGroup
	Tree     []*curriculum.TreeNode
	Projects []projectView
}

func (s *Server) handleCurriculum(w http.ResponseWriter, r *http.Request) {
	snap := s.Snapshot()
	view := r.URL.Query().Get("view")
	if view != "graph" {
		view = "sequence"
	}
	v := curriculumView{View: view, Groups: snap.C.ByGrade(), Tree: snap.Tree}
	for _, p := range snap.C.Projects() {
		v.Projects = append(v.Projects, projectView{Node: p, Contributors: snap.C.Contributors(p.ID)})
	}
	p := s.newPage(r, "Curriculum — Logos Graph",
		"The full K-12 sequence and knowledge graph: what each unit builds on, what it unlocks, and the lasting projects it adds to.", v)
	s.render(w, http.StatusOK, "curriculum", "", p)
}

// --- node detail -------------------------------------------------------------

type resourceGroup struct {
	Modality  string
	Resources []curriculum.Resource
}

type studentStatus struct {
	Student store.Student
	Status  string
}

type nodeView struct {
	Node         *curriculum.Node
	From, To     []curriculum.EdgeRef
	Projects     []curriculum.EdgeRef
	SeeAlso      []curriculum.EdgeRef
	Contributors []curriculum.EdgeRef
	Resources    []resourceGroup
	Students     []studentStatus
	CanTrack     bool
	CSRF         string
	Fragment     bool
}

func (s *Server) handleNode(w http.ResponseWriter, r *http.Request) {
	snap := s.Snapshot()
	n, ok := snap.C.Node(r.PathValue("slug"))
	if !ok {
		s.renderError(w, r, http.StatusNotFound, "That unit isn't in the curriculum.")
		return
	}
	v := nodeView{
		Node:      n,
		From:      snap.C.LeadsFrom(n.ID),
		To:        snap.C.LeadsTo(n.ID),
		Resources: groupResources(n.Resources),
		Fragment:  r.URL.Query().Get("fragment") == "1",
	}
	for _, e := range snap.C.Out(n.ID) {
		switch e.Kind {
		case curriculum.EdgeContributesTo:
			v.Projects = append(v.Projects, e)
		case curriculum.EdgeSeeAlso:
			v.SeeAlso = append(v.SeeAlso, e)
		}
	}
	if n.Kind == curriculum.KindProject {
		v.Contributors = snap.C.Contributors(n.ID)
	}
	if u := auth.UserFrom(r.Context()); u != nil && s.opts.Progress != nil && n.Kind != curriculum.KindProject {
		v.CanTrack = true
		v.CSRF = s.opts.Sessions.CSRFToken(u)
		students, err := s.opts.Progress.Students(r.Context(), u.Sub)
		if err != nil {
			s.log.Error("list students", "err", err)
		}
		for _, st := range students {
			pr, _ := s.opts.Progress.Progress(r.Context(), u.Sub, st.ID)
			v.Students = append(v.Students, studentStatus{Student: st, Status: pr[n.ID].Status})
		}
	}
	if v.Fragment {
		// Same server-rendered markup the full page uses, for the Alpine
		// drill-down panel. Not for indexing: the full page is canonical.
		w.Header().Set("X-Robots-Tag", "noindex")
		w.Header().Set("Vary", "Cookie")
		s.render(w, http.StatusOK, "node", "node-detail", v)
		return
	}
	s.render(w, http.StatusOK, "node", "", s.newPage(r, n.Title+" — Logos Graph", excerpt(n.Summary, 200), v))
}

func groupResources(rs []curriculum.Resource) []resourceGroup {
	var groups []resourceGroup
	idx := map[string]int{}
	for _, m := range curriculum.Modalities { // stable, meaningful order
		for _, r := range rs {
			mod := r.Modality
			if mod == "" {
				mod = "reading"
			}
			if mod != m {
				continue
			}
			i, ok := idx[m]
			if !ok {
				i = len(groups)
				idx[m] = i
				groups = append(groups, resourceGroup{Modality: m})
			}
			groups[i].Resources = append(groups[i].Resources, r)
		}
	}
	return groups
}

// --- progress (signed in) ----------------------------------------------------

type studentSummary struct {
	Student               store.Student
	Completed, InProgress int
}

type progressRow struct {
	Node   *curriculum.Node
	Status string
	Note   string
}

type progressView struct {
	Enabled  bool
	Students []studentSummary
	Selected *store.Student
	Rows     []progressRow
	Total    int
}

func (s *Server) handleProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	v := progressView{Enabled: s.opts.Progress != nil}
	snap := s.Snapshot()
	for _, n := range snap.C.Nodes() {
		if n.Kind != curriculum.KindProject {
			v.Total++
		}
	}
	if v.Enabled {
		students, err := s.opts.Progress.Students(r.Context(), u.Sub)
		if err != nil {
			s.log.Error("list students", "err", err)
			s.renderError(w, r, http.StatusInternalServerError, "Couldn't load your students. Please try again.")
			return
		}
		sel := r.URL.Query().Get("student")
		for i, st := range students {
			pr, err := s.opts.Progress.Progress(r.Context(), u.Sub, st.ID)
			if err != nil {
				continue
			}
			sum := studentSummary{Student: st}
			for _, p := range pr {
				switch p.Status {
				case store.StatusCompleted:
					sum.Completed++
				case store.StatusInProgress:
					sum.InProgress++
				}
			}
			v.Students = append(v.Students, sum)
			if st.ID == sel || (sel == "" && i == 0) {
				st := st
				v.Selected = &st
				for _, n := range snap.C.Nodes() {
					if n.Kind == curriculum.KindProject {
						continue
					}
					v.Rows = append(v.Rows, progressRow{Node: n, Status: pr[n.ID].Status, Note: pr[n.ID].Note})
				}
			}
		}
	}
	p := s.newPage(r, "Progress — Logos Graph", "Track your students' progress.", v)
	p.NoIndex = true
	s.render(w, http.StatusOK, "progress", "", p)
}

func (s *Server) handleAddStudent(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	if !s.checkForm(w, r, u) {
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	grade := r.PostFormValue("grade")
	if name == "" || len(name) > 80 || curriculum.GradeIndex(grade) < 0 {
		s.renderError(w, r, http.StatusBadRequest, "Please give the student a name (up to 80 characters) and a grade from K to 12.")
		return
	}
	st, err := s.opts.Progress.AddStudent(r.Context(), u.Sub, name, curriculum.Grades[curriculum.GradeIndex(grade)])
	if err != nil {
		s.log.Error("add student", "err", err)
		s.renderError(w, r, http.StatusInternalServerError, "Couldn't add the student. Please try again.")
		return
	}
	http.Redirect(w, r, "/progress?student="+st.ID, http.StatusSeeOther)
}

func (s *Server) handleSetProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	if !s.checkForm(w, r, u) {
		return
	}
	studentID, slug := r.PathValue("student"), r.PathValue("slug")
	status := r.PostFormValue("status")
	note := strings.TrimSpace(r.PostFormValue("note"))
	if _, ok := s.Snapshot().C.Node(slug); !ok || !store.ValidStatus(status) || len(note) > 2000 {
		s.renderError(w, r, http.StatusBadRequest, "That progress update wasn't valid.")
		return
	}
	err := s.opts.Progress.SetProgress(r.Context(), u.Sub, studentID, slug, status, note)
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "Student not found.")
		return
	}
	if err != nil {
		s.log.Error("set progress", "err", err)
		s.renderError(w, r, http.StatusInternalServerError, "Couldn't save progress. Please try again.")
		return
	}
	http.Redirect(w, r, auth.SafeReturnTo(r.PostFormValue("return_to")), http.StatusSeeOther)
}

// checkForm enforces progress availability and the CSRF token.
func (s *Server) checkForm(w http.ResponseWriter, r *http.Request, u *auth.User) bool {
	if s.opts.Progress == nil {
		s.renderError(w, r, http.StatusServiceUnavailable, "Progress tracking isn't configured on this server.")
		return false
	}
	if s.opts.Sessions == nil || !s.opts.Sessions.CheckCSRF(u, r.PostFormValue("csrf")) {
		http.Error(w, "invalid form token", http.StatusForbidden)
		return false
	}
	return true
}

// --- admin -------------------------------------------------------------------

type adminView struct {
	Snapshot *Snapshot
	Message  string
}

func (s *Server) handleAdmin(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "Admin — Logos Graph", "Curriculum administration.",
		adminView{Snapshot: s.Snapshot(), Message: r.URL.Query().Get("msg")})
	p.NoIndex = true
	s.render(w, http.StatusOK, "admin", "", p)
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	if !s.opts.Sessions.CheckCSRF(u, r.PostFormValue("csrf")) {
		http.Error(w, "invalid form token", http.StatusForbidden)
		return
	}
	msg := "Curriculum reloaded."
	if err := s.Reload(r.Context()); err != nil {
		msg = "Reload failed; still serving the previous version: " + err.Error()
	}
	http.Redirect(w, r, "/admin?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}

// --- crawler support ---------------------------------------------------------

type urlset struct {
	XMLName xml.Name `xml:"urlset"`
	NS      string   `xml:"xmlns,attr"`
	URLs    []struct {
		Loc string `xml:"loc"`
	} `xml:"url"`
}

func (s *Server) handleSitemap(w http.ResponseWriter, r *http.Request) {
	base := s.baseURL(r)
	us := urlset{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	add := func(p string) {
		us.URLs = append(us.URLs, struct {
			Loc string `xml:"loc"`
		}{base + p})
	}
	add("/")
	add("/curriculum")
	add("/curriculum?view=graph")
	for _, n := range s.Snapshot().C.Nodes() {
		add("/nodes/" + n.ID)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Write([]byte(xml.Header))
	xml.NewEncoder(w).Encode(us)
}

func (s *Server) handleRobots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "User-agent: *\nDisallow: /progress\nDisallow: /admin\nDisallow: /login\nDisallow: /callback\nSitemap: %s/sitemap.xml\n", s.baseURL(r))
}

// excerpt collapses whitespace and cuts at a word boundary.
func excerpt(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= n {
		return s
	}
	cut := strings.LastIndex(s[:n], " ")
	if cut <= 0 {
		cut = n
	}
	return s[:cut] + "…"
}
