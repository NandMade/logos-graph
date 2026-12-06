package tests

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/NandMade/logos-graph/internal/store"
	"github.com/NandMade/logos-graph/internal/store/surreal"
)

type recorded struct {
	Method, Path, Query, Body string
	Header                    http.Header
}

// fakeSurreal answers like SurrealDB's HTTP API and records every request.
type fakeSurreal struct {
	mu      sync.Mutex
	reqs    []recorded
	respond func(r recorded) (int, string)
}

func (f *fakeSurreal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	rec := recorded{r.Method, r.URL.Path, r.URL.RawQuery, string(b), r.Header.Clone()}
	f.mu.Lock()
	f.reqs = append(f.reqs, rec)
	f.mu.Unlock()
	code, body := 200, `[{"status":"OK","time":"1ms","result":[]}]`
	if f.respond != nil {
		code, body = f.respond(rec)
	}
	w.WriteHeader(code)
	io.WriteString(w, body)
}

func newFakeSurreal(t *testing.T) (*fakeSurreal, *surreal.Store) {
	f := &fakeSurreal{}
	ts := httptest.NewServer(f)
	t.Cleanup(ts.Close)
	c := surreal.NewClient(surreal.Config{URL: ts.URL, Namespace: "logos", Database: "test", User: "root", Pass: "secret"})
	return f, surreal.New(c)
}

func TestSurrealQueryBindsVariablesNotText(t *testing.T) {
	f, s := newFakeSurreal(t)
	f.respond = func(r recorded) (int, string) { return 200, `[{"status":"OK","result":[]}]` }
	evil := `x'); DELETE node; --`
	_, _ = s.Students(context.Background(), evil)

	r := f.reqs[0]
	if r.Path != "/sql" || r.Method != "POST" {
		t.Fatalf("unexpected request %s %s", r.Method, r.Path)
	}
	if strings.Contains(r.Body, evil) || !strings.Contains(r.Body, "$sub") {
		t.Fatal("user input must travel as a bound variable, never in the query text")
	}
	if !strings.Contains(r.Query, "sub=") {
		t.Fatalf("expected sub in URL variables, got %q", r.Query)
	}
	if r.Header.Get("Surreal-NS") != "logos" || r.Header.Get("Surreal-DB") != "test" || !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
		t.Fatalf("missing namespace/database/auth headers: %v", r.Header)
	}
}

func TestSurrealStatementErrorsSurface(t *testing.T) {
	f, s := newFakeSurreal(t)
	f.respond = func(r recorded) (int, string) {
		return 200, `[{"status":"ERR","time":"1ms","result":"Found 'x' for field grade"}]`
	}
	_, err := s.AddStudent(context.Background(), "u", "Ada", "x")
	var qe *surreal.QueryError
	if !errors.As(err, &qe) || !strings.Contains(qe.Message, "grade") {
		t.Fatalf("expected QueryError, got %v", err)
	}
	f.respond = func(r recorded) (int, string) { return 401, `{"information":"no"}` }
	if _, err := s.Students(context.Background(), "u"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("HTTP errors should surface, got %v", err)
	}
}

func TestSurrealProgressChecksOwnership(t *testing.T) {
	f, s := newFakeSurreal(t)
	f.respond = func(r recorded) (int, string) { return 200, `[{"status":"OK","result":[]}]` } // not owned
	if err := s.SetProgress(context.Background(), "u", "stu", "node-a", "completed", ""); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if len(f.reqs) != 1 {
		t.Fatalf("no write may happen after a failed ownership check (%d requests)", len(f.reqs))
	}

	f.reqs = nil
	f.respond = func(r recorded) (int, string) {
		if strings.Contains(r.Body, "SELECT VALUE true") {
			return 200, `[{"status":"OK","result":[true]}]`
		}
		return 200, `[{"status":"OK","result":[]}]`
	}
	if err := s.SetProgress(context.Background(), "u", "stu", "node-a", "completed", "nice"); err != nil {
		t.Fatal(err)
	}
	if len(f.reqs) != 2 || !strings.Contains(f.reqs[1].Body, "UPSERT type::thing('progress', [$student, $node])") {
		t.Fatalf("expected ownership check then upsert, got %+v", f.reqs)
	}
	if err := s.SetProgress(context.Background(), "u", "stu", "node-a", "bogus", ""); err == nil {
		t.Fatal("invalid status must be rejected before hitting the DB")
	}
}

func TestSurrealReplaceNodesWritesDocumentsAndEdges(t *testing.T) {
	f, s := newFakeSurreal(t)
	nodes := sampleNodes(t)
	if err := s.ReplaceNodes(context.Background(), nodes); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.reqs[0].Body, "DELETE node") {
		t.Fatal("first request should clear the old curriculum")
	}
	var creates, relates int
	for _, r := range f.reqs[1:] {
		switch {
		case strings.HasPrefix(r.Path, "/key/node/"):
			creates++
			var doc map[string]any
			if err := json.Unmarshal([]byte(r.Body), &doc); err != nil || doc["slug"] == nil {
				t.Fatalf("node body should be a JSON document with slug: %v", err)
			}
		case r.Path == "/sql":
			relates += strings.Count(r.Body, "RELATE ")
		}
	}
	edges := 0
	for _, n := range nodes {
		edges += len(n.Edges)
	}
	if creates != len(nodes) || relates != edges {
		t.Fatalf("creates=%d (want %d) relates=%d (want %d)", creates, len(nodes), relates, edges)
	}
}

func TestSurrealLoadNodesDecodesDocuments(t *testing.T) {
	f, s := newFakeSurreal(t)
	f.respond = func(r recorded) (int, string) {
		return 200, `[{"status":"OK","result":[{"slug":"a","title":"A","kind":"unit","grades":["3"],"sequence":300,"domains":["history"],"summary":"s","before":{"summary":"b"},"after":{"summary":"a"},"resources":[],"edges":[{"to":"b","kind":"unlocks"}]}]}]`
	}
	nodes, err := s.LoadNodes(context.Background())
	if err != nil || len(nodes) != 1 || nodes[0].ID != "a" || nodes[0].Edges[0].To != "b" {
		t.Fatalf("decode: %v %+v", err, nodes)
	}
}
