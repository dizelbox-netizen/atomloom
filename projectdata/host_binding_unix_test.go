//go:build darwin || linux || freebsd

package projectdata

import (
	"bytes"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStorageStudioV2PhysicalDisjointRoots(t *testing.T) {
	base := projectRoot(t)
	mk := func(path string) {
		t.Helper()
		if e := os.Mkdir(path, 0700); e != nil {
			t.Fatal(e)
		}
	}
	outer := filepath.Join(base, "outer")
	mk(outer)
	inner := filepath.Join(outer, "inner")
	mk(inner)
	independent := filepath.Join(base, "separate")
	mk(independent)
	if e := ValidateDisjointRoots(outer, independent); e != nil {
		t.Fatal("disjoint", e)
	}
	for _, q := range [][2]string{{outer, outer}, {outer, inner}, {inner, outer}} {
		if e := ValidateDisjointRoots(q[0], q[1]); !al.Is(e, al.Denied) {
			t.Fatal("nested", q, e)
		}
	}
	t.Run("case-fold-actual-volume", func(t *testing.T) {
		alias := filepath.Join(base, strings.ToUpper(filepath.Base(outer)))
		a, e := os.Lstat(alias)
		if os.IsNotExist(e) {
			t.Skip("case-sensitive volume")
		}
		if e != nil {
			t.Fatal(e)
		}
		b, e := os.Lstat(outer)
		if e != nil || !os.SameFile(a, b) {
			t.Fatal("alias not exact physical root", e)
		}
		aliasedInner := filepath.Join(alias, "inner")
		if strings.HasPrefix(aliasedInner, outer+string(filepath.Separator)) {
			t.Fatal("not lexical counterexample")
		}
		for _, q := range [][2]string{{outer, aliasedInner}, {aliasedInner, outer}, {outer, alias}} {
			if e = ValidateDisjointRoots(q[0], q[1]); !al.Is(e, al.Denied) {
				t.Fatal("physical alias admitted", q, e)
			}
		}
	})
}

func TestStorageStudioV2DirectRegistryNestedAdmission(t *testing.T) {
	for _, registryOuter := range []bool{true, false} {
		for _, caseAlias := range []bool{false, true} {
			label := "project-outer"
			if registryOuter {
				label = "registry-outer"
			}
			if caseAlias {
				label += "-case-alias"
			}
			t.Run(label, func(t *testing.T) {
				base := projectRoot(t)
				outer := filepath.Join(base, "outer")
				if e := os.Mkdir(outer, 0700); e != nil {
					t.Fatal(e)
				}
				inner := filepath.Join(outer, "inner")
				if e := os.Mkdir(inner, 0700); e != nil {
					t.Fatal(e)
				}
				if caseAlias {
					alias := filepath.Join(base, "OUTER")
					a, e := os.Lstat(alias)
					if os.IsNotExist(e) {
						t.Skip("case-sensitive volume")
					}
					if e != nil {
						t.Fatal(e)
					}
					b, e := os.Lstat(outer)
					if e != nil || !os.SameFile(a, b) {
						t.Fatal(e)
					}
					inner = filepath.Join(alias, "inner")
				}
				projectRoot, regRoot := outer, inner
				if registryOuter {
					projectRoot, regRoot = inner, outer
				}
				p, e := Open(projectRoot, true)
				if e != nil {
					t.Fatal(e)
				}
				defer p.Close()
				r, e := OpenDurableRegistry(regRoot, true)
				if e != nil {
					t.Fatal(e)
				}
				defer r.Close()
				a := filepath.Join(regRoot, "storage-registry", "state.json")
				b := filepath.Join(projectRoot, "data", "state.json")
				before, e := os.ReadFile(a)
				if e != nil {
					t.Fatal(e)
				}
				old, e := os.ReadFile(b)
				if e != nil {
					t.Fatal(e)
				}
				if e = r.Register(t.Context(), "owner", "Nested", p); !al.Is(e, al.Denied) {
					t.Fatal("physical nested mount admitted", e)
				}
				after, e := os.ReadFile(a)
				if e != nil || !bytes.Equal(before, after) {
					t.Fatal("registry changed", e)
				}
				after, e = os.ReadFile(b)
				if e != nil || !bytes.Equal(old, after) {
					t.Fatal("project changed", e)
				}
				if x, e := r.List(t.Context(), "owner"); e != nil || len(x) != 0 {
					t.Fatal(x, e)
				}
			})
		}
	}
}
