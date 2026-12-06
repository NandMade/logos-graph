package curriculum

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// Rule identifiers. Tests and the admin report key off these.
const (
	RuleSchema         = "schema"
	RuleEdges          = "edges"
	RuleAcyclic        = "acyclic"
	RuleSequence       = "sequence-order"
	RuleBeforeAfter    = "before-after"
	RuleDemandMath     = "demand-driven-math"
	RuleProject        = "cumulative-project"
	RuleMultiSensory   = "multi-sensory"
	RuleKindergarten   = "kindergarten-scope"
	RuleWorldview      = "worldview-progression"
	RuleFairness       = "worldview-fairness"
	RuleClassicalPivot = "classical-pivot"
)

// Severity of an issue. Errors fail `logos validate` and block seeding.
type Severity string

const (
	Error   Severity = "error"
	Warning Severity = "warning"
)

// Issue is one finding.
type Issue struct {
	NodeID   string
	Rule     string
	Severity Severity
	Message  string
}

func (i Issue) String() string {
	return fmt.Sprintf("%s [%s] %s: %s", i.Severity, i.Rule, i.NodeID, i.Message)
}

// Report collects issues.
type Report struct{ Issues []Issue }

// OK is true when there are no errors (warnings allowed).
func (r Report) OK() bool { return len(r.Errors()) == 0 }

// Errors returns error-severity issues.
func (r Report) Errors() []Issue { return r.filter(Error) }

// Warnings returns warning-severity issues.
func (r Report) Warnings() []Issue { return r.filter(Warning) }

// Has reports whether any issue matches node and rule ("" matches any).
func (r Report) Has(nodeID, rule string) bool {
	for _, i := range r.Issues {
		if (nodeID == "" || i.NodeID == nodeID) && (rule == "" || i.Rule == rule) {
			return true
		}
	}
	return false
}

func (r Report) filter(s Severity) []Issue {
	var out []Issue
	for _, i := range r.Issues {
		if i.Severity == s {
			out = append(out, i)
		}
	}
	return out
}

// Pedagogy settings that are deliberate choices, kept in one place so they
// are easy to revisit.
var (
	// Kindergarten: reading, writing, counting-based arithmetic, nature.
	KindergartenDomains = []string{"reading", "writing", "math", "nature_study"}
	// Grades 1–6 and 7–12 boundaries for worldview progression.
	LowerGradesLo, LowerGradesHi = 1, 6
	UpperGradesLo, UpperGradesHi = 7, 12
	// Eras that may host the classical pivot.
	ClassicalEraMarkers = []string{"greece", "greek", "rome", "roman", "hellen"}
	// Words that usually signal a caricature rather than a fair account.
	// A tripwire for review, not a verdict: hits are warnings.
	LoadedTerms = []string{
		"pseudoscience", "pseudo-science", "debunked", "fairy tale", "fairytale",
		"anti-science", "superstition", "brainwashed", "just a theory",
		"nonsense", "stupid", "ignorant", "delusion",
	}
	// Lens fields that must be at least this long to count as a real account.
	MinLensChars = 40
)

var slugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Validate runs every rule and returns the findings sorted for stable output.
func Validate(c *Curriculum) Report {
	v := &validator{c: c}
	for _, n := range c.Nodes() {
		v.schema(n)
		v.edges(n)
		v.beforeAfter(n)
		v.demandMath(n)
		v.project(n)
		v.multiSensory(n)
		v.kindergarten(n)
		v.worldview(n)
	}
	v.acyclic()
	v.classicalPivot()
	sort.SliceStable(v.issues, func(i, j int) bool {
		a, b := v.issues[i], v.issues[j]
		if a.Severity != b.Severity {
			return a.Severity == Error
		}
		if a.NodeID != b.NodeID {
			return a.NodeID < b.NodeID
		}
		return a.Rule < b.Rule
	})
	return Report{Issues: v.issues}
}

type validator struct {
	c      *Curriculum
	issues []Issue
}

func (v *validator) add(n *Node, rule string, sev Severity, format string, args ...any) {
	id := ""
	if n != nil {
		id = n.ID
	}
	v.issues = append(v.issues, Issue{NodeID: id, Rule: rule, Severity: sev, Message: fmt.Sprintf(format, args...)})
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

func (v *validator) schema(n *Node) {
	if !slugRE.MatchString(n.ID) {
		v.add(n, RuleSchema, Error, "id must be a lowercase-hyphenated slug")
	}
	if blank(n.Title) {
		v.add(n, RuleSchema, Error, "title is required")
	}
	if !contains([]string{KindUnit, KindMath, KindProject}, n.Kind) {
		v.add(n, RuleSchema, Error, "kind must be unit, math or project (got %q)", n.Kind)
	}
	if len(n.Grades) == 0 {
		v.add(n, RuleSchema, Error, "at least one grade is required")
	}
	for _, g := range n.Grades {
		if GradeIndex(g) < 0 {
			v.add(n, RuleSchema, Error, "unknown grade %q (use K, 1..12)", g)
		}
	}
	if n.Sequence <= 0 {
		v.add(n, RuleSchema, Error, "sequence must be a positive integer")
	}
	if blank(n.Summary) {
		v.add(n, RuleSchema, Error, "summary is required")
	}
	if len(n.Domains) == 0 && n.Kind != KindProject {
		v.add(n, RuleSchema, Error, "at least one domain is required")
	}
	for _, d := range n.Domains {
		if !contains(Domains, d) {
			v.add(n, RuleSchema, Error, "unknown domain %q", d)
		}
	}
	if n.Kind == KindMath && !n.HasDomain("math") {
		v.add(n, RuleSchema, Error, "math nodes must include the math domain")
	}
	for _, r := range append(append([]Resource{}, n.Resources...), lensSources(n)...) {
		if blank(r.Title) {
			v.add(n, RuleSchema, Error, "every resource needs a title")
		}
		if r.Modality != "" && !contains(Modalities, r.Modality) {
			v.add(n, RuleSchema, Error, "resource %q has unknown modality %q", r.Title, r.Modality)
		}
		if r.URL != "" {
			if u, err := url.Parse(r.URL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				v.add(n, RuleSchema, Error, "resource %q has an invalid URL", r.Title)
			}
		}
	}
}

func lensSources(n *Node) []Resource {
	if n.Worldview == nil {
		return nil
	}
	var rs []Resource
	for _, l := range n.Worldview.Lenses {
		rs = append(rs, l.Sources...)
	}
	return rs
}

func (v *validator) edges(n *Node) {
	seen := map[string]bool{}
	for _, e := range n.Edges {
		if !contains([]string{EdgeRequires, EdgeUnlocks, EdgeContributesTo, EdgeSeeAlso}, e.Kind) {
			v.add(n, RuleEdges, Error, "edge to %q has unknown kind %q", e.To, e.Kind)
			continue
		}
		to, ok := v.c.Node(e.To)
		if !ok {
			v.add(n, RuleEdges, Error, "edge %s → %q points at a node that does not exist", e.Kind, e.To)
			continue
		}
		if e.To == n.ID {
			v.add(n, RuleEdges, Error, "node links to itself")
		}
		key := e.Kind + ">" + e.To
		if seen[key] {
			v.add(n, RuleEdges, Warning, "duplicate %s edge to %q", e.Kind, e.To)
		}
		seen[key] = true
		if e.Kind == EdgeContributesTo && to.Kind != KindProject {
			v.add(n, RuleEdges, Error, "contributes_to must target a project node (%q is %s)", e.To, to.Kind)
		}
		if e.Kind != EdgeSeeAlso && e.Kind != EdgeContributesTo && to.Kind == KindProject {
			v.add(n, RuleEdges, Error, "%s edges may not target project %q; use contributes_to", e.Kind, e.To)
		}
		if e.Kind == EdgeRequires && !Precedes(to, n) {
			v.add(n, RuleSequence, Error, "requires %q, which is sequenced at or after this node", e.To)
		}
		if blank(e.Why) && e.Kind != EdgeSeeAlso {
			v.add(n, RuleEdges, Warning, "%s edge to %q has no `why`; say why the link matters", e.Kind, e.To)
		}
	}
}

func (v *validator) beforeAfter(n *Node) {
	if n.Kind == KindProject {
		if n.Artifact == nil || blank(n.Artifact.Description) {
			v.add(n, RuleProject, Error, "project nodes must describe the enduring artifact ([artifact] description)")
		}
		return
	}
	if blank(n.Before.Summary) {
		v.add(n, RuleBeforeAfter, Error, "[before] summary is required: what was life like before this?")
	}
	if blank(n.After.Summary) {
		v.add(n, RuleBeforeAfter, Error, "[after] summary is required: how did life, risk or capability change?")
	}
}

func (v *validator) demandMath(n *Node) {
	if n.Kind != KindMath {
		return
	}
	if n.Demand == nil || blank(n.Demand.Problem) {
		v.add(n, RuleDemandMath, Error, "math nodes need [demand] problem: the real problem that makes this math necessary")
	}
	var earliest *Node
	for _, r := range v.c.In(n.ID) {
		if r.Kind != EdgeUnlocks || r.From.Kind == KindMath {
			continue
		}
		if earliest == nil || Precedes(r.From, earliest) {
			earliest = r.From
		}
	}
	if earliest == nil {
		v.add(n, RuleDemandMath, Error, "no non-math node unlocks this; math must branch off a real domain")
		return
	}
	if !Precedes(earliest, n) {
		v.add(n, RuleDemandMath, Error, "taught before %q, the domain that creates its demand", earliest.ID)
	}
}

func (v *validator) project(n *Node) {
	if n.Kind == KindProject {
		if len(v.c.Contributors(n.ID)) == 0 {
			v.add(n, RuleProject, Warning, "no units contribute to this project yet")
		}
		return
	}
	for _, e := range n.Edges {
		if e.Kind == EdgeContributesTo {
			return
		}
	}
	v.add(n, RuleProject, Error, "add a contributes_to edge: every unit must add to a lasting cumulative project")
}

func (v *validator) multiSensory(n *Node) {
	if n.Kind == KindProject {
		return
	}
	free := 0
	modes := map[string]bool{}
	nonReading := false
	for _, r := range n.Resources {
		if !r.Free {
			continue
		}
		free++
		m := r.Modality
		if m == "" {
			m = "reading"
		}
		modes[m] = true
		if m != "reading" {
			nonReading = true
		}
	}
	if free < 2 {
		v.add(n, RuleMultiSensory, Error, "needs at least 2 free resources (has %d)", free)
	}
	if len(modes) < 2 || !nonReading {
		v.add(n, RuleMultiSensory, Error, "free resources must span at least 2 modalities, at least one beyond reading")
	}
}

func (v *validator) kindergarten(n *Node) {
	if !contains(n.Grades, "K") || n.Kind == KindProject {
		return
	}
	for _, d := range n.Domains {
		if !contains(KindergartenDomains, d) {
			v.add(n, RuleKindergarten, Error, "kindergarten covers reading, writing, counting-based math and nature study; %q is out of scope", d)
		}
	}
	if n.Worldview != nil && len(n.Worldview.Lenses) > 0 {
		v.add(n, RuleKindergarten, Warning, "kindergarten nodes normally carry no worldview comparison")
	}
}

func (v *validator) worldview(n *Node) {
	w := n.Worldview
	if w != nil {
		for _, l := range w.Lenses {
			if !contains([]string{LensBiblical, LensSecular, LensIntelligentDesign, LensEvolutionary}, l.Key) {
				v.add(n, RuleWorldview, Error, "unknown lens %q", l.Key)
			}
			if len(strings.TrimSpace(l.Summary)) < MinLensChars || len(strings.TrimSpace(l.StrongestCase)) < MinLensChars {
				v.add(n, RuleFairness, Error, "lens %q needs a real summary and strongest_case (the account as its best proponents would give it)", l.Key)
			}
			text := strings.ToLower(l.Summary + " " + l.StrongestCase)
			for _, t := range LoadedTerms {
				if strings.Contains(text, t) {
					v.add(n, RuleFairness, Warning, "lens %q uses %q; check it is not a caricature", l.Key, t)
				}
			}
		}
	}

	hist, nat := n.HasDomain("history"), n.HasDomain("natural_history")
	if !hist && !nat {
		return
	}
	need := func(key, why string) {
		if w.Lens(key) == nil {
			v.add(n, RuleWorldview, Error, "missing %q lens: %s", key, why)
		}
	}
	if n.InGradeRange(LowerGradesLo, LowerGradesHi) {
		need(LensBiblical, "grades 1–6 teach ancient and natural history from a biblical perspective")
	}
	if n.InGradeRange(UpperGradesLo, UpperGradesHi) {
		need(LensSecular, "grades 7–12 introduce secular accounts")
		need(LensBiblical, "grades 7–12 compare secular accounts with the biblical one")
		if nat {
			need(LensIntelligentDesign, "upper-grade natural history presents Intelligent Design fairly")
			need(LensEvolutionary, "upper-grade natural history presents evolutionary theory fairly")
		}
		if w == nil || w.Compare == nil || len(w.Compare.Agreements) == 0 ||
			len(w.Compare.Disagreements) == 0 || len(w.Compare.Questions) == 0 {
			v.add(n, RuleWorldview, Error, "grades 7–12 need [worldview.compare] with agreements, disagreements and questions")
		}
	}
}

func (v *validator) acyclic() {
	const (
		white = iota
		grey
		black
	)
	color := map[string]int{}
	var stack []string
	var visit func(id string) bool
	visit = func(id string) bool {
		color[id] = grey
		stack = append(stack, id)
		for _, r := range v.c.LeadsTo(id) {
			switch color[r.To.ID] {
			case grey:
				start := 0
				for i, s := range stack {
					if s == r.To.ID {
						start = i
					}
				}
				cycle := append(append([]string{}, stack[start:]...), r.To.ID)
				n, _ := v.c.Node(r.To.ID)
				v.add(n, RuleAcyclic, Error, "cycle: %s", strings.Join(cycle, " → "))
				return true
			case white:
				if visit(r.To.ID) {
					return true
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[id] = black
		return false
	}
	for _, n := range v.c.Nodes() {
		if color[n.ID] == white {
			stack = stack[:0]
			visit(n.ID)
		}
	}
}

func (v *validator) classicalPivot() {
	var pivots []*Node
	for _, n := range v.c.Nodes() {
		la := n.LiberalArts
		if la == nil {
			continue
		}
		for _, a := range la.Trivium {
			if !contains(TriviumArts, a) {
				v.add(n, RuleClassicalPivot, Error, "%q is not a Trivium art (grammar, logic, rhetoric)", a)
			}
		}
		for _, a := range la.Quadrivium {
			switch {
			case a == "astronomy":
				v.add(n, RuleClassicalPivot, Error, "the revised Quadrivium replaces astronomy with science")
			case a == "music":
				v.add(n, RuleClassicalPivot, Error, "the revised Quadrivium replaces music with philosophy")
			case !contains(QuadriviumArts, a):
				v.add(n, RuleClassicalPivot, Error, "%q is not in the revised Quadrivium (arithmetic, geometry, science, philosophy)", a)
			}
		}
		if la.Pivot {
			pivots = append(pivots, n)
		}
	}
	if len(pivots) > 1 {
		ids := make([]string, len(pivots))
		for i, p := range pivots {
			ids[i] = p.ID
		}
		v.add(pivots[1], RuleClassicalPivot, Error, "only one pivot node is allowed (found %s)", strings.Join(ids, ", "))
	}
	if len(pivots) == 0 {
		for _, n := range v.c.Nodes() {
			if n.LiberalArts != nil && (len(n.LiberalArts.Trivium) > 0 || len(n.LiberalArts.Quadrivium) > 0) {
				v.add(n, RuleClassicalPivot, Error, "liberal-arts tags used but no node is marked as the Greece/Rome pivot")
			}
		}
		return
	}
	p := pivots[0]
	era := strings.ToLower(p.Era)
	ok := false
	for _, m := range ClassicalEraMarkers {
		if strings.Contains(era, m) {
			ok = true
		}
	}
	if !ok {
		v.add(p, RuleClassicalPivot, Error, "the pivot must be set in ancient Greece or Rome (era is %q)", p.Era)
	}
	if len(p.LiberalArts.Trivium) != len(TriviumArts) || len(p.LiberalArts.Quadrivium) != len(QuadriviumArts) {
		v.add(p, RuleClassicalPivot, Error, "the pivot node must introduce all three Trivium and all four revised Quadrivium arts")
	}
	for _, n := range v.c.Nodes() {
		if n == p || n.LiberalArts == nil || (len(n.LiberalArts.Trivium) == 0 && len(n.LiberalArts.Quadrivium) == 0) {
			continue
		}
		if Precedes(n, p) {
			v.add(n, RuleClassicalPivot, Error, "uses liberal-arts tags before the classical pivot %q", p.ID)
		}
	}
}
