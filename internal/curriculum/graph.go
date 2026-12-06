package curriculum

import (
	"fmt"
	"sort"
)

// Curriculum is an indexed, immutable snapshot of the graph. Build one with
// New; never mutate it afterwards (the web server shares it across requests).
type Curriculum struct {
	byID    map[string]*Node
	ordered []*Node
	out     map[string][]EdgeRef
	in      map[string][]EdgeRef
}

// New indexes nodes. It fails only on duplicate IDs; everything else
// (dangling edges, pedagogy rules) is reported by Validate.
func New(nodes []*Node) (*Curriculum, error) {
	c := &Curriculum{
		byID: make(map[string]*Node, len(nodes)),
		out:  map[string][]EdgeRef{},
		in:   map[string][]EdgeRef{},
	}
	for _, n := range nodes {
		if prev, dup := c.byID[n.ID]; dup {
			return nil, fmt.Errorf("duplicate node id %q (%s and %s)", n.ID, prev.SourceFile, n.SourceFile)
		}
		c.byID[n.ID] = n
		c.ordered = append(c.ordered, n)
	}
	sort.SliceStable(c.ordered, func(i, j int) bool {
		a, b := c.ordered[i], c.ordered[j]
		if a.FirstGrade() != b.FirstGrade() {
			return a.FirstGrade() < b.FirstGrade()
		}
		if a.Sequence != b.Sequence {
			return a.Sequence < b.Sequence
		}
		return a.ID < b.ID
	})
	for _, n := range c.ordered {
		for _, e := range n.Edges {
			to, ok := c.byID[e.To]
			if !ok {
				continue // reported by Validate
			}
			ref := EdgeRef{From: n, To: to, Kind: e.Kind, Why: e.Why}
			c.out[n.ID] = append(c.out[n.ID], ref)
			c.in[to.ID] = append(c.in[to.ID], ref)
		}
	}
	return c, nil
}

// Node returns a node by ID.
func (c *Curriculum) Node(id string) (*Node, bool) { n, ok := c.byID[id]; return n, ok }

// Nodes returns all nodes in sequential (grade, sequence) order.
func (c *Curriculum) Nodes() []*Node { return c.ordered }

// Len is the number of nodes.
func (c *Curriculum) Len() int { return len(c.ordered) }

// Out returns edges authored on id.
func (c *Curriculum) Out(id string) []EdgeRef { return c.out[id] }

// In returns edges pointing at id.
func (c *Curriculum) In(id string) []EdgeRef { return c.in[id] }

// GradeGroup is one grade's slice of the sequential view.
type GradeGroup struct {
	Grade string
	Nodes []*Node
}

// ByGrade groups non-project nodes under their first grade, in order.
func (c *Curriculum) ByGrade() []GradeGroup {
	var groups []GradeGroup
	for _, n := range c.ordered {
		if n.Kind == KindProject {
			continue
		}
		fg := n.FirstGrade()
		if fg >= len(Grades) {
			continue
		}
		g := Grades[fg]
		if len(groups) == 0 || groups[len(groups)-1].Grade != g {
			groups = append(groups, GradeGroup{Grade: g})
		}
		groups[len(groups)-1].Nodes = append(groups[len(groups)-1].Nodes, n)
	}
	return groups
}

// Projects returns project nodes in order.
func (c *Curriculum) Projects() []*Node {
	var ps []*Node
	for _, n := range c.ordered {
		if n.Kind == KindProject {
			ps = append(ps, n)
		}
	}
	return ps
}

// Contributors returns nodes that contribute to project id, in order.
func (c *Curriculum) Contributors(id string) []EdgeRef {
	var refs []EdgeRef
	for _, r := range c.in[id] {
		if r.Kind == EdgeContributesTo {
			refs = append(refs, r)
		}
	}
	sortRefs(refs, func(r EdgeRef) *Node { return r.From })
	return refs
}

// LeadsTo returns the "knowledge flows forward" children of id: nodes that id
// unlocks, plus nodes that require id. This is the relation the recursive
// graph view walks.
func (c *Curriculum) LeadsTo(id string) []EdgeRef {
	var refs []EdgeRef
	for _, r := range c.out[id] {
		if r.Kind == EdgeUnlocks {
			refs = append(refs, r)
		}
	}
	for _, r := range c.in[id] {
		if r.Kind == EdgeRequires {
			// r.From requires id, so id leads to r.From.
			refs = append(refs, EdgeRef{From: r.To, To: r.From, Kind: EdgeRequires, Why: r.Why})
		}
	}
	sortRefs(refs, func(r EdgeRef) *Node { return r.To })
	return refs
}

// LeadsFrom is the inverse of LeadsTo: what made this node possible.
func (c *Curriculum) LeadsFrom(id string) []EdgeRef {
	var refs []EdgeRef
	for _, r := range c.in[id] {
		if r.Kind == EdgeUnlocks {
			refs = append(refs, r)
		}
	}
	for _, r := range c.out[id] {
		if r.Kind == EdgeRequires {
			refs = append(refs, EdgeRef{From: r.To, To: r.From, Kind: EdgeRequires, Why: r.Why})
		}
	}
	sortRefs(refs, func(r EdgeRef) *Node { return r.From })
	return refs
}

// TreeNode is one entry of the recursive graph view.
type TreeNode struct {
	Node     *Node
	Via      string // edge kind that led here ("" for roots)
	Why      string
	Ref      bool // already expanded elsewhere; render as a pointer
	Children []*TreeNode
	Depth    int
}

// MaxTreeDepth bounds recursion even if validation was skipped.
const MaxTreeDepth = 24

// Tree builds the recursive view: roots are non-project nodes nothing leads
// into; each node is fully expanded once and referenced thereafter.
func (c *Curriculum) Tree() []*TreeNode {
	expanded := map[string]bool{}
	var walk func(n *Node, via, why string, depth int) *TreeNode
	walk = func(n *Node, via, why string, depth int) *TreeNode {
		t := &TreeNode{Node: n, Via: via, Why: why, Depth: depth}
		if expanded[n.ID] || depth >= MaxTreeDepth {
			t.Ref = true
			return t
		}
		expanded[n.ID] = true
		for _, r := range c.LeadsTo(n.ID) {
			t.Children = append(t.Children, walk(r.To, r.Kind, r.Why, depth+1))
		}
		return t
	}
	var roots []*TreeNode
	for _, n := range c.ordered {
		if n.Kind == KindProject || len(c.LeadsFrom(n.ID)) > 0 {
			continue
		}
		roots = append(roots, walk(n, "", "", 0))
	}
	// Anything unreachable from a root (only possible with cycles) still shows.
	for _, n := range c.ordered {
		if n.Kind != KindProject && !expanded[n.ID] {
			roots = append(roots, walk(n, "", "", 0))
		}
	}
	return roots
}

func sortRefs(refs []EdgeRef, key func(EdgeRef) *Node) {
	sort.SliceStable(refs, func(i, j int) bool {
		a, b := key(refs[i]), key(refs[j])
		if a.FirstGrade() != b.FirstGrade() {
			return a.FirstGrade() < b.FirstGrade()
		}
		if a.Sequence != b.Sequence {
			return a.Sequence < b.Sequence
		}
		return a.ID < b.ID
	})
}
