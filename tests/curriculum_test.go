package tests

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/NandMade/logos-graph/internal/curriculum"
)

func TestSampleCurriculumIsValid(t *testing.T) {
	c, rep, err := curriculum.LoadAndValidate(repoPath("curriculum"))
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range rep.Issues {
		t.Errorf("unexpected issue: %s", i)
	}
	if c.Len() < 10 {
		t.Fatalf("expected the sample curriculum, got %d nodes", c.Len())
	}
}

func TestSequentialOrderIsGradeThenSequence(t *testing.T) {
	c := mustCurriculum(t, sampleNodes(t))
	nodes := c.Nodes()
	for i := 1; i < len(nodes); i++ {
		if curriculum.Precedes(nodes[i], nodes[i-1]) {
			t.Errorf("%s sorted after %s", nodes[i-1].ID, nodes[i].ID)
		}
	}
	groups := c.ByGrade()
	if groups[0].Grade != "K" {
		t.Errorf("first group = %s, want K", groups[0].Grade)
	}
	for _, g := range groups {
		for _, n := range g.Nodes {
			if n.Kind == curriculum.KindProject {
				t.Errorf("projects must not appear in grade groups: %s", n.ID)
			}
		}
	}
}

func TestLeadsToFollowsUnlocksAndReverseRequires(t *testing.T) {
	c := mustCurriculum(t, sampleNodes(t))
	ids := func(refs []curriculum.EdgeRef) string {
		var s []string
		for _, r := range refs {
			s = append(s, r.To.ID)
		}
		return strings.Join(s, ",")
	}
	// first-cities unlocks geometry; athens requires first-cities.
	if got := ids(c.LeadsTo("first-cities-and-the-cubit")); got != "geometry-of-the-field,athens-and-the-liberal-arts" {
		t.Errorf("LeadsTo = %q", got)
	}
	from := c.LeadsFrom("calculus-of-change")
	if len(from) != 1 || from[0].From.ID != "kepler-newton-and-motion" {
		t.Errorf("calculus should be made possible by kepler-newton-and-motion, got %+v", from)
	}
}

func TestTreeExpandsEachNodeOnceAndMarksRepeats(t *testing.T) {
	nodes := sampleNodes(t)
	// A second path into calculus: probability also unlocks it.
	p := byID(nodes, "probability-and-chance")
	p.Edges = append(p.Edges, curriculum.Edge{To: "calculus-of-change", Kind: curriculum.EdgeUnlocks, Why: "test"})
	c := mustCurriculum(t, nodes)

	expanded, refs := map[string]int{}, map[string]int{}
	var walk func([]*curriculum.TreeNode)
	walk = func(ts []*curriculum.TreeNode) {
		for _, tn := range ts {
			if tn.Ref {
				refs[tn.Node.ID]++
			} else {
				expanded[tn.Node.ID]++
			}
			walk(tn.Children)
		}
	}
	walk(c.Tree())
	for id, n := range expanded {
		if n != 1 {
			t.Errorf("%s expanded %d times", id, n)
		}
	}
	if refs["calculus-of-change"] != 1 {
		t.Errorf("calculus should appear once as a reference, got %d", refs["calculus-of-change"])
	}
	if expanded["book-of-centuries"] != 0 {
		t.Error("projects belong in the projects section, not the tree")
	}
}

func TestGradeLabel(t *testing.T) {
	n := &curriculum.Node{Grades: []string{"12", "K", "3"}}
	if got := n.GradeLabel(); got != "K–12" {
		t.Errorf("GradeLabel = %q", got)
	}
	if (&curriculum.Node{Grades: []string{"7"}}).GradeLabel() != "7" {
		t.Error("single grade label")
	}
}

func TestLoaderRejectsUnknownKeys(t *testing.T) {
	fsys := fstest.MapFS{"a.toml": {Data: []byte("id = \"a\"\ntitle = \"A\"\nbefor = \"typo\"\n")}}
	_, err := curriculum.LoadFS(fsys)
	if err == nil || !strings.Contains(err.Error(), "befor") {
		t.Fatalf("expected unknown-key error naming 'befor', got %v", err)
	}
}

func TestLoaderSkipsUnderscoreFiles(t *testing.T) {
	fsys := fstest.MapFS{"_template.toml": {Data: []byte("not = valid = toml")}}
	nodes, err := curriculum.LoadFS(fsys)
	if err != nil || len(nodes) != 0 {
		t.Fatalf("underscore files should be ignored: %v %v", nodes, err)
	}
}

func TestDuplicateIDsAreRejected(t *testing.T) {
	_, err := curriculum.New([]*curriculum.Node{{ID: "x"}, {ID: "x"}})
	if err == nil {
		t.Fatal("expected duplicate id error")
	}
}
