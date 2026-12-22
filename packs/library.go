// Package packs manages local, versioned bundles of reusable pure formulas.
package packs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxOperations = 20000

type Entry struct {
	Key  string `json:"key"`
	Pack string `json:"pack"`
	Hash string `json:"hash"`
}

type snapshot struct {
	formulas map[string]al.Formula
	plans    map[string]*al.Plan
	entries  map[string]Entry
	digests  map[string]string
}

type Library struct {
	mu      sync.RWMutex
	atoms   al.Snapshot
	current snapshot
}

func New(atoms al.Snapshot) *Library {
	return &Library{atoms: atoms, current: snapshot{map[string]al.Formula{}, map[string]*al.Plan{}, map[string]Entry{}, map[string]string{}}}
}

// Install accepts a trusted local document {"schema":1,"id":"namespace@1.0.0",
// "operations":{...}}. It is atomic: unresolved dependencies, collisions and
// denied capabilities leave the previous catalog unchanged. Install dependencies
// first. Existing plans are immutable and continue to run during installation.
func (l *Library) Install(raw []byte) error { return l.install(raw, "") }

// InstallPinned requires the complete lowercase hexadecimal SHA-256 of the
// exact manifest bytes, not its decoded formula or canonical representation.
func (l *Library) InstallPinned(raw []byte, pin string) error {
	if !validManifestPin(pin) {
		return al.Reject(al.Invalid)
	}
	return l.install(raw, pin)
}

func validManifestPin(pin string) bool {
	if len(pin) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(pin)
	return err == nil && strings.ToLower(pin) == pin
}

func decodeManifest(raw []byte) (string, map[string]al.Formula, error) {
	value, err := al.Decode(raw)
	if err != nil {
		return "", nil, err
	}
	doc, ok := value.(al.Inputs)
	if !ok || len(doc) != 3 || doc["schema"] != int64(1) {
		return "", nil, al.Reject(al.Invalid)
	}
	pack, _ := doc["id"].(string)
	op, ok := doc["operations"].(al.Inputs)
	if !ok || len(op) == 0 || len(op) > 256 || !al.ValidOperationKey(pack) {
		return "", nil, al.Reject(al.Invalid)
	}
	namespace, _, _ := strings.Cut(pack, "@")
	prefix := namespace + "."
	pending := map[string]al.Formula{}
	keys := slices.Sorted(maps.Keys(op))
	for _, k := range keys {
		if !al.ValidOperationKey(k) || !strings.HasPrefix(k, prefix) {
			return "", nil, fmt.Errorf("operation %q outside namespace: %w", k, al.Reject(al.Invalid))
		}
		raw, e := json.Marshal(op[k])
		if e != nil {
			return "", nil, al.Reject(al.Invalid)
		}
		f, e := al.Parse(raw)
		if e != nil {
			return "", nil, fmt.Errorf("operation %q: %w", k, e)
		}
		pending[k] = f
	}
	return pack, pending, nil
}

func (l *Library) install(raw []byte, pin string) error {
	if len(raw) > 1<<20 {
		return al.Reject(al.Limit)
	}
	raw = bytes.Clone(raw)
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	if pin != "" && digest != pin {
		return al.Reject(al.Conflict)
	}
	pack, pending, err := decodeManifest(raw)
	if err != nil {
		return err
	}
	keys := slices.Sorted(maps.Keys(pending))
	l.mu.Lock()
	defer l.mu.Unlock()
	old := l.current
	if len(old.plans)+len(pending) > MaxOperations {
		return al.Reject(al.Limit)
	}
	for _, e := range old.entries {
		if e.Pack == pack {
			return al.Reject(al.Conflict)
		}
	}
	next := snapshot{maps.Clone(old.formulas), maps.Clone(old.plans), maps.Clone(old.entries), maps.Clone(old.digests)}
	for _, k := range keys {
		_, exists := next.formulas[k]
		_, native := l.atoms.Lookup(k)
		if exists || native {
			return fmt.Errorf("operation %q: %w", k, al.Reject(al.Conflict))
		}
		next.formulas[k] = pending[k]
	}
	c := al.Compiler{Atoms: l.atoms, Formulas: next.formulas}
	for _, k := range keys {
		f := pending[k]
		if gaps := c.Gaps(f, nil); len(gaps) != 0 {
			return fmt.Errorf("operation %q requires %q: %w", k, gaps[0].Operation, al.Reject(gaps[0].Reason))
		}
		p, e := c.Compile(f)
		if e != nil {
			return fmt.Errorf("operation %q: %w", k, e)
		}
		next.plans[k] = p
		next.entries[k] = Entry{k, pack, p.Hash()}
	}
	next.digests[pack] = digest
	l.current = next
	return nil
}

// Lookup returns the immutable compiled plan for one exact operation key.
func (l *Library) Lookup(key string) (*al.Plan, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	p, ok := l.current.plans[key]
	return p, ok
}

// Catalog returns sorted metadata without retaining or exposing formula bodies.
func (l *Library) Catalog() []Entry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]Entry, 0, len(l.current.entries))
	for _, k := range slices.Sorted(maps.Keys(l.current.entries)) {
		out = append(out, l.current.entries[k])
	}
	return out
}

// Compiler returns an independent compiler snapshot for embedding these packs
// into new work. Its formula map does not share mutable Args with the library.
func (l *Library) Compiler() al.Compiler {
	l.mu.RLock()
	defer l.mu.RUnlock()
	f := make(map[string]al.Formula, len(l.current.plans))
	for k, p := range l.current.plans {
		// Canonical was previously compiled; parse yields an independent deep copy.
		v, err := al.Parse(p.Canonical())
		if err != nil {
			panic("compiled plan failed canonical parse")
		}
		f[k] = v
	}
	return al.Compiler{Atoms: l.atoms, Formulas: f}
}
