package std

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func w81A(v ...any) []any {
	if v == nil {
		return []any{}
	}
	return v
}
func w81D(c string) string { return strings.Repeat(c, 64) }
func w81C(pre bool, cs ...any) al.Inputs {
	return al.Inputs{"allow_prerelease": pre, "any": w81A(w81A(cs...))}
}
func w81CmpTest(op, v string) al.Inputs    { return al.Inputs{"op": op, "version": v} }
func w81R(n string, c al.Inputs) al.Inputs { return al.Inputs{"name": n, "constraint": c} }
func w81P(n, v, d string, req ...any) al.Inputs {
	return al.Inputs{"name": n, "version": v, "digest": w81D(d), "requires": w81A(req...)}
}
func w81L(n, v, d string) al.Inputs { return al.Inputs{"name": n, "version": v, "digest": w81D(d)} }
func TestPackageWave81(t *testing.T) {
	a := w81A
	allc := w81C(false)
	one := w81C(false, w81CmpTest("=", "1.0.0"))
	two := w81C(false, w81CmpTest("=", "2.0.0"))
	repo := a(w81P("a", "2.0.0", "a", w81R("b", two)), w81P("a", "1.0.0", "b", w81R("b", one)), w81P("b", "1.0.0", "c"), w81P("b", "2.0.0", "d"))
	roots := a(w81R("a", allc))
	lock := a(w81L("a", "1.0.0", "b"), w81L("b", "1.0.0", "c"))
	for _, r := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		key  string
		want any
	}{
		{w81Filter, al.Inputs{"versions": a("1.0.0-beta", "1.0.0+z", "1.0.0+a", "2.0.0"), "constraint": one}, "matches", a(al.Inputs{"ordinal": int64(2), "version": "1.0.0+a"}, al.Inputs{"ordinal": int64(1), "version": "1.0.0+z"})},
		{w81Resolve, al.Inputs{"repository": repo, "roots": roots}, "lock", a(w81L("a", "2.0.0", "a"), w81L("b", "2.0.0", "d"))},
		{w81Audit, al.Inputs{"repository": repo, "roots": roots, "lock": lock}, "valid", true},
		{w81Churn, al.Inputs{"repository": repo, "roots": roots, "prior": lock}, "churn", int64(0)},
		{w81Core, al.Inputs{"repository": repo, "roots": a(w81R("a", one), w81R("a", two))}, "root_indices", a(int64(0), int64(1))},
		{w81Explain, al.Inputs{"repository": repo, "roots": roots, "lock": lock, "target": "b"}, "found", true},
		{w81Prune, al.Inputs{"repository": repo, "roots": a(w81R("b", one)), "lock": lock}, "removed", a(w81L("a", "1.0.0", "b"))},
		{w81Diff, al.Inputs{"before": a(w81L("a", "1.0.0", "b")), "after": a(w81L("a", "1.0.0", "c"))}, "changes", a(al.Inputs{"name": "a", "kind": "digest_changed", "before": w81L("a", "1.0.0", "b"), "after": w81L("a", "1.0.0", "c")})},
		{w81Build, al.Inputs{"tasks": a(al.Inputs{"name": "b", "recipe_sha256": w81D("a"), "input_digests": a(), "dependencies": a("a"), "cached_key": nil}, al.Inputs{"name": "a", "recipe_sha256": w81D("b"), "input_digests": a(), "dependencies": a(), "cached_key": nil})}, "rebuild", a("a", "b")},
		{w81Files, al.Inputs{"entries": a(al.Inputs{"package": "a", "path": "x", "kind": "file", "digest": w81D("a")}, al.Inputs{"package": "b", "path": "x/y", "kind": "directory"})}, "conflict_free", false},
		{w81Variant, al.Inputs{"os": "linux", "arch": "arm64", "features": a(), "variants": a(al.Inputs{"id": "a", "os": "linux", "arch": "arm64", "features": a(), "priority": int64(0), "digest": w81D("a")}, al.Inputs{"id": "b", "os": "linux", "arch": "arm64", "features": a(), "priority": int64(0), "digest": w81D("b")})}, "status", "ambiguous"},
	} {
		got, e := r.fn(t.Context(), r.in)
		if e != nil || !reflect.DeepEqual(got.(al.Inputs)[r.key], r.want) {
			t.Fatal(r.key, got, e, r.want)
		}
	}
	// All 16 combinations of two versions in two packages; root exact1, dependency exact2.
	for mask := 0; mask < 16; mask++ {
		repo := a()
		if mask&1 != 0 {
			repo = append(repo, w81P("a", "1.0.0", "a", w81R("b", two)))
		}
		if mask&2 != 0 {
			repo = append(repo, w81P("a", "2.0.0", "b"))
		}
		if mask&4 != 0 {
			repo = append(repo, w81P("b", "1.0.0", "c"))
		}
		if mask&8 != 0 {
			repo = append(repo, w81P("b", "2.0.0", "d"))
		}
		got, e := w81Resolve(t.Context(), al.Inputs{"repository": repo, "roots": a(w81R("a", one))})
		if e != nil || got.(al.Inputs)["satisfiable"] != (mask&9 == 9) {
			t.Fatal(mask, got, e)
		}
	}
	// Independent literal frame encoding and digest of a single build key.
	h := sha256.New()
	for _, s := range []string{"atomloom-build-key-v1", "a", w81D("a"), "inputs", w81D("b"), "dependencies"} {
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(len(s)))
		h.Write(b[:])
		h.Write([]byte(s))
	}
	want := hex.EncodeToString(h.Sum(nil))
	got, e := w81Build(t.Context(), al.Inputs{"tasks": a(al.Inputs{"name": "a", "recipe_sha256": w81D("a"), "input_digests": a(w81D("b")), "dependencies": a(), "cached_key": want})})
	if e != nil || !reflect.DeepEqual(got.(al.Inputs)["tasks"], a(al.Inputs{"name": "a", "key": want, "cached_key_matches": true})) {
		t.Fatal(got, e)
	}
	// Mutually dependent exact versions close; no actual install order asserted.
	cyc := a(w81P("a", "1.0.0", "a", w81R("b", one)), w81P("b", "1.0.0", "b", w81R("a", one)))
	got, e = w81Resolve(t.Context(), al.Inputs{"repository": cyc, "roots": a(w81R("a", one))})
	if e != nil || got.(al.Inputs)["satisfiable"] != true {
		t.Fatal(got, e)
	}
	for _, r := range []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{w81Filter, al.Inputs{"versions": a("1.0.0-01"), "constraint": allc}},
		{w81Resolve, al.Inputs{"repository": a(w81P("a", "1.0.0", "a"), w81P("a", "1.0.0", "b")), "roots": roots}},
		{w81Files, al.Inputs{"entries": a(al.Inputs{"package": "a", "path": "../x", "kind": "directory"})}},
		{w81Build, al.Inputs{"tasks": a(al.Inputs{"name": "a", "recipe_sha256": w81D("a"), "input_digests": a(), "dependencies": a("a"), "cached_key": nil})}},
	} {
		if _, e := r.fn(t.Context(), r.in); e == nil {
			t.Fatal("invalid admitted", r.in)
		}
	}
}
