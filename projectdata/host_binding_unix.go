//go:build darwin || linux || freebsd

package projectdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"path/filepath"
)

// HostProject returns only an already explicitly registered/rehydrated
// mount. The trusted local host must supply the exact approved absolute
// path; no HTTP request may call this method with a browser-controlled path.
// Caller must keep the registry open and respect its handle ownership.
func (r *DurableRegistry) HostProject(ctx context.Context, owner, id, approvedRoot string) (*Project, error) {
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
	if !ok || owner == "" || x.Owner != owner || x.Root != approvedRoot {
		return nil, al.Reject(al.Denied)
	}
	q, ok := r.online[id]
	if !ok {
		return nil, al.Reject(al.Unavailable)
	}
	if q.p.id != id || q.p.root != approvedRoot || identityHash(q.p.rootInfo) != x.RootIdentity || identityHash(q.p.dataInfo) != x.DataIdentity {
		return nil, al.Reject(al.Conflict)
	}
	if e = ValidateDisjointRoots(approvedRoot, r.root); e != nil {
		return nil, e
	}
	if e = q.p.checkBound(); e != nil {
		return nil, e
	}
	return q.p, nil
}

// CheckInvocation validates the same logical object and write content policy
// without reserving an intent, reading a payload, or invoking any provider.
func CheckInvocation(key string, in al.Inputs) error {
	ps, ok := ports[key]
	if !ok || len(in) != len(ps) {
		return al.Reject(al.Invalid)
	}
	for k, t := range ps {
		v, ok := in[k]
		if !ok || !al.Matches(t, v) {
			return al.Reject(al.Invalid)
		}
	}
	if key == ListKey {
		return nil
	}
	n, ok := in["name"].(string)
	if !ok || !allowedName(n) {
		return al.Reject(al.Denied)
	}
	if key == CreateKey || key == ReplaceKey {
		_, e := validateWrite(key, in)
		return e
	}
	return nil
}

// ValidateDisjointRoots is a trusted local host preflight, before either
// registry or project initialization. Lexical paths are not enough on
// case-insensitive filesystems. Compare each actual ancestor to the other
// existing root, in both directions, refusing any unreadable/changed chain.
// Like directory(), this assumes a stable owner-controlled filesystem:
// it is not a defense against a malicious concurrent same-UID rename.
func ValidateDisjointRoots(projectRoot, registryRoot string) error {
	a, e := directory(projectRoot, false)
	if e != nil {
		return e
	}
	b, e := directory(registryRoot, true)
	if e != nil {
		return e
	}
	walk := func(path string, other os.FileInfo) error {
		for q := path; ; q = filepath.Dir(q) {
			info, e := os.Lstat(q)
			if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || os.SameFile(info, other) {
				return al.Reject(al.Denied)
			}
			if filepath.Dir(q) == q {
				break
			}
		}
		return nil
	}
	if e = walk(projectRoot, b); e != nil {
		return e
	}
	if e = walk(registryRoot, a); e != nil {
		return e
	}
	// Repeat trusted-chain validation and root identities after the walk.
	x, e := directory(projectRoot, false)
	if e != nil || !os.SameFile(x, a) {
		return al.Reject(al.Denied)
	}
	y, e := directory(registryRoot, true)
	if e != nil || !os.SameFile(y, b) {
		return al.Reject(al.Denied)
	}
	return nil
}
