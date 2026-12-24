//go:build darwin || linux || freebsd

package projectdata

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"regexp"
	"sort"
	"strings"
	"sync"
)

var labelPattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9 _.-]{0,63}$")

// Registry holds only explicit owner-bound mounted projects. No filesystem scan,
// path exposure, implicit creation or remote grants. Mounts are not persisted.
type Registry struct {
	mu      sync.RWMutex
	entries map[string]registration
}
type registration struct {
	owner, label string
	p            *Project
}

func (r *Registry) Register(owner, label string, p *Project) error {
	if owner == "" || len(owner) > 128 || !labelPattern.MatchString(label) || p == nil {
		return al.Reject(al.Denied)
	}
	if e := p.checkBound(); e != nil {
		return e
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entries == nil {
		r.entries = map[string]registration{}
	}
	if _, ok := r.entries[p.id]; ok {
		return al.Reject(al.Conflict)
	}
	if len(r.entries) >= 128 {
		return al.Reject(al.Limit)
	}
	r.entries[p.id] = registration{owner, label, p}
	return nil
}
func (r *Registry) Inspect(ctx context.Context, owner, id string) (al.Inputs, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	r.mu.RLock()
	x, ok := r.entries[id]
	r.mu.RUnlock()
	if !ok || owner == "" || x.owner != owner {
		return nil, al.Reject(al.Denied)
	}
	if e := x.p.check(); e != nil {
		return nil, e
	}
	var out al.Inputs
	e := x.p.view(func(s al.State) error {
		count, total, updated, receipts := int64(0), int64(0), int64(0), int64(0)
		for k := range s.Data {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if strings.HasPrefix(k, objectPrefix) {
				n := strings.TrimPrefix(k, objectPrefix)
				o, _, e := decodeEntry(s, n)
				if e != nil {
					return e
				}
				count++
				total += o.Meta.Bytes
				if o.Meta.Updated > updated {
					updated = o.Meta.Updated
				}
			}
			if strings.HasPrefix(k, receiptPrefix) {
				receipts++
			}
		}
		pending, unknown, confirmed := int64(0), int64(0), int64(0)
		for _, i := range s.Intents {
			switch i.Status {
			case "intent", "accepted":
				pending++
			case "unknown":
				unknown++
			case "confirmed":
				confirmed++
			default:
				return al.Reject(al.Conflict)
			}
		}
		if len(s.Intents) > MaxIntents {
			return al.Reject(al.Conflict)
		}
		if s.Revision > uint64(1<<63-1) {
			return al.Reject(al.Limit)
		}
		out = al.Inputs{"project_id": id, "label": x.label, "objects": count, "bytes": total, "max_objects": int64(MaxObjects), "max_content_bytes": int64(MaxContent), "provider_receipts": receipts, "max_provider_receipts": int64(MaxReceipts), "store_revision": int64(s.Revision), "intents": int64(len(s.Intents)), "max_intents": int64(MaxIntents), "pending_intents": pending, "unknown_intents": unknown, "confirmed_intents": confirmed, "last_object_update_unix": updated}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if e = x.p.check(); e != nil {
		return nil, e
	}
	return out, nil
}
func (r *Registry) List(ctx context.Context, owner string) ([]any, error) {
	if owner == "" {
		return nil, al.Reject(al.Denied)
	}
	r.mu.RLock()
	ids := []string{}
	for id, x := range r.entries {
		if x.owner == owner {
			ids = append(ids, id)
		}
	}
	r.mu.RUnlock()
	sort.Strings(ids)
	out := []any{}
	for _, id := range ids {
		x, e := r.Inspect(ctx, owner, id)
		if e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, nil
}

// History returns only metadata of already committed provider receipts.
// Ordering is descending recorded host Unix second, then opaque key.
// No write contents, local paths, or input digest is returned.
func (r *Registry) History(ctx context.Context, owner, id string, limit int) ([]any, error) {
	if limit < 1 || limit > 128 {
		return nil, al.Reject(al.Limit)
	}
	r.mu.RLock()
	x, ok := r.entries[id]
	r.mu.RUnlock()
	if !ok || owner == "" || x.owner != owner {
		return nil, al.Reject(al.Denied)
	}
	if e := x.p.check(); e != nil {
		return nil, e
	}
	type row struct {
		key     string
		receipt receipt
	}
	a := []row{}
	e := x.p.view(func(s al.State) error {
		for k, raw := range s.Data {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if !strings.HasPrefix(k, receiptPrefix) {
				continue
			}
			key := strings.TrimPrefix(k, receiptPrefix)
			var q receipt
			if _, ok := s.Intents[key]; !ok || !pinPattern.MatchString(key) || json.Unmarshal(raw, &q) != nil || !allowedName(q.Name) || (q.Operation != CreateKey && q.Operation != ReplaceKey) {
				return al.Reject(al.Conflict)
			}
			a = append(a, row{key, q})
			if len(a) > MaxReceipts {
				return al.Reject(al.Limit)
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if e = x.p.check(); e != nil {
		return nil, e
	}
	sort.Slice(a, func(i, j int) bool {
		if a[i].receipt.Recorded != a[j].receipt.Recorded {
			return a[i].receipt.Recorded > a[j].receipt.Recorded
		}
		return a[i].key < a[j].key
	})
	out := []any{}
	for _, q := range a[:min(limit, len(a))] {
		v, e := wire(al.Inputs{"receipt_id": q.key, "operation": q.receipt.Operation, "name": q.receipt.Name, "status": q.receipt.Status, "recorded_unix": q.receipt.Recorded, "meta": q.receipt.Meta})
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}
