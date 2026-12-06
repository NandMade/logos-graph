package tests

import (
	"testing"

	"github.com/NandMade/logos-graph/internal/curriculum"
)

// Each case breaks one pedagogical rule on an otherwise-valid curriculum and
// asserts the validator catches exactly that rule on that node.
func TestValidationRules(t *testing.T) {
	type mut func(nodes []*curriculum.Node)
	cases := []struct {
		name   string
		node   string
		rule   string
		mutate mut
	}{
		{"before framing required", "counting-the-garden", curriculum.RuleBeforeAfter, func(ns []*curriculum.Node) {
			byID(ns, "counting-the-garden").Before.Summary = ""
		}},
		{"after framing required", "first-cities-and-the-cubit", curriculum.RuleBeforeAfter, func(ns []*curriculum.Node) {
			byID(ns, "first-cities-and-the-cubit").After.Summary = "  "
		}},
		{"math needs a stated demand", "geometry-of-the-field", curriculum.RuleDemandMath, func(ns []*curriculum.Node) {
			byID(ns, "geometry-of-the-field").Demand = nil
		}},
		{"math must branch off a domain", "geometry-of-the-field", curriculum.RuleDemandMath, func(ns []*curriculum.Node) {
			n := byID(ns, "first-cities-and-the-cubit")
			n.Edges = dropEdge(n.Edges, "geometry-of-the-field")
		}},
		{"math may not precede its demand", "geometry-of-the-field", curriculum.RuleDemandMath, func(ns []*curriculum.Node) {
			byID(ns, "geometry-of-the-field").Sequence = 290
		}},
		{"math unlocked only by math does not count", "probability-and-chance", curriculum.RuleDemandMath, func(ns []*curriculum.Node) {
			o := byID(ns, "origins-of-life-and-design")
			o.Edges = dropEdge(o.Edges, "probability-and-chance")
			g := byID(ns, "geometry-of-the-field")
			g.Edges = append(g.Edges, curriculum.Edge{To: "probability-and-chance", Kind: "unlocks", Why: "x"})
		}},
		{"units add to a cumulative project", "probability-and-chance", curriculum.RuleProject, func(ns []*curriculum.Node) {
			n := byID(ns, "probability-and-chance")
			n.Edges = dropEdge(n.Edges, "builders-notebook")
		}},
		{"projects describe their artifact", "nature-journal", curriculum.RuleProject, func(ns []*curriculum.Node) {
			byID(ns, "nature-journal").Artifact = nil
		}},
		{"reading-only is not multi-sensory", "counting-the-garden", curriculum.RuleMultiSensory, func(ns []*curriculum.Node) {
			n := byID(ns, "counting-the-garden")
			for i := range n.Resources {
				n.Resources[i].Modality = "reading"
			}
		}},
		{"paid resources don't count", "calculus-of-change", curriculum.RuleMultiSensory, func(ns []*curriculum.Node) {
			n := byID(ns, "calculus-of-change")
			for i := range n.Resources {
				n.Resources[i].Free = false
			}
		}},
		{"kindergarten scope", "counting-the-garden", curriculum.RuleKindergarten, func(ns []*curriculum.Node) {
			n := byID(ns, "counting-the-garden")
			n.Domains = append(n.Domains, "history")
		}},
		{"grades 1-6 need the biblical lens", "first-cities-and-the-cubit", curriculum.RuleWorldview, func(ns []*curriculum.Node) {
			byID(ns, "first-cities-and-the-cubit").Worldview = nil
		}},
		{"upper natural history needs Intelligent Design", "origins-of-life-and-design", curriculum.RuleWorldview, func(ns []*curriculum.Node) {
			dropLens(byID(ns, "origins-of-life-and-design"), curriculum.LensIntelligentDesign)
		}},
		{"upper natural history needs evolutionary theory", "origins-of-life-and-design", curriculum.RuleWorldview, func(ns []*curriculum.Node) {
			dropLens(byID(ns, "origins-of-life-and-design"), curriculum.LensEvolutionary)
		}},
		{"upper history needs the secular account", "kepler-newton-and-motion", curriculum.RuleWorldview, func(ns []*curriculum.Node) {
			dropLens(byID(ns, "kepler-newton-and-motion"), curriculum.LensSecular)
		}},
		{"upper grades need a comparison", "origins-of-life-and-design", curriculum.RuleWorldview, func(ns []*curriculum.Node) {
			byID(ns, "origins-of-life-and-design").Worldview.Compare = nil
		}},
		{"lenses must be steelmanned", "origins-of-life-and-design", curriculum.RuleFairness, func(ns []*curriculum.Node) {
			byID(ns, "origins-of-life-and-design").Worldview.Lens(curriculum.LensIntelligentDesign).StrongestCase = "Not science."
		}},
		{"astronomy was replaced by science", "kepler-newton-and-motion", curriculum.RuleClassicalPivot, func(ns []*curriculum.Node) {
			byID(ns, "kepler-newton-and-motion").LiberalArts.Quadrivium = []string{"astronomy"}
		}},
		{"music was replaced by philosophy", "kepler-newton-and-motion", curriculum.RuleClassicalPivot, func(ns []*curriculum.Node) {
			byID(ns, "kepler-newton-and-motion").LiberalArts.Quadrivium = []string{"music"}
		}},
		{"no liberal arts before the pivot", "first-cities-and-the-cubit", curriculum.RuleClassicalPivot, func(ns []*curriculum.Node) {
			byID(ns, "first-cities-and-the-cubit").LiberalArts = &curriculum.LiberalArts{Trivium: []string{"grammar"}}
		}},
		{"pivot must be Greece or Rome", "athens-and-the-liberal-arts", curriculum.RuleClassicalPivot, func(ns []*curriculum.Node) {
			byID(ns, "athens-and-the-liberal-arts").Era = "Ancient Egypt"
		}},
		{"pivot introduces all seven arts", "athens-and-the-liberal-arts", curriculum.RuleClassicalPivot, func(ns []*curriculum.Node) {
			byID(ns, "athens-and-the-liberal-arts").LiberalArts.Quadrivium = []string{"arithmetic", "geometry"}
		}},
		{"dangling edge", "counting-the-garden", curriculum.RuleEdges, func(ns []*curriculum.Node) {
			n := byID(ns, "counting-the-garden")
			n.Edges = append(n.Edges, curriculum.Edge{To: "does-not-exist", Kind: "unlocks", Why: "x"})
		}},
		{"contributes_to must target a project", "counting-the-garden", curriculum.RuleEdges, func(ns []*curriculum.Node) {
			n := byID(ns, "counting-the-garden")
			n.Edges = append(n.Edges, curriculum.Edge{To: "geometry-of-the-field", Kind: "contributes_to", Why: "x"})
		}},
		{"prerequisites come first", "first-cities-and-the-cubit", curriculum.RuleSequence, func(ns []*curriculum.Node) {
			n := byID(ns, "first-cities-and-the-cubit")
			n.Edges = append(n.Edges, curriculum.Edge{To: "calculus-of-change", Kind: "requires", Why: "x"})
		}},
		{"graph must be acyclic", "", curriculum.RuleAcyclic, func(ns []*curriculum.Node) {
			n := byID(ns, "calculus-of-change")
			n.Edges = append(n.Edges, curriculum.Edge{To: "kepler-newton-and-motion", Kind: "unlocks", Why: "x"})
		}},
		{"grades are K..12", "counting-the-garden", curriculum.RuleSchema, func(ns []*curriculum.Node) {
			byID(ns, "counting-the-garden").Grades = []string{"13"}
		}},
		{"resource URLs must be http(s)", "counting-the-garden", curriculum.RuleSchema, func(ns []*curriculum.Node) {
			byID(ns, "counting-the-garden").Resources[2].URL = "javascript:alert(1)"
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nodes := sampleNodes(t)
			tc.mutate(nodes)
			rep := curriculum.Validate(mustCurriculum(t, nodes))
			if rep.OK() {
				t.Fatalf("expected a validation error for rule %s", tc.rule)
			}
			if !rep.Has(tc.node, tc.rule) {
				t.Fatalf("expected %s on %q, got:\n%v", tc.rule, tc.node, rep.Issues)
			}
		})
	}
}

func TestLoadedTermsWarnWithoutFailing(t *testing.T) {
	nodes := sampleNodes(t)
	l := byID(nodes, "origins-of-life-and-design").Worldview.Lens(curriculum.LensEvolutionary)
	l.Summary += " Critics call design arguments pseudoscience."
	rep := curriculum.Validate(mustCurriculum(t, nodes))
	if !rep.OK() {
		t.Fatalf("loaded terms should warn, not fail: %v", rep.Errors())
	}
	if len(rep.Warnings()) != 1 || rep.Warnings()[0].Rule != curriculum.RuleFairness {
		t.Fatalf("expected one fairness warning, got %v", rep.Warnings())
	}
}

func dropEdge(es []curriculum.Edge, to string) []curriculum.Edge {
	var out []curriculum.Edge
	for _, e := range es {
		if e.To != to {
			out = append(out, e)
		}
	}
	return out
}

func dropLens(n *curriculum.Node, key string) {
	var out []curriculum.Lens
	for _, l := range n.Worldview.Lenses {
		if l.Key != key {
			out = append(out, l)
		}
	}
	n.Worldview.Lenses = out
}
