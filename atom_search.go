package atomloom

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// AtomQuery filters native operations without compiling or executing a formula.
// Inputs are a required subset of named ports. After is an exclusive,
// lexicographic operation key within the same snapshot and filters.
type AtomQuery struct {
	Text     string
	Inputs   Ports
	Output   Kind
	PureOnly bool
	After    string
	Limit    int
}

type AtomPage struct {
	Atoms []Spec `json:"atoms"`
	Total int    `json:"total"`
	Next  string `json:"next,omitempty"`
}

// Search returns bounded, independently owned native atom descriptors. It
// doesn't discover or download packs, or infer that matching types imply
// matching behavior.
func (s Snapshot) Search(q AtomQuery) (AtomPage, error) {
	if len(q.Text) > 128 || !utf8.ValidString(q.Text) || strings.IndexFunc(q.Text, unicode.IsControl) >= 0 ||
		len(q.Inputs) > 16 || (q.Inputs != nil && !validPorts(q.Inputs)) || (q.Output != "" && !validKind(q.Output)) ||
		(q.After != "" && !ValidOperationKey(q.After)) || q.Limit < 0 || q.Limit > 128 {
		return AtomPage{}, Reject(Invalid)
	}
	if q.Limit == 0 {
		q.Limit = 32
	}
	search := strings.ToLower(strings.TrimSpace(q.Text))
	keys := make([]string, 0, min(len(s.items), q.Limit))
	total := 0
	for key, atom := range s.items {
		sp := atom.spec
		if (q.PureOnly && (sp.Effect != Pure || len(sp.Capabilities) != 0)) ||
			(q.Output != "" && sp.Output != q.Output) ||
			(search != "" && !strings.Contains(strings.ToLower(key), search)) {
			continue
		}
		matches := true
		for name, kind := range q.Inputs {
			if sp.Inputs[name] != kind {
				matches = false
				break
			}
		}
		if matches {
			total++
			if key > q.After {
				keys = append(keys, key)
			}
		}
	}
	slices.Sort(keys)
	more := len(keys) > q.Limit
	if more {
		keys = keys[:q.Limit]
	}
	out := AtomPage{Atoms: make([]Spec, 0, len(keys)), Total: total}
	for _, key := range keys {
		out.Atoms = append(out.Atoms, s.items[key].spec.clone())
	}
	if more {
		out.Next = keys[len(keys)-1]
	}
	return out, nil
}
