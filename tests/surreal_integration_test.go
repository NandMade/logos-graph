//go:build integration

package tests

// Live SurrealDB integration test.
//
//	docker compose up -d surrealdb
//	LOGOS_TEST_SURREAL_URL=http://localhost:8000 go test -tags integration ./tests/...

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/NandMade/logos-graph/internal/curriculum"
	"github.com/NandMade/logos-graph/internal/store"
	"github.com/NandMade/logos-graph/internal/store/surreal"
)

func TestSurrealIntegration(t *testing.T) {
	url := os.Getenv("LOGOS_TEST_SURREAL_URL")
	if url == "" {
		t.Skip("set LOGOS_TEST_SURREAL_URL to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	client := surreal.NewClient(surreal.Config{
		URL: url, Namespace: "logos_test", Database: "it_" + store.NewID(),
		User: envOr("LOGOS_TEST_SURREAL_USER", "root"), Pass: envOr("LOGOS_TEST_SURREAL_PASS", "root"),
	})
	schema, err := os.ReadFile(repoPath("db", "schema.surql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Query(ctx, string(schema), nil); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	s := surreal.New(client)

	// Curriculum round trip: TOML -> SurrealDB -> identical validated graph.
	nodes := sampleNodes(t)
	if err := s.ReplaceNodes(ctx, nodes); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := s.ReplaceNodes(ctx, nodes); err != nil {
		t.Fatalf("reseed must be idempotent: %v", err)
	}
	loaded, err := s.LoadNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c := mustCurriculum(t, loaded)
	if c.Len() != len(nodes) || !curriculum.Validate(c).OK() {
		t.Fatalf("round trip lost data: %d nodes, %v", c.Len(), curriculum.Validate(c).Errors())
	}
	if n, _ := c.Node("origins-of-life-and-design"); n.Worldview.Lens(curriculum.LensIntelligentDesign) == nil {
		t.Fatal("nested worldview lenses should survive the round trip")
	}

	// Graph edges are queryable as relations.
	res, err := client.Query(ctx, `SELECT VALUE ->unlocks->node.slug FROM type::thing('node', $id);`, map[string]string{"id": "first-cities-and-the-cubit"})
	if err != nil || len(res) == 0 || !strings.Contains(string(res[0]), "geometry-of-the-field") {
		t.Fatalf("graph traversal: %v %s", err, res)
	}

	// Accounts and progress, including ownership.
	if err := s.UpsertUser(ctx, store.User{Sub: "auth0|p1", Email: "p@x.test", Roles: []string{"parent"}}); err != nil {
		t.Fatal(err)
	}
	st, err := s.AddStudent(ctx, "auth0|p1", "Ada", "3")
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := s.Students(ctx, "auth0|p1"); len(list) != 1 || list[0].Name != "Ada" {
		t.Fatalf("students: %+v", list)
	}
	if err := s.SetProgress(ctx, "auth0|p1", st.ID, "geometry-of-the-field", "completed", "rope worked"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProgress(ctx, "auth0|someone-else", st.ID, "geometry-of-the-field", "planned", ""); err != store.ErrNotFound {
		t.Fatalf("other guardians must get ErrNotFound, got %v", err)
	}
	// Progress must survive a curriculum reseed.
	if err := s.ReplaceNodes(ctx, nodes); err != nil {
		t.Fatal(err)
	}
	pr, err := s.Progress(ctx, "auth0|p1", st.ID)
	if err != nil || pr["geometry-of-the-field"].Status != "completed" || pr["geometry-of-the-field"].Note != "rope worked" {
		t.Fatalf("progress after reseed: %v %+v", err, pr)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
