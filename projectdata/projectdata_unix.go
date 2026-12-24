//go:build darwin || linux || freebsd

// Package projectdata exposes explicitly host-bound logical text/JSON storage.
// It never registers an ambient filesystem capability.
package projectdata

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	ReadKey       = "project_data.read@1.0.0"
	StatKey       = "project_data.stat@1.0.0"
	ListKey       = "project_data.list@1.0.0"
	CreateKey     = "project_data.create@1.0.0"
	ReplaceKey    = "project_data.replace_cas@1.0.0"
	metaKey       = "project-data/v1/id"
	objectPrefix  = "project-data/v1/object/"
	receiptPrefix = "project-data/v1/receipt/"
	MaxObjects    = 128
	MaxContent    = 64 << 10
	MaxReceipts   = 4096
	MaxIntents    = 8192
)

var namePattern = regexp.MustCompile("^[a-z][a-z0-9_-]{0,63}(\\.[a-z0-9][a-z0-9_-]{0,31})?$")
var pinPattern = regexp.MustCompile("^[0-9a-f]{64}$")
var replay = errors.New("project-data receipt replay")

func allowedName(s string) bool {
	if !namePattern.MatchString(s) {
		return false
	}
	base := strings.Split(s, ".")[0]
	switch base {
	case "con", "prn", "aux", "nul":
		return false
	}
	if len(base) == 4 && (strings.HasPrefix(base, "com") || strings.HasPrefix(base, "lpt")) && base[3] >= '1' && base[3] <= '9' {
		return false
	}
	return true
}
func hash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func owner(i os.FileInfo, private bool) bool {
	s, ok := i.Sys().(*syscall.Stat_t)
	return ok && s.Uid == uint32(os.Geteuid()) && (!private || i.Mode().Perm()&0077 == 0)
}

// Directories must be existing absolute lexical paths. Inspect all ancestors;
// no symlink even if it resolves inside. Stable trusted owner filesystem is
// a documented assumption of the stock path-based FileStore.
func directory(path string, private bool) (os.FileInfo, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, al.Reject(al.Denied)
	}
	var child os.FileInfo
	for p := path; ; p = filepath.Dir(p) {
		i, e := os.Lstat(p)
		if e != nil || !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
			return nil, al.Reject(al.Denied)
		}
		st, ok := i.Sys().(*syscall.Stat_t)
		if !ok {
			return nil, al.Reject(al.Denied)
		}
		if p == path {
			if !owner(i, private) || i.Mode().Perm()&0022 != 0 {
				return nil, al.Reject(al.Denied)
			}
		} else {
			trusted := st.Uid == 0 || st.Uid == uint32(os.Geteuid())
			if !trusted {
				return nil, al.Reject(al.Denied)
			}
			if i.Mode().Perm()&0022 != 0 {
				// Only conventional root-owned OS sticky temp bases are exceptions,
				// and only through a directly protected current-owner child.
				stickyBase := p == "/tmp" || p == "/private/tmp" || p == "/var/tmp" || p == "/private/var/tmp"
				if !stickyBase || st.Uid != 0 || i.Mode()&os.ModeSticky == 0 || child == nil || !owner(child, true) {
					return nil, al.Reject(al.Denied)
				}
			}
		}
		child = i
		if filepath.Dir(p) == p {
			break
		}
	}
	return os.Lstat(path)
}

type metadata struct {
	Name     string `json:"name"`
	Format   string `json:"format"`
	SHA      string `json:"sha256"`
	Revision int64  `json:"revision"`
	Bytes    int64  `json:"bytes"`
	Updated  int64  `json:"updated_unix"`
}
type entry struct {
	Meta    metadata `json:"meta"`
	Content string   `json:"content"`
}
type receipt struct {
	Operation string    `json:"operation"`
	InputSHA  string    `json:"input_sha256"`
	Status    string    `json:"status"`
	Name      string    `json:"name"`
	Recorded  int64     `json:"recorded_unix"`
	Meta      *metadata `json:"meta"`
}
type Project struct {
	db                    *al.FileStore
	root, data, id, mount string
	rootInfo, dataInfo    os.FileInfo
}

// Open selects one existing owner project directory. create=true creates data/
// only if absent; never adopts an unrelated existing data directory.
func Open(root string, create bool) (p *Project, err error) {
	ri, e := directory(root, false)
	if e != nil {
		return nil, e
	}
	data := filepath.Join(root, "data")
	_, e = os.Lstat(data)
	created := false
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
	p = &Project{db: db, root: root, data: data, rootInfo: ri, dataInfo: di}
	if created {
		var token [32]byte
		if _, e = rand.Read(token[:]); e != nil {
			return nil, al.Reject(al.Unavailable)
		}
		p.id = hex.EncodeToString(token[:])
		raw, _ := json.Marshal(p.id)
		if e = db.Update(func(s *al.State) error { s.Data[metaKey] = raw; return nil }); e != nil {
			return nil, e
		}
	} else {
		if e = db.View(func(s al.State) error { return json.Unmarshal(s.Data[metaKey], &p.id) }); e != nil || !pinPattern.MatchString(p.id) {
			return nil, al.Reject(al.Conflict)
		}
	}
	// Bind compiled descriptors to this physical directory too, not merely
	// the persisted ID (a copied store can have the same ID).
	st, ok := di.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, al.Reject(al.Denied)
	}
	p.mount = hash([]byte(fmt.Sprintf("project-data-mount-v1:%s:%d:%d", p.id, st.Dev, st.Ino)))
	if e = p.checkBound(); e != nil {
		return nil, e
	}
	return p, nil
}
func (p *Project) ID() string   { return p.id }
func (p *Project) Close() error { return p.db.Close() }
func (p *Project) check() error {
	a, e := directory(p.root, false)
	if e != nil || !os.SameFile(a, p.rootInfo) {
		return al.Reject(al.Denied)
	}
	b, e := directory(p.data, true)
	if e != nil || !os.SameFile(b, p.dataInfo) {
		return al.Reject(al.Denied)
	}
	return nil
}

// Match the exact canonical persisted ID inside the same transaction that
// consumes or changes state. Physical directory identity alone does not
// detect an accidental valid state.json replacement in the same directory.
func (p *Project) marker(s al.State) error {
	raw, _ := json.Marshal(p.id)
	if string(s.Data[metaKey]) != string(raw) {
		return al.Reject(al.Conflict)
	}
	return nil
}
func (p *Project) view(fn func(al.State) error) error {
	return p.db.View(func(s al.State) error {
		if e := p.marker(s); e != nil {
			return e
		}
		return fn(s)
	})
}
func (p *Project) update(fn func(*al.State) error) error {
	return p.db.Update(func(s *al.State) error {
		if e := p.marker(*s); e != nil {
			return e
		}
		if e := fn(s); e != nil {
			return e
		}
		return p.marker(*s)
	})
}
func (p *Project) checkBound() error {
	if e := p.check(); e != nil {
		return e
	}
	if e := p.view(func(al.State) error { return nil }); e != nil {
		return e
	}
	return p.check()
}

// Store receipt and data together under FileStore's single transaction.
// Confirm only after directory Sync; a crash after visible publication but
// before acknowledgement is recovered conservatively by Lookup/re-sync.
func (p *Project) confirm() error {
	if e := p.check(); e != nil {
		return e
	}
	d, e := os.Open(p.data)
	if e != nil {
		return al.Reject(al.Unavailable)
	}
	defer d.Close()
	i, e := d.Stat()
	if e != nil || !os.SameFile(i, p.dataInfo) {
		return al.Reject(al.Denied)
	}
	if e = d.Sync(); e != nil {
		return al.Reject(al.Unavailable)
	}
	return p.checkBound()
}

// scalarJSONStrings validates original JSON string escapes prior to al.Decode.
// The stock serviceartifact.scalarStrings scanner is the reference; only JSON,
// not DSL comments, is supported here. The actual parser validates syntax.
// Legitimate literal or escaped U+FFFD remains allowed.
func scalarJSONStrings(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	quoted := false
	hex4 := func(i int) (uint64, bool) {
		if i+4 > len(s) {
			return 0, false
		}
		for _, c := range []byte(s[i : i+4]) {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return 0, false
			}
		}
		n, e := strconv.ParseUint(s[i:i+4], 16, 16)
		return n, e == nil
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !quoted {
			if c == '"' {
				quoted = true
			}
			continue
		}
		if c == '"' {
			quoted = false
			continue
		}
		if c != '\\' {
			continue
		}
		i++
		if i >= len(s) {
			return false
		}
		if s[i] != 'u' {
			continue
		}
		x, ok := hex4(i + 1)
		if !ok {
			return false
		}
		i += 4
		if x >= 0xdc00 && x <= 0xdfff {
			return false
		}
		if x >= 0xd800 && x <= 0xdbff {
			if i+6 >= len(s) || s[i+1] != '\\' || s[i+2] != 'u' {
				return false
			}
			y, ok := hex4(i + 3)
			if !ok || y < 0xdc00 || y > 0xdfff {
				return false
			}
			i += 6
		}
	}
	return !quoted
}
func formatOK(fmt, content string) bool {
	if len(content) > MaxContent || !utf8.ValidString(content) {
		return false
	}
	if fmt == "text" {
		return true
	}
	if fmt != "json" || !scalarJSONStrings(content) {
		return false
	}
	v, e := al.Decode([]byte(content))
	if e != nil {
		return false
	}
	switch v.(type) {
	case al.Inputs, []any:
		return true
	}
	return false
}
func decodeEntry(s al.State, name string) (entry, bool, error) {
	var o entry
	raw, ok := s.Data[objectPrefix+name]
	if !ok {
		return o, false, nil
	}
	if json.Unmarshal(raw, &o) != nil || o.Meta.Name != name || o.Meta.Bytes != int64(len(o.Content)) || o.Meta.SHA != hash([]byte(o.Content)) || o.Meta.Revision < 1 || !formatOK(o.Meta.Format, o.Content) {
		return o, false, al.Reject(al.Conflict)
	}
	return o, true, nil
}
func wire(v any) (any, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	return al.Decode(b)
}
func metadataList(s al.State) ([]any, error) {
	names := []string{}
	for k := range s.Data {
		if strings.HasPrefix(k, objectPrefix) {
			n := strings.TrimPrefix(k, objectPrefix)
			if !allowedName(n) {
				return nil, al.Reject(al.Conflict)
			}
			names = append(names, n)
		}
	}
	if len(names) > MaxObjects {
		return nil, al.Reject(al.Limit)
	}
	sort.Strings(names)
	out := []any{}
	for _, n := range names {
		o, _, e := decodeEntry(s, n)
		if e != nil {
			return nil, e
		}
		x, e := wire(o.Meta)
		if e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, nil
}
func (p *Project) read(ctx context.Context, key string, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if e := p.check(); e != nil {
		return nil, e
	}
	var out any
	e := p.view(func(s al.State) error {
		if key == ListKey {
			a, e := metadataList(s)
			out = al.Inputs{"objects": a}
			return e
		}
		n, ok := in["name"].(string)
		if !ok || !allowedName(n) {
			return al.Reject(al.Denied)
		}
		o, found, e := decodeEntry(s, n)
		if e != nil {
			return e
		}
		if !found {
			out = al.Inputs{"found": false, "meta": nil}
			if key == ReadKey {
				out.(al.Inputs)["content"] = nil
			}
			return nil
		}
		m, e := wire(o.Meta)
		if e != nil {
			return e
		}
		out = al.Inputs{"found": true, "meta": m}
		if key == ReadKey {
			out.(al.Inputs)["content"] = o.Content
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if e = p.check(); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}

type writeRequest struct {
	Name, Format, Content, PriorSHA string
	PriorRevision                   int64
}

func validateWrite(op string, in al.Inputs) (writeRequest, error) {
	var w writeRequest
	var ok bool
	w.Name, ok = in["name"].(string)
	if !ok || !allowedName(w.Name) {
		return w, al.Reject(al.Denied)
	}
	w.Format, ok = in["format"].(string)
	if !ok {
		return w, al.Reject(al.Invalid)
	}
	w.Content, ok = in["content"].(string)
	if !ok || !formatOK(w.Format, w.Content) {
		return w, al.Reject(al.Invalid)
	}
	switch op {
	case CreateKey:
		if len(in) != 3 {
			return w, al.Reject(al.Invalid)
		}
	case ReplaceKey:
		if len(in) != 5 {
			return w, al.Reject(al.Invalid)
		}
		w.PriorSHA, ok = in["prior_sha256"].(string)
		if !ok || !pinPattern.MatchString(w.PriorSHA) {
			return w, al.Reject(al.Invalid)
		}
		w.PriorRevision, ok = in["prior_revision"].(int64)
		if !ok || w.PriorRevision < 1 {
			return w, al.Reject(al.Invalid)
		}
	default:
		return w, al.Reject(al.Denied)
	}
	return w, nil
}

type provider struct {
	p  *Project
	op string
}

func result(r receipt) (al.Receipt, error) {
	v, e := wire(al.Inputs{"status": r.Status, "meta": r.Meta})
	if e != nil {
		return al.Receipt{}, e
	}
	return al.Receipt{Value: v, Confirmed: true}, nil
}
func (b provider) Lookup(ctx context.Context, key string) (al.Receipt, error) {
	if ctx.Err() != nil {
		return al.Receipt{}, al.Reject(al.Canceled)
	}
	if !pinPattern.MatchString(key) {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	if e := b.p.check(); e != nil {
		return al.Receipt{}, e
	}
	var r receipt
	found := false
	e := b.p.view(func(s al.State) error {
		raw, ok := s.Data[receiptPrefix+key]
		if !ok {
			return nil
		}
		if _, ok = s.Intents[key]; !ok || json.Unmarshal(raw, &r) != nil || r.Operation != b.op || !pinPattern.MatchString(r.InputSHA) {
			return al.Reject(al.Conflict)
		}
		found = true
		return nil
	})
	if e != nil || !found {
		return al.Receipt{}, e
	}
	if e = b.p.confirm(); e != nil {
		return al.Receipt{}, e
	}
	return result(r)
}
func (b provider) Apply(ctx context.Context, key string, in al.Inputs) (al.Receipt, error) {
	if ctx.Err() != nil {
		return al.Receipt{}, al.Reject(al.Canceled)
	}
	if !pinPattern.MatchString(key) {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	w, e := validateWrite(b.op, in)
	if e != nil {
		return al.Receipt{}, e
	}
	if e = b.p.check(); e != nil {
		return al.Receipt{}, e
	}
	raw, _ := json.Marshal(in)
	r := receipt{Operation: b.op, InputSHA: hash(raw), Name: w.Name}
	e = b.p.update(func(s *al.State) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if _, ok := s.Intents[key]; !ok {
			return al.Reject(al.Denied)
		}
		if old, ok := s.Data[receiptPrefix+key]; ok {
			var prior receipt
			if json.Unmarshal(old, &prior) != nil || prior.InputSHA != r.InputSHA || prior.Operation != b.op {
				return al.Reject(al.Conflict)
			}
			r = prior
			return replay
		}
		nReceipts := 0
		for k := range s.Data {
			if strings.HasPrefix(k, receiptPrefix) {
				nReceipts++
			}
		}
		if nReceipts >= MaxReceipts {
			return al.Reject(al.Limit)
		}
		o, found, e := decodeEntry(*s, w.Name)
		if e != nil {
			return e
		}
		if b.op == CreateKey && found {
			r.Status = "exists"
			r.Meta = &o.Meta
		} else if b.op == ReplaceKey && !found {
			r.Status = "missing"
		} else if b.op == ReplaceKey && (o.Meta.Revision != w.PriorRevision || o.Meta.SHA != w.PriorSHA) {
			r.Status = "stale"
			r.Meta = &o.Meta
		} else {
			rev := int64(1)
			if found {
				if o.Meta.Revision == int64(1<<63-1) {
					return al.Reject(al.Limit)
				}
				rev = o.Meta.Revision + 1
			} else {
				names, e := metadataList(*s)
				if e != nil {
					return e
				}
				if len(names) >= MaxObjects {
					return al.Reject(al.Limit)
				}
			}
			m := metadata{w.Name, w.Format, hash([]byte(w.Content)), rev, int64(len(w.Content)), time.Now().Unix()}
			body, e := json.Marshal(entry{m, w.Content})
			if e != nil {
				return al.Reject(al.Invalid)
			}
			s.Data[objectPrefix+w.Name] = body
			r.Status = "stored"
			r.Meta = &m
		}
		r.Recorded = time.Now().Unix()
		rraw, e := json.Marshal(r)
		if e != nil {
			return al.Reject(al.Invalid)
		}
		s.Data[receiptPrefix+key] = rraw
		return nil
	})
	if e != nil && !errors.Is(e, replay) {
		return al.Receipt{}, e
	}
	if e = b.p.confirm(); e != nil {
		return al.Receipt{}, e
	}
	return result(r)
}

var ports = map[string]al.Ports{
	ReadKey: {"name": al.String}, StatKey: {"name": al.String}, ListKey: {},
	CreateKey:  {"name": al.String, "format": al.String, "content": al.String},
	ReplaceKey: {"name": al.String, "format": al.String, "content": al.String, "prior_sha256": al.String, "prior_revision": al.Int},
}

func (p *Project) scopeCapability(effect al.Effect) string {
	return "local.project_data." + string(effect) + ".p" + p.mount[:32] + ".p" + p.mount[32:]
}
func (p *Project) specOK(key string, effect al.Effect, caps []string) bool {
	want := al.Read
	if key == CreateKey || key == ReplaceKey {
		want = al.Write
	}
	if _, ok := ports[key]; !ok || effect != want || len(caps) != 2 {
		return false
	}
	return caps[0] == "local.project_data."+string(want) && caps[1] == p.scopeCapability(want)
}

// Register installs only host-bound project operations into caller-owned registry.
func (p *Project) Register(reg *al.Registry) error {
	if e := p.checkBound(); e != nil {
		return e
	}
	for _, key := range []string{ReadKey, StatKey, ListKey, CreateKey, ReplaceKey} {
		name, _, _ := strings.Cut(key, "@")
		effect := al.Read
		capability := "local.project_data.read"
		if key == CreateKey || key == ReplaceKey {
			effect = al.Write
			capability = "local.project_data.write"
		}
		fn := func(ctx context.Context, in al.Inputs) (any, error) {
			if effect != al.Read {
				return nil, al.Reject(al.Denied)
			}
			return p.read(ctx, key, in)
		}
		if e := reg.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: ports[key], Output: al.Object, Effect: effect, Capabilities: []string{capability, p.scopeCapability(effect)}}, Apply: fn}); e != nil {
			return e
		}
	}
	return nil
}

// Permission is an exact owner-host granted atom version/name pair; list grant
// uses empty Name and permits metadata for the whole selected project.
type Permission struct{ Atom, Name string }

func (p *Project) Guard(id al.Identity, permissions []Permission) (*al.Guard, error) {
	if e := p.checkBound(); e != nil {
		return nil, e
	}
	if id.Host == "" || id.Subject == "" || id.Run == "" || id.Operation == "" || len(permissions) == 0 || len(permissions) > 512 {
		return nil, al.Reject(al.Denied)
	}
	allow := map[string]bool{}
	for _, x := range permissions {
		if _, ok := ports[x.Atom]; !ok || x.Atom == ListKey && x.Name != "" || x.Atom != ListKey && !allowedName(x.Name) {
			return nil, al.Reject(al.Denied)
		}
		allow[x.Atom+"\x00"+x.Name] = true
	}
	prefix := "project-data/" + p.id + "/"
	describe := func(s al.Spec, in al.Inputs) (al.Terms, error) {
		if e := p.check(); e != nil {
			return al.Terms{}, e
		}
		key := s.Key()
		name := ""
		if !p.specOK(key, s.Effect, s.Capabilities) {
			return al.Terms{}, al.Reject(al.Denied)
		}
		if key != ListKey {
			var ok bool
			name, ok = in["name"].(string)
			if !ok || !allowedName(name) {
				return al.Terms{}, al.Reject(al.Denied)
			}
		}
		if !allow[key+"\x00"+name] {
			return al.Terms{}, al.Reject(al.Denied)
		}
		if key == CreateKey || key == ReplaceKey {
			if _, e := validateWrite(key, in); e != nil {
				return al.Terms{}, e
			}
		}
		return al.Terms{Resource: prefix + name, Org: p.id}, nil
	}
	policy := func(ctx context.Context, q al.Request) al.Decision {
		if ctx.Err() != nil || p.check() != nil || !p.specOK(q.Atom, q.Effect, q.Capabilities) || q.Identity != id || q.Org != p.id || !strings.HasPrefix(q.Resource, prefix) || !allow[q.Atom+"\x00"+strings.TrimPrefix(q.Resource, prefix)] {
			return al.Deny
		}
		return al.Allow
	}
	return &al.Guard{Identity: id, Store: checkedStore{p}, Describe: describe, Policy: policy, Providers: map[string]al.Provider{CreateKey: provider{p, CreateKey}, ReplaceKey: provider{p, ReplaceKey}}}, nil
}

// Guard never receives an unchecked path-based Store. Root is checked around
// all intent/grant transactions as well as provider operations. This is still
// a cooperating stable owner filesystem, not hostile same-UID race defense.
type checkedStore struct{ p *Project }

func (s checkedStore) View(fn func(al.State) error) error {
	if e := s.p.check(); e != nil {
		return e
	}
	if e := s.p.view(fn); e != nil {
		return e
	}
	return s.p.check()
}
func (s checkedStore) Update(fn func(*al.State) error) error {
	if e := s.p.check(); e != nil {
		return e
	}
	// Callback is the stock Guard intent reservation. If it adds a fresh
	// intent beyond quota, return error inside transaction (no durable change).
	// Known exact replay remains eligible at quota.
	if e := s.p.update(func(st *al.State) error {
		before := len(st.Intents)
		if before > MaxIntents {
			return al.Reject(al.Conflict)
		}
		if e := fn(st); e != nil {
			return e
		}
		if len(st.Intents) > MaxIntents {
			return al.Reject(al.Limit)
		}
		return nil
	}); e != nil {
		return e
	}
	return s.p.check()
}
