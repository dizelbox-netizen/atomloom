// Package atomloom compiles typed, declarative formulas against trusted Go atoms.
package atomloom

import (
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
)

type Kind string

const (
	Bool    Kind = "bool"
	String  Kind = "string"
	Int     Kind = "int64"
	Object  Kind = "object"
	Array   Kind = "array"
	Records Kind = "records"
	Money   Kind = "money"
	Null    Kind = "null"
)

type Effect string

const (
	Pure     Effect = "pure"
	Read     Effect = "read"
	Write    Effect = "write"
	External Effect = "external"
)

type Code string

const (
	Invalid     Code = "invalid_input"
	Version     Code = "invalid_version"
	Denied      Code = "policy_denied"
	Limit       Code = "limit"
	Canceled    Code = "canceled"
	Unavailable Code = "source_unavailable"
	Unknown     Code = "unknown_outcome"
	Temporary   Code = "temporary"
	Pending     Code = "owner_required"
	Conflict    Code = "conflict"
	Failed      Code = "failed"
)

type Error struct {
	Code    Code   `json:"code"`
	Stage   string `json:"stage"`
	Node    string `json:"node,omitempty"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	return string(e.Code) + " at " + e.Stage + " " + e.Node + ": " + e.Message
}

func (e *Error) Is(target error) bool           { t, ok := target.(*Error); return ok && t.Code == e.Code }
func fault(c Code, stage, node, m string) error { return &Error{c, stage, node, m} }
func Is(err error, c Code) bool                 { return errors.Is(err, &Error{Code: c}) }
func CodeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		if e == nil {
			return Failed
		}
		switch e.Code {
		case Invalid, Version, Denied, Limit, Canceled, Unavailable, Unknown, Temporary, Pending, Conflict, Failed:
			return e.Code
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return Canceled
	}
	return Failed
}

func Reject(code Code) error { return fault(code, "atom", "", "operation rejected") }

type Inputs = map[string]any
type Ports = map[string]Kind
type Spec struct {
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	Inputs       Ports    `json:"inputs"`
	Output       Kind     `json:"output"`
	Effect       Effect   `json:"effect"`
	Capabilities []string `json:"capabilities,omitempty"`
}

func (s Spec) Key() string { return s.Name + "@" + s.Version }
func (s Spec) clone() Spec {
	s.Inputs = maps.Clone(s.Inputs)
	s.Capabilities = slices.Clone(s.Capabilities)
	return s
}

type Atom interface {
	Spec() Spec
	Run(context.Context, Inputs) (any, error)
}

type Func struct {
	Descriptor Spec
	Apply      func(context.Context, Inputs) (any, error)
}

func (f Func) Spec() Spec                                   { return f.Descriptor.clone() }
func (f Func) Run(c context.Context, i Inputs) (any, error) { return f.Apply(c, i) }

type binding struct {
	spec Spec
	atom Atom
}

type Registry struct {
	mu    sync.RWMutex
	items map[string]binding
}

type Snapshot struct{ items map[string]binding }

var idRE = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
var verRE = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

func validName(n string) bool {
	if len(n) > 128 {
		return false
	}
	for _, s := range strings.Split(n, ".") {
		if !idRE.MatchString(s) {
			return false
		}
	}
	return true
}

// ValidOperationKey reports whether key is an exact, addressable operation version.
func ValidOperationKey(key string) bool {
	n, version, ok := strings.Cut(key, "@")
	return ok && validName(n) && verRE.MatchString(version)
}

func validKind(k Kind) bool {
	switch k {
	case Bool, String, Int, Object, Array, Records, Money, Null:
		return true
	}
	return false
}

// ValidPorts reports whether the names and kinds form a valid AtomLoom signature.
// Use an empty map rather than nil for a declared empty signature.
func ValidPorts(p Ports) bool { return validPorts(p) }

func validPorts(p Ports) bool {
	if p == nil || len(p) > 128 {
		return false
	}
	for n, k := range p {
		if !idRE.MatchString(n) || !validKind(k) {
			return false
		}
	}
	return true
}

func (r *Registry) Register(a Atom) error {
	if a == nil {
		return Reject(Invalid)
	}
	s := a.Spec().clone()
	if !verRE.MatchString(s.Version) {
		return fault(Version, "register", "", "expected exact version")
	}
	if !validName(s.Name) || !validPorts(s.Inputs) || !validKind(s.Output) {
		return fault(Invalid, "register", "", "invalid atom signature")
	}
	switch s.Effect {
	case Pure:
		if len(s.Capabilities) > 0 {
			return Reject(Denied)
		}
	case Read, Write, External:
		if len(s.Capabilities) == 0 {
			return Reject(Denied)
		}
	default:
		return Reject(Denied)
	}
	for _, c := range s.Capabilities {
		if !validName(c) {
			return Reject(Invalid)
		}
	}
	slices.Sort(s.Capabilities)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.items == nil {
		r.items = map[string]binding{}
	}
	if _, ok := r.items[s.Key()]; ok {
		return fault(Conflict, "register", s.Key(), "duplicate implementation")
	}
	r.items[s.Key()] = binding{s, a}
	return nil
}

// Fork copies the current bindings into an independent registry. Operations
// registered on either registry afterwards are private to that registry.
// Existing implementations are shared, with the same concurrency contract
// as a Snapshot. A fork never clones an implementation's internal state.
func (r *Registry) Fork() *Registry {
	return &Registry{items: r.Snapshot().items}
}

func (r *Registry) Snapshot() Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return Snapshot{maps.Clone(r.items)}
}

func (s Snapshot) Lookup(key string) (Spec, bool) { b, ok := s.items[key]; return b.spec.clone(), ok }
func (s Snapshot) Catalog() []Spec {
	out := []Spec{}
	for _, k := range slices.Sorted(maps.Keys(s.items)) {
		v, _ := s.Lookup(k)
		out = append(out, v)
	}
	return out
}
