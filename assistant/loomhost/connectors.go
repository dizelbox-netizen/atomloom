package main

import (
	"crypto/sha256"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	maxConnectorPins        = 32
	maxConnectorEntries     = 128
	maxConnectorSourceBytes = 16 << 20
	connectorTTL            = 30 * time.Minute
)

var connectorName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

// Configuration is opaque to this process. The owner of the configuration
// validates its contents and sends only its identity and revision.
type connectorConfig struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
}

type connectorPin struct {
	Name   string          `json:"name"`
	Hash   string          `json:"hash"`
	Config connectorConfig `json:"config"`
}

func (c connectorConfig) valid() bool {
	return planPin.MatchString(c.ID) && planPin.MatchString(c.Revision)
}

func connectorShape(raw any) bool {
	obj, ok := raw.(al.Inputs)
	return ok && len(obj) == 2 && obj["id"] != nil && obj["revision"] != nil
}

// Check exact names on the decoded JSON, in addition to the typed values.
// This rejects case aliases, nulls and extra data such as credentials.
func (q *request) checkConnectorFields(fields al.Inputs) error {
	config, hasConfig := fields["config"]
	raw, hasPins := fields["connectors"]
	if q.Action == "connector_put" {
		if len(fields) != 6 || fields["document"] == nil || hasPins || !connectorShape(config) || q.Config == nil || !q.Config.valid() {
			return al.Reject(al.Invalid)
		}
		return nil
	}
	if hasConfig {
		return al.Reject(al.Invalid)
	}
	if q.Action == "connector_check" {
		if !hasPins || len(fields) != 4 {
			return al.Reject(al.Invalid)
		}
	} else if !hasPins {
		return nil
	} else if q.Action != "validate" && q.Action != "run" && q.Action != "simulate" {
		return al.Reject(al.Invalid)
	}
	pins, ok := raw.([]any)
	if !ok || len(pins) == 0 || len(pins) != len(q.Connectors) {
		return al.Reject(al.Invalid)
	}
	if len(pins) > maxConnectorPins {
		return al.Reject(al.Limit)
	}
	for i, raw := range pins {
		m, ok := raw.(al.Inputs)
		pin := q.Connectors[i]
		if !ok || len(m) != 3 || m["name"] == nil || m["hash"] == nil || !connectorShape(m["config"]) ||
			!connectorName.MatchString(pin.Name) || !planPin.MatchString(pin.Hash) || !pin.Config.valid() {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}

func (q *request) reportConnectors(result al.Inputs, reused bool) {
	if len(q.Connectors) > 0 {
		result["connectors"] = q.Connectors
		result["connector_plan_reused"] = reused
	}
}

type cachedConnector struct {
	plan    *al.Plan
	source  [sha256.Size]byte
	size    int
	expires time.Time
	access  uint64
}

// Both stores are guarded by connectorCache.mu. Account for untrusted source
// bytes as well as entry count. An entry only retains a compiled immutable
// plan and its source digest, never the input, answers, checkpoint or result.
type planLRU[K comparable] struct {
	entries                            map[K]*cachedConnector
	sourceBytes, countLimit, byteLimit int
	sequence                           uint64
}

func (l *planLRU[K]) remove(key K) {
	l.sourceBytes -= l.entries[key].size
	delete(l.entries, key)
}

func (l *planLRU[K]) touch(v *cachedConnector) {
	l.sequence++
	v.access = l.sequence
}

func (l *planLRU[K]) lookup(key K, now time.Time) *cachedConnector {
	v := l.entries[key]
	if v != nil && !now.Before(v.expires) {
		l.remove(key)
		return nil
	}
	return v
}

func (l *planLRU[K]) store(key K, v *cachedConnector, now time.Time) {
	if v.size > l.byteLimit || !now.Before(v.expires) {
		return
	}
	for k, item := range l.entries {
		if k == key || !now.Before(item.expires) {
			l.remove(k)
		}
	}
	for len(l.entries) >= l.countLimit || l.sourceBytes+v.size > l.byteLimit {
		var oldest K
		for k, item := range l.entries {
			if l.entries[oldest] == nil || item.access < l.entries[oldest].access {
				oldest = k
			}
		}
		l.remove(oldest)
	}
	l.touch(v)
	l.sourceBytes += v.size
	l.entries[key] = v
}

type parentKey struct{ document, dependencies [sha256.Size]byte }

func keyFor(q request) parentKey {
	pins := make([]string, len(q.Connectors))
	for i, pin := range q.Connectors {
		pins[i] = pin.Name + ":" + pin.Hash + ":" + pin.Config.ID + ":" + pin.Config.Revision
	}
	slices.Sort(pins)
	return parentKey{sha256.Sum256(q.Document), sha256.Sum256([]byte(strings.Join(slices.Compact(pins), ",")))}
}

type connectorCache struct {
	compiler al.Compiler
	now      func() time.Time
	mu       sync.Mutex
	byPin    planLRU[connectorPin]
	parents  planLRU[parentKey]
}

func newConnectorCache(public al.Snapshot) *connectorCache {
	return &connectorCache{compiler: al.Compiler{Atoms: public}, now: time.Now,
		byPin:   planLRU[connectorPin]{entries: make(map[connectorPin]*cachedConnector), countLimit: maxConnectorEntries, byteLimit: maxConnectorSourceBytes},
		parents: planLRU[parentKey]{entries: make(map[parentKey]*cachedConnector), countLimit: 32, byteLimit: 8 << 20}}
}

func (c *connectorCache) put(q request) (al.Inputs, error) {
	if q.Config == nil || !q.Config.valid() || !planPin.MatchString(q.ExpectPlan) {
		return nil, al.Reject(al.Invalid)
	}
	// No host APIs, capabilities or nested formulas are registered here.
	// Compile outside the cache lock, including every unselected case.
	p, err := c.compiler.CompileJSON(q.Document)
	if err != nil {
		return nil, err
	}
	if p.Hash() != q.ExpectPlan {
		return nil, &al.Error{Code: "version_drift", Stage: "compile", Node: "expect_plan", Message: "compiled connector does not match expected hash"}
	}
	pin := connectorPin{Name: p.Name(), Hash: p.Hash(), Config: *q.Config}
	entry := &cachedConnector{plan: p, source: sha256.Sum256(q.Document), size: len(q.Document)}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	entry.expires = now.Add(connectorTTL)
	c.byPin.store(pin, entry, now)
	return al.Inputs{"name": pin.Name, "hash": pin.Hash, "config": pin.Config, "cached": true}, nil
}

type connectorLease struct {
	pins    []*cachedConnector
	key     parentKey
	plan    *al.Plan
	expires time.Time
}

// Acquire the complete set at one instant. A miss does not refresh any
// other pin. Always check every dependency before looking up a parent.
func (c *connectorCache) acquire(q request) (*connectorLease, error) {
	if len(q.Connectors) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(q.Connectors) > maxConnectorPins {
		return nil, al.Reject(al.Limit)
	}
	held := &connectorLease{pins: make([]*cachedConnector, len(q.Connectors))}
	if q.Action != "connector_check" {
		held.key = keyFor(q)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for i, pin := range q.Connectors {
		v := c.byPin.lookup(pin, now)
		if v == nil {
			return nil, &al.Error{Code: "connector_missing", Stage: "connectors", Node: pin.Name, Message: "pinned connector is absent or expired"}
		}
		held.pins[i] = v
		if i == 0 || v.expires.Before(held.expires) {
			held.expires = v.expires
		}
	}
	for _, v := range held.pins {
		c.byPin.touch(v)
		if v.source == held.key.document {
			held.plan = v.plan
		}
	}
	if q.Action != "connector_check" && held.plan == nil {
		if v := c.parents.lookup(held.key, now); v != nil {
			c.parents.touch(v)
			held.plan = v.plan
		}
	}
	return held, nil
}

// The parent may rename steps and remap ports. Cache its own flat plan,
// only after successful validation or execution, only if every target
// (including unselected branches) belongs to the public pure catalog.
func (c *connectorCache) remember(held *connectorLease, p *al.Plan, view al.Preview, size int) {
	if held == nil || held.plan != nil {
		return
	}
	for _, n := range view.Nodes {
		if n.Atom.Effect != al.Pure || len(n.Plans) != 0 || len(n.Targets) == 0 {
			return
		}
		for _, spec := range n.Targets {
			if spec.Effect != al.Pure || len(spec.Capabilities) > 0 {
				return
			}
			if _, ok := c.compiler.Atoms.Lookup(spec.Key()); !ok {
				return
			}
		}
	}
	v := &cachedConnector{plan: p, source: held.key.document, size: size, expires: held.expires}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.parents.store(held.key, v, c.now())
}
