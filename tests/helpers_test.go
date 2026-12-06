// Package tests holds unit and integration tests for Logos Graph. They live in
// one top-level directory by design; run with `go test ./tests/...`.
package tests

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/NandMade/logos-graph/internal/curriculum"
)

// repoPath resolves a path relative to the repository root.
func repoPath(parts ...string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(append([]string{filepath.Dir(file), ".."}, parts...)...)
}

// sampleNodes loads a fresh deep copy of the sample curriculum.
func sampleNodes(t *testing.T) []*curriculum.Node {
	t.Helper()
	nodes, err := curriculum.LoadDir(repoPath("curriculum"))
	if err != nil {
		t.Fatalf("load sample curriculum: %v", err)
	}
	b, _ := json.Marshal(nodes)
	var cp []*curriculum.Node
	if err := json.Unmarshal(b, &cp); err != nil {
		t.Fatal(err)
	}
	return cp
}

func byID(nodes []*curriculum.Node, id string) *curriculum.Node {
	for _, n := range nodes {
		if n.ID == id {
			return n
		}
	}
	return nil
}

func mustCurriculum(t *testing.T, nodes []*curriculum.Node) *curriculum.Curriculum {
	t.Helper()
	c, err := curriculum.New(nodes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
