package store

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/NandMade/logos-graph/internal/curriculum"
)

// Memory is an in-process store. It backs `STORE=memory` (no database needed)
// and the test suite. Data is lost on restart.
type Memory struct {
	mu       sync.RWMutex
	nodes    []*curriculum.Node
	users    map[string]User
	students map[string]memStudent
	progress map[string]map[string]Progress // studentID -> nodeID -> progress
}

type memStudent struct {
	Student
	guardians []string
	created   time.Time
}

// NewMemory returns an empty Memory store.
func NewMemory() *Memory {
	return &Memory{
		users:    map[string]User{},
		students: map[string]memStudent{},
		progress: map[string]map[string]Progress{},
	}
}

func (m *Memory) LoadNodes(context.Context) ([]*curriculum.Node, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]*curriculum.Node(nil), m.nodes...), nil
}

func (m *Memory) ReplaceNodes(_ context.Context, nodes []*curriculum.Node) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nodes = append([]*curriculum.Node(nil), nodes...)
	return nil
}

func (m *Memory) UpsertUser(_ context.Context, u User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.users[u.Sub] = u
	return nil
}

func (m *Memory) Students(_ context.Context, guardian string) ([]Student, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []memStudent
	for _, s := range m.students {
		if owns(s, guardian) {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].created.Before(out[j].created) })
	res := make([]Student, len(out))
	for i, s := range out {
		res[i] = s.Student
	}
	return res, nil
}

func (m *Memory) AddStudent(_ context.Context, guardian, name, grade string) (Student, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := Student{ID: NewID(), Name: strings.TrimSpace(name), Grade: grade}
	m.students[s.ID] = memStudent{Student: s, guardians: []string{guardian}, created: time.Now()}
	return s, nil
}

func (m *Memory) Progress(_ context.Context, guardian, studentID string) (map[string]Progress, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.students[studentID]
	if !ok || !owns(s, guardian) {
		return nil, ErrNotFound
	}
	out := make(map[string]Progress, len(m.progress[studentID]))
	for k, v := range m.progress[studentID] {
		out[k] = v
	}
	return out, nil
}

func (m *Memory) SetProgress(_ context.Context, guardian, studentID, nodeID, status, note string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.students[studentID]
	if !ok || !owns(s, guardian) {
		return ErrNotFound
	}
	if m.progress[studentID] == nil {
		m.progress[studentID] = map[string]Progress{}
	}
	m.progress[studentID][nodeID] = Progress{NodeID: nodeID, Status: status, Note: note, UpdatedAt: time.Now()}
	return nil
}

func owns(s memStudent, guardian string) bool {
	for _, g := range s.guardians {
		if g == guardian {
			return true
		}
	}
	return false
}
