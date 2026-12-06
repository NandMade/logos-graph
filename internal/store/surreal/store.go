package surreal

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/NandMade/logos-graph/internal/curriculum"
	"github.com/NandMade/logos-graph/internal/store"
)

// Store implements store.CurriculumStore and store.ProgressStore.
type Store struct{ c *Client }

var (
	_ store.CurriculumStore = (*Store)(nil)
	_ store.ProgressStore   = (*Store)(nil)
)

// New wraps a Client.
func New(c *Client) *Store { return &Store{c: c} }

// edgeTables maps validated edge kinds to relation tables. Table names are
// never taken from input directly.
var edgeTables = map[string]string{
	curriculum.EdgeRequires:      "requires",
	curriculum.EdgeUnlocks:       "unlocks",
	curriculum.EdgeContributesTo: "contributes_to",
	curriculum.EdgeSeeAlso:       "see_also",
}

// LoadNodes reads all curriculum documents.
func (s *Store) LoadNodes(ctx context.Context) ([]*curriculum.Node, error) {
	res, err := s.c.Query(ctx, `SELECT * OMIT id, updated_at FROM node ORDER BY sequence;`, nil)
	if err != nil {
		return nil, err
	}
	var nodes []*curriculum.Node
	if err := json.Unmarshal(res[0], &nodes); err != nil {
		return nil, fmt.Errorf("decode nodes: %w", err)
	}
	return nodes, nil
}

// ReplaceNodes swaps the whole curriculum: documents plus graph edges.
// Progress records reference nodes by link and slug, so they survive.
func (s *Store) ReplaceNodes(ctx context.Context, nodes []*curriculum.Node) error {
	if _, err := s.c.Query(ctx, `
BEGIN TRANSACTION;
DELETE requires; DELETE unlocks; DELETE contributes_to; DELETE see_also;
DELETE node;
COMMIT TRANSACTION;`, nil); err != nil {
		return fmt.Errorf("clear curriculum: %w", err)
	}
	for _, n := range nodes {
		if err := s.c.CreateRecord(ctx, "node", n.ID, n); err != nil {
			return fmt.Errorf("create node %s: %w", n.ID, err)
		}
	}
	// Relate in batches; every value travels as a bound variable.
	const batch = 25
	var sb strings.Builder
	vars := map[string]string{}
	i := 0
	flush := func() error {
		if i == 0 {
			return nil
		}
		_, err := s.c.Query(ctx, sb.String(), vars)
		sb.Reset()
		vars = map[string]string{}
		i = 0
		return err
	}
	for _, n := range nodes {
		for _, e := range n.Edges {
			table, ok := edgeTables[e.Kind]
			if !ok {
				return fmt.Errorf("node %s: unknown edge kind %q", n.ID, e.Kind)
			}
			k := strconv.Itoa(i)
			vars["f"+k], vars["t"+k], vars["w"+k] = n.ID, e.To, e.Why
			fmt.Fprintf(&sb, "LET $a%[1]s = type::thing('node', $f%[1]s); LET $b%[1]s = type::thing('node', $t%[1]s); RELATE $a%[1]s->%[2]s->$b%[1]s SET why = $w%[1]s;\n", k, table)
			i++
			if i == batch {
				if err := flush(); err != nil {
					return fmt.Errorf("relate edges: %w", err)
				}
			}
		}
	}
	if err := flush(); err != nil {
		return fmt.Errorf("relate edges: %w", err)
	}
	return nil
}

// UpsertUser records a login.
func (s *Store) UpsertUser(ctx context.Context, u store.User) error {
	_, err := s.c.Query(ctx, `
UPSERT type::thing('user', $sub) SET
    sub   = $sub,
    email = IF $email = "" THEN NONE ELSE $email END,
    name  = IF $name = "" THEN NONE ELSE $name END,
    roles = IF $roles = "" THEN [] ELSE string::split($roles, ",") END
RETURN NONE;`, map[string]string{
		"sub": u.Sub, "email": u.Email, "name": u.Name, "roles": strings.Join(u.Roles, ","),
	})
	return err
}

// Students lists a guardian's students.
func (s *Store) Students(ctx context.Context, guardian string) ([]store.Student, error) {
	res, err := s.c.Query(ctx, `
SELECT record::id(id) AS id, name, grade, created_at FROM student
WHERE guardians CONTAINS type::thing('user', $sub)
ORDER BY created_at;`, map[string]string{"sub": guardian})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Grade string `json:"grade"`
	}
	if err := json.Unmarshal(res[0], &rows); err != nil {
		return nil, err
	}
	out := make([]store.Student, len(rows))
	for i, r := range rows {
		out[i] = store.Student{ID: r.ID, Name: r.Name, Grade: r.Grade}
	}
	return out, nil
}

// AddStudent creates a student owned by guardian.
func (s *Store) AddStudent(ctx context.Context, guardian, name, grade string) (store.Student, error) {
	st := store.Student{ID: store.NewID(), Name: strings.TrimSpace(name), Grade: grade}
	_, err := s.c.Query(ctx, `
CREATE type::thing('student', $id) SET
    guardians = [type::thing('user', $sub)],
    name = $name,
    grade = $grade
RETURN NONE;`, map[string]string{"id": st.ID, "sub": guardian, "name": st.Name, "grade": grade})
	if err != nil {
		return store.Student{}, err
	}
	return st, nil
}

func (s *Store) owns(ctx context.Context, guardian, studentID string) error {
	res, err := s.c.Query(ctx, `
SELECT VALUE true FROM type::thing('student', $student)
WHERE guardians CONTAINS type::thing('user', $sub);`, map[string]string{"student": studentID, "sub": guardian})
	if err != nil {
		return err
	}
	var ok []bool
	if err := json.Unmarshal(res[0], &ok); err != nil {
		return err
	}
	if len(ok) == 0 {
		return store.ErrNotFound
	}
	return nil
}

// Progress returns a student's progress keyed by node slug.
func (s *Store) Progress(ctx context.Context, guardian, studentID string) (map[string]store.Progress, error) {
	if err := s.owns(ctx, guardian, studentID); err != nil {
		return nil, err
	}
	res, err := s.c.Query(ctx, `
SELECT node_slug, status, note, updated_at FROM progress
WHERE student = type::thing('student', $student);`, map[string]string{"student": studentID})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Node    string `json:"node_slug"`
		Status  string `json:"status"`
		Note    string `json:"note"`
		Updated string `json:"updated_at"`
	}
	if err := json.Unmarshal(res[0], &rows); err != nil {
		return nil, err
	}
	out := make(map[string]store.Progress, len(rows))
	for _, r := range rows {
		t, _ := time.Parse(time.RFC3339Nano, r.Updated)
		out[r.Node] = store.Progress{NodeID: r.Node, Status: r.Status, Note: r.Note, UpdatedAt: t}
	}
	return out, nil
}

// SetProgress upserts one status.
func (s *Store) SetProgress(ctx context.Context, guardian, studentID, nodeID, status, note string) error {
	if !store.ValidStatus(status) {
		return fmt.Errorf("invalid status %q", status)
	}
	if err := s.owns(ctx, guardian, studentID); err != nil {
		return err
	}
	_, err := s.c.Query(ctx, `
UPSERT type::thing('progress', [$student, $node]) SET
    student   = type::thing('student', $student),
    node      = type::thing('node', $node),
    node_slug = $node,
    status    = $status,
    note      = IF $note = "" THEN NONE ELSE $note END
RETURN NONE;`, map[string]string{"student": studentID, "node": nodeID, "status": status, "note": note})
	return err
}
