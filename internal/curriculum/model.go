// Package curriculum defines the Logos Graph knowledge-graph model, loads it
// from TOML, and enforces the pedagogical rules that make it a curriculum
// rather than a pile of links.
package curriculum

import (
	"sort"
	"strings"
)

// Node kinds.
const (
	KindUnit    = "unit"    // a domain unit (history, science, nature, reading...)
	KindMath    = "math"    // a math branch that a real domain unlocks
	KindProject = "project" // an enduring, cumulative artifact built across units
)

// Edge kinds. Edges are authored on the *source* node.
const (
	EdgeRequires      = "requires"       // this node needs `to` first
	EdgeUnlocks       = "unlocks"        // this node creates the demand for `to`
	EdgeContributesTo = "contributes_to" // this node adds a piece to project `to`
	EdgeSeeAlso       = "see_also"       // lateral, non-ordering link
)

// Worldview lens keys.
const (
	LensBiblical          = "biblical"
	LensSecular           = "secular"
	LensIntelligentDesign = "intelligent_design"
	LensEvolutionary      = "evolutionary"
)

// Resource modalities. Anything other than "reading" counts toward the
// multi-sensory requirement.
var Modalities = []string{
	"video", "audio", "primary_source", "hands_on", "field",
	"interactive", "art", "music", "reading",
}

// Domains a node may belong to.
var Domains = []string{
	"reading", "writing", "math", "nature_study", "science",
	"history", "natural_history", "geography", "philosophy",
	"language", "arts", "practical",
}

// Grades in order. Index 0 is kindergarten.
var Grades = []string{"K", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}

// GradeIndex returns 0 for K, 1..12 for numbered grades, or -1 if unknown.
func GradeIndex(g string) int {
	for i, v := range Grades {
		if strings.EqualFold(v, g) {
			return i
		}
	}
	return -1
}

// Node is one unit of the curriculum graph. One TOML file == one Node.
type Node struct {
	ID           string   `toml:"id" json:"slug"`
	Title        string   `toml:"title" json:"title"`
	Kind         string   `toml:"kind" json:"kind"`
	Grades       []string `toml:"grades" json:"grades"`
	Sequence     int      `toml:"sequence" json:"sequence"`
	Era          string   `toml:"era" json:"era,omitempty"`
	Domains      []string `toml:"domains" json:"domains"`
	Summary      string   `toml:"summary" json:"summary"`
	WhyItMatters string   `toml:"why_it_matters" json:"why_it_matters,omitempty"`
	Skills       []string `toml:"skills" json:"skills,omitempty"`

	Before Framing `toml:"before" json:"before"`
	After  Framing `toml:"after" json:"after"`

	Demand      *Demand      `toml:"demand" json:"demand,omitempty"`
	Artifact    *Artifact    `toml:"artifact" json:"artifact,omitempty"`
	Worldview   *Worldview   `toml:"worldview" json:"worldview,omitempty"`
	LiberalArts *LiberalArts `toml:"liberal_arts" json:"liberal_arts,omitempty"`

	Resources []Resource `toml:"resources" json:"resources"`
	Edges     []Edge     `toml:"edges" json:"edges"`

	SourceFile string `toml:"-" json:"source_file,omitempty"`
}

// Framing captures life before and after a discovery, tool or concept.
type Framing struct {
	Summary string   `toml:"summary" json:"summary"`
	Points  []string `toml:"points" json:"points,omitempty"`
}

// Demand names the real-world problem that makes a math branch necessary.
type Demand struct {
	Problem string `toml:"problem" json:"problem"`
}

// Artifact describes the enduring thing a project node produces.
type Artifact struct {
	Description string   `toml:"description" json:"description"`
	Form        string   `toml:"form" json:"form,omitempty"` // e.g. "bound notebook", "scale model", "map wall"
	Milestones  []string `toml:"milestones" json:"milestones,omitempty"`
}

// Worldview holds the lenses through which a history / natural-history unit
// is presented, plus a structured comparison for upper grades.
type Worldview struct {
	Lenses  []Lens   `toml:"lenses" json:"lenses"`
	Compare *Compare `toml:"compare" json:"compare,omitempty"`
}

// Lens is one fairly-presented account. StrongestCase is the steelman: the
// account as its most careful proponents would put it.
type Lens struct {
	Key           string     `toml:"key" json:"key"`
	Summary       string     `toml:"summary" json:"summary"`
	StrongestCase string     `toml:"strongest_case" json:"strongest_case"`
	Sources       []Resource `toml:"sources" json:"sources,omitempty"`
}

// Compare lets students see where believers and non-believers agree and
// where they genuinely part ways.
type Compare struct {
	Agreements    []string `toml:"agreements" json:"agreements"`
	Disagreements []string `toml:"disagreements" json:"disagreements"`
	Questions     []string `toml:"questions" json:"questions"`
}

// LiberalArts tags a node with Trivium / revised Quadrivium arts. Exactly one
// node (set in ancient Greece or Rome) carries Pivot = true; no node before it
// may carry liberal-arts tags.
type LiberalArts struct {
	Pivot      bool     `toml:"pivot" json:"pivot,omitempty"`
	Trivium    []string `toml:"trivium" json:"trivium,omitempty"`
	Quadrivium []string `toml:"quadrivium" json:"quadrivium,omitempty"`
	Notes      string   `toml:"notes" json:"notes,omitempty"`
}

// Trivium and the revised Quadrivium (science replaces astronomy, philosophy
// replaces music).
var (
	TriviumArts    = []string{"grammar", "logic", "rhetoric"}
	QuadriviumArts = []string{"arithmetic", "geometry", "science", "philosophy"}
)

// Resource is a curated, ideally free, learning input.
type Resource struct {
	Title    string `toml:"title" json:"title"`
	URL      string `toml:"url" json:"url,omitempty"`
	Modality string `toml:"modality" json:"modality,omitempty"`
	Provider string `toml:"provider" json:"provider,omitempty"`
	Free     bool   `toml:"free" json:"free"`
	Minutes  int    `toml:"minutes" json:"minutes,omitempty"`
	Notes    string `toml:"notes" json:"notes,omitempty"`
}

// Edge is a typed, directed link authored on its source node.
type Edge struct {
	To   string `toml:"to" json:"to"`
	Kind string `toml:"kind" json:"kind"`
	Why  string `toml:"why" json:"why,omitempty"`
}

// EdgeRef is an edge seen from either end.
type EdgeRef struct {
	From *Node
	To   *Node
	Kind string
	Why  string
}

// HasDomain reports whether the node lists domain d.
func (n *Node) HasDomain(d string) bool { return contains(n.Domains, d) }

// FirstGrade returns the lowest grade index the node is taught in.
func (n *Node) FirstGrade() int {
	min := len(Grades)
	for _, g := range n.Grades {
		if i := GradeIndex(g); i >= 0 && i < min {
			min = i
		}
	}
	return min
}

// GradeLabel renders grades compactly, e.g. "K", "3", "7–9".
func (n *Node) GradeLabel() string {
	idx := make([]int, 0, len(n.Grades))
	for _, g := range n.Grades {
		if i := GradeIndex(g); i >= 0 {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return ""
	}
	sort.Ints(idx)
	lo, hi := Grades[idx[0]], Grades[idx[len(idx)-1]]
	if lo == hi {
		return lo
	}
	return lo + "–" + hi
}

// Precedes reports whether a comes strictly before b in sequential order
// (first grade, then sequence number).
func Precedes(a, b *Node) bool {
	if a.FirstGrade() != b.FirstGrade() {
		return a.FirstGrade() < b.FirstGrade()
	}
	return a.Sequence < b.Sequence
}

// InGradeRange reports whether any of the node's grades fall in [lo, hi].
func (n *Node) InGradeRange(lo, hi int) bool {
	for _, g := range n.Grades {
		if i := GradeIndex(g); i >= lo && i <= hi {
			return true
		}
	}
	return false
}

// Lens returns the lens with the given key, or nil.
func (w *Worldview) Lens(key string) *Lens {
	if w == nil {
		return nil
	}
	for i := range w.Lenses {
		if w.Lenses[i].Key == key {
			return &w.Lenses[i]
		}
	}
	return nil
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
