// Package store defines persistence interfaces. Implementations: Memory (dev,
// tests, no-DB mode) and surreal.Store (SurrealDB 2.x).
package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/NandMade/logos-graph/internal/curriculum"
)

// ErrNotFound is returned when a record does not exist or the caller is not
// allowed to see it (we deliberately don't distinguish the two).
var ErrNotFound = errors.New("not found")

// Progress statuses.
const (
	StatusPlanned    = "planned"
	StatusInProgress = "in_progress"
	StatusCompleted  = "completed"
)

// ValidStatus reports whether s is a known progress status.
func ValidStatus(s string) bool {
	return s == StatusPlanned || s == StatusInProgress || s == StatusCompleted
}

// User is the slice of an Auth0 identity we persist.
type User struct {
	Sub   string
	Email string
	Name  string
	Roles []string
}

// Student is a learner managed by one or more guardians.
type Student struct {
	ID    string
	Name  string
	Grade string
}

// Progress is one student's status on one node.
type Progress struct {
	NodeID    string
	Status    string
	Note      string
	UpdatedAt time.Time
}

// CurriculumStore persists the curriculum graph.
type CurriculumStore interface {
	LoadNodes(ctx context.Context) ([]*curriculum.Node, error)
	ReplaceNodes(ctx context.Context, nodes []*curriculum.Node) error
}

// ProgressStore persists accounts and progress. Every method that touches a
// student takes the guardian's sub and must return ErrNotFound if that
// guardian does not own the student.
type ProgressStore interface {
	UpsertUser(ctx context.Context, u User) error
	Students(ctx context.Context, guardianSub string) ([]Student, error)
	AddStudent(ctx context.Context, guardianSub, name, grade string) (Student, error)
	Progress(ctx context.Context, guardianSub, studentID string) (map[string]Progress, error)
	SetProgress(ctx context.Context, guardianSub, studentID, nodeID, status, note string) error
}

// NewID returns a random 16-hex-char identifier for new records.
func NewID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
