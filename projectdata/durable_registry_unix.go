//go:build darwin || linux || freebsd

package projectdata

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"

	al "github.com/dizelbox-netizen/atomloom"
)

const registryMarker = "project-registry/v1/id"
const registryPrefix = "project-registry/v1/entry/"

type savedMount struct {
	ProjectID    string          `json:"project_id"`
	Owner        string          `json:"owner"`
	Label        string          `json:"label"`
	Root         string          `json:"local_approved_root"`
	RootIdentity string          `json:"root_identity"`
	DataIdentity string          `json:"data_identity"`
	LastKnown    json.RawMessage `json:"last_known"`
}
type durableMount struct {
	p     *Project
	owned bool
}
type DurableRegistry struct {
	mu                 sync.Mutex
	db                 *al.FileStore
	root, data, id     string
	rootInfo, dataInfo os.FileInfo
	online             map[string]durableMount
	closed             bool
}

func identityHash(i os.FileInfo) string {
	st, ok := i.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return hash([]byte(fmt.Sprintf("project-data-physical-v1:%d:%d", st.Dev, st.Ino)))
}
func ownerOK(s string) bool { return s != "" && len(s) <= 128 }
func validateSaved(k string, x savedMount) bool {
	if k != x.ProjectID || !pinPattern.MatchString(k) || !ownerOK(x.Owner) || !labelPattern.MatchString(x.Label) || !filepath.IsAbs(x.Root) || filepath.Clean(x.Root) != x.Root || !pinPattern.MatchString(x.RootIdentity) || !pinPattern.MatchString(x.DataIdentity) {
		return false
	}
	v, e := al.Decode(x.LastKnown)
	if e != nil {
		return false
	}
	m, ok := v.(al.Inputs)
	if !ok || m["project_id"] != k || m["label"] != x.Label {
		return false
	}
	// Closed metadata-only summary; do not persist or accidentally return paths.
	keys := []string{"project_id", "label", "objects", "bytes", "max_objects", "max_content_bytes", "provider_receipts", "max_provider_receipts", "store_revision", "intents", "max_intents", "pending_intents", "unknown_intents", "confirmed_intents", "last_object_update_unix"}
	if len(m) != len(keys) {
		return false
	}
	for _, key := range keys[2:] {
		n, ok := m[key].(int64)
		if !ok || n < 0 {
			return false
		}
	}
	return true
}
func decodeMounts(s al.State) (map[string]savedMount, error) {
	out := map[string]savedMount{}
	keys := []string{}
	for k := range s.Data {
		if strings.HasPrefix(k, registryPrefix) {
			keys = append(keys, k)
		}
	}
	if len(keys) > 128 {
		return nil, al.Reject(al.Limit)
	}
	sort.Strings(keys)
	for _, k := range keys {
		raw := s.Data[k]
		id := strings.TrimPrefix(k, registryPrefix)
		var x savedMount
		if json.Unmarshal(raw, &x) != nil || !validateSaved(id, x) {
			return nil, al.Reject(al.Conflict)
		}
		canonical, e := json.Marshal(x)
		if e != nil || !bytes.Equal(canonical, raw) {
			return nil, al.Reject(al.Conflict)
		}
		if len(out) >= 128 {
			return nil, al.Reject(al.Limit)
		}
		out[id] = x
	}
	return out, nil
}

// OpenDurableRegistry creates only a new storage-registry subdirectory after
// explicit create authorization. It does not open/stat any registered project.
func OpenDurableRegistry(root string, create bool) (r *DurableRegistry, err error) {
	ri, e := directory(root, true)
	if e != nil {
		return nil, e
	}
	data := filepath.Join(root, "storage-registry")
	created := false
	_, e = os.Lstat(data)
	if os.IsNotExist(e) && create {
		if e = os.Mkdir(data, 0700); e != nil {
			return nil, al.Reject(al.Unavailable)
		}
		created = true
	} else if e != nil {
		return nil, al.Reject(al.Denied)
	}
	di, e := directory(data, true)
	if e != nil {
		return nil, e
	}
	var db *al.FileStore
	if created {
		db, e = al.OpenFileStore(data)
	} else {
		db, e = al.OpenExistingFileStore(data)
	}
	if e != nil {
		return nil, e
	}
	defer func() {
		if err != nil {
			db.Close()
		}
	}()
	r = &DurableRegistry{db: db, root: root, data: data, rootInfo: ri, dataInfo: di, online: map[string]durableMount{}}
	if created {
		var v [32]byte
		if _, e = rand.Read(v[:]); e != nil {
			return nil, al.Reject(al.Unavailable)
		}
		r.id = hex.EncodeToString(v[:])
		raw, _ := json.Marshal(r.id)
		if e = db.Update(func(s *al.State) error { s.Data[registryMarker] = raw; return nil }); e != nil {
			return nil, e
		}
	} else {
		if e = db.View(func(s al.State) error {
			if json.Unmarshal(s.Data[registryMarker], &r.id) != nil || !pinPattern.MatchString(r.id) {
				return al.Reject(al.Conflict)
			}
			_, e := decodeMounts(s)
			return e
		}); e != nil {
			return nil, e
		}
	}
	if e = r.check(); e != nil {
		return nil, e
	}
	return r, nil
}
func (r *DurableRegistry) check() error {
	if r.closed {
		return al.Reject(al.Unavailable)
	}
	a, e := directory(r.root, true)
	if e != nil || !os.SameFile(a, r.rootInfo) {
		return al.Reject(al.Denied)
	}
	b, e := directory(r.data, true)
	if e != nil || !os.SameFile(b, r.dataInfo) {
		return al.Reject(al.Denied)
	}
	return nil
}
func (r *DurableRegistry) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	r.closed = true
	var err error
	for _, m := range r.online {
		if m.owned {
			if e := m.p.Close(); e != nil {
				err = e
			}
		}
	}
	r.online = nil
	if e := r.db.Close(); e != nil {
		err = e
	}
	return err
}
func (r *DurableRegistry) markerOK(s al.State) bool {
	raw, _ := json.Marshal(r.id)
	return string(s.Data[registryMarker]) == string(raw)
}
func (r *DurableRegistry) saved() (map[string]savedMount, error) {
	if e := r.check(); e != nil {
		return nil, e
	}
	var out map[string]savedMount
	e := r.db.View(func(s al.State) error {
		if !r.markerOK(s) {
			return al.Reject(al.Conflict)
		}
		var e error
		out, e = decodeMounts(s)
		return e
	})
	if e != nil {
		return nil, e
	}
	if e = r.check(); e != nil {
		return nil, e
	}
	return out, nil
}
func metadataFor(ctx context.Context, owner, label string, p *Project) (al.Inputs, error) {
	m := &Registry{entries: map[string]registration{p.id: {owner, label, p}}}
	return m.Inspect(ctx, owner, p.id)
}
func (r *DurableRegistry) persist(x savedMount, isNew bool) error {
	if !validateSaved(x.ProjectID, x) {
		return al.Reject(al.Invalid)
	}
	if e := r.check(); e != nil {
		return e
	}
	raw, e := json.Marshal(x)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	e = r.db.Update(func(s *al.State) error {
		if !r.markerOK(*s) {
			return al.Reject(al.Conflict)
		}
		m, e := decodeMounts(*s)
		if e != nil {
			return e
		}
		prev, exists := m[x.ProjectID]
		if isNew {
			if exists {
				return al.Reject(al.Conflict)
			}
			if len(m) >= 128 {
				return al.Reject(al.Limit)
			}
			for _, o := range m {
				if o.Root == x.Root || o.RootIdentity == x.RootIdentity || o.DataIdentity == x.DataIdentity {
					return al.Reject(al.Conflict)
				}
			}
		} else {
			if !exists || prev.Owner != x.Owner || prev.Label != x.Label || prev.Root != x.Root || prev.RootIdentity != x.RootIdentity || prev.DataIdentity != x.DataIdentity {
				return al.Reject(al.Conflict)
			}
		}
		s.Data[registryPrefix+x.ProjectID] = raw
		return nil
	})
	if e != nil {
		return e
	}
	return r.check()
}

// Register persists only an explicitly mounted project. Caller owns its
// lifetime; no automatic project creation. Root path stays in local store.
func (r *DurableRegistry) Register(ctx context.Context, owner, label string, p *Project) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if !ownerOK(owner) || !labelPattern.MatchString(label) || p == nil {
		return al.Reject(al.Denied)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.check(); e != nil {
		return e
	}
	if e := p.check(); e != nil {
		return e
	}
	if e := ValidateDisjointRoots(p.root, r.root); e != nil {
		return e
	}
	// Avoid placing the registry inside a mounted project data directory or
	// mounting the registry root as project; host selects disjoint roots.
	a, b := r.root, p.root
	if os.SameFile(r.rootInfo, p.rootInfo) || os.SameFile(r.dataInfo, p.dataInfo) || a == b || strings.HasPrefix(a, b+string(filepath.Separator)) || strings.HasPrefix(b, a+string(filepath.Separator)) {
		return al.Reject(al.Denied)
	}
	meta, e := metadataFor(ctx, owner, label, p)
	if e != nil {
		return e
	}
	raw, e := json.Marshal(meta)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	x := savedMount{p.id, owner, label, p.root, identityHash(p.rootInfo), identityHash(p.dataInfo), raw}
	if e = r.persist(x, true); e != nil {
		return e
	}
	r.online[p.id] = durableMount{p, false}
	return nil
}

// Rehydrate is explicitly invoked by the authenticated local host. It never
// creates a project, scans roots, or follows registration labels as paths.
func (r *DurableRegistry) Rehydrate(ctx context.Context, owner, id, approvedRoot string) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	m, e := r.saved()
	if e != nil {
		return e
	}
	x, ok := m[id]
	if !ok || owner == "" || x.Owner != owner {
		return al.Reject(al.Denied)
	}
	if approvedRoot != x.Root {
		return al.Reject(al.Denied)
	}
	if _, ok = r.online[id]; ok {
		return al.Reject(al.Conflict)
	}
	// Check exact prior physical identity before opening the existing store.
	ri, e := directory(approvedRoot, false)
	if e != nil || identityHash(ri) != x.RootIdentity {
		return al.Reject(al.Unavailable)
	}
	di, e := directory(filepath.Join(approvedRoot, "data"), true)
	if e != nil || identityHash(di) != x.DataIdentity {
		return al.Reject(al.Unavailable)
	}
	if e = ValidateDisjointRoots(approvedRoot, r.root); e != nil {
		return e
	}
	p, e := Open(approvedRoot, false)
	if e != nil {
		return e
	}
	keep := false
	defer func() {
		if !keep {
			p.Close()
		}
	}()
	if p.id != id || identityHash(p.rootInfo) != x.RootIdentity || identityHash(p.dataInfo) != x.DataIdentity {
		return al.Reject(al.Conflict)
	}
	meta, e := metadataFor(ctx, owner, x.Label, p)
	if e != nil {
		return e
	}
	raw, e := json.Marshal(meta)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	x.LastKnown = raw
	if e = r.persist(x, false); e != nil {
		return e
	}
	r.online[id] = durableMount{p, true}
	keep = true
	return nil
}

// Refresh is an explicit local host checkpoint of already mounted metadata.
// List/Inspect/History are read-only and never call Refresh.
func (r *DurableRegistry) Refresh(ctx context.Context, owner, id string) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	m, e := r.saved()
	if e != nil {
		return e
	}
	x, ok := m[id]
	if !ok || owner == "" || x.Owner != owner {
		return al.Reject(al.Denied)
	}
	q, ok := r.online[id]
	if !ok {
		return al.Reject(al.Unavailable)
	}
	meta, e := metadataFor(ctx, owner, x.Label, q.p)
	if e != nil {
		return e
	}
	raw, e := json.Marshal(meta)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	x.LastKnown = raw
	return r.persist(x, false)
}
func (r *DurableRegistry) inspect(ctx context.Context, owner string, x savedMount) (al.Inputs, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	known, e := al.Decode(x.LastKnown)
	if e != nil {
		return nil, e
	}
	out := al.Inputs{"project_id": x.ProjectID, "label": x.Label, "status": "offline", "metadata": known, "metadata_current": false}
	if q, ok := r.online[x.ProjectID]; ok {
		// Current metadata is optional; never recreate a failed mount.
		if live, e := metadataFor(ctx, owner, x.Label, q.p); e == nil {
			out["status"] = "online"
			out["metadata"] = live
			out["metadata_current"] = true
		} else if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
	}
	return out, nil
}
func (r *DurableRegistry) Inspect(ctx context.Context, owner, id string) (al.Inputs, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	m, e := r.saved()
	if e != nil {
		return nil, e
	}
	x, ok := m[id]
	if !ok || owner == "" || x.Owner != owner {
		return nil, al.Reject(al.Denied)
	}
	return r.inspect(ctx, owner, x)
}
func (r *DurableRegistry) List(ctx context.Context, owner string) ([]any, error) {
	if !ownerOK(owner) {
		return nil, al.Reject(al.Denied)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	m, e := r.saved()
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for id, x := range m {
		if x.Owner == owner {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	out := []any{}
	for _, id := range ids {
		x, e := r.inspect(ctx, owner, m[id])
		if e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, nil
}
func (r *DurableRegistry) History(ctx context.Context, owner, id string, limit int) (al.Inputs, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if limit < 1 || limit > 128 {
		return nil, al.Reject(al.Limit)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	m, e := r.saved()
	if e != nil {
		return nil, e
	}
	x, ok := m[id]
	if !ok || owner == "" || x.Owner != owner {
		return nil, al.Reject(al.Denied)
	}
	out := al.Inputs{"project_id": id, "status": "offline", "receipts": nil}
	if q, ok := r.online[id]; ok {
		local := &Registry{entries: map[string]registration{id: {owner, x.Label, q.p}}}
		if h, e := local.History(ctx, owner, id, limit); e == nil {
			out["status"] = "online"
			out["receipts"] = h
		} else if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
	}
	return out, nil
}
