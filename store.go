package atomloom

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sync"
)

func digest(v any) string {
	b, e := json.Marshal(v)
	if e != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

type State struct {
	Format   int
	Revision uint64
	Intents  map[string]Intent
	Grants   map[string]Grant
	Spent    map[string]int64
	Data     map[string]json.RawMessage
}

func newState() State {
	return State{1, 0, map[string]Intent{}, map[string]Grant{}, map[string]int64{}, map[string]json.RawMessage{}}
}

// Store transactions commit all changes or none. Callbacks must not reenter the store.
type Store interface {
	Update(func(*State) error) error
	View(func(State) error) error
}

type Memory struct {
	mu   sync.Mutex
	data []byte
}

func (m *Memory) transaction(write bool, fn func(*State) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := newState()
	if len(m.data) > 0 {
		if json.Unmarshal(m.data, &s) != nil {
			return Reject(Conflict)
		}
	}
	if e := fn(&s); e != nil {
		return e
	}
	if write {
		s.Revision++
		b, e := json.Marshal(s)
		if e != nil {
			return Reject(Invalid)
		}
		m.data = b
	}
	return nil
}

func (m *Memory) Update(fn func(*State) error) error { return m.transaction(true, fn) }
func (m *Memory) View(fn func(State) error) error {
	return m.transaction(false, func(s *State) error { return fn(*s) })
}
