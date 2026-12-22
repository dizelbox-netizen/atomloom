package std_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
)

// These synthetic operations measure catalog mechanics. They are deliberately
// not installed in the standard registry or counted as product atoms.
func syntheticAtoms(n int) []al.Func {
	atoms := make([]al.Func, n)
	for i := range atoms {
		atoms[i] = al.Func{
			Descriptor: al.Spec{
				Name:    fmt.Sprintf("scale.d%02d.operation_%04d", i/400, i/4),
				Version: fmt.Sprintf("1.%d.0", i%4),
				Inputs:  al.Ports{"value": al.Int, "label": al.String},
				Output:  al.Int,
				Effect:  al.Pure,
			},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				return in["value"], nil
			},
		}
	}
	return atoms
}

func registerSyntheticAtoms(tb testing.TB, r *al.Registry, atoms []al.Func) {
	tb.Helper()
	for _, atom := range atoms {
		if err := r.Register(atom); err != nil {
			tb.Fatal(err)
		}
	}
}

func syntheticHub(tb testing.TB, n int) *packs.Library {
	tb.Helper()
	const perPack = 250
	if n%perPack != 0 {
		tb.Fatal("fixture operation count must divide into whole packs")
	}
	lib := packs.New(al.Snapshot{})
	f := al.New("scale", al.Ports{"value": al.Int})
	f.Outputs["value"] = al.Ref("inputs.value")
	for i := range n / perPack {
		namespace := fmt.Sprintf("scale%d", i)
		ops := make(map[string]al.Formula, perPack)
		for j := range perPack {
			key := fmt.Sprintf("%s.select_%03d@1.%d.0", namespace, j/2, j%2)
			ops[key] = f
		}
		raw, err := json.Marshal(map[string]any{
			"schema": 1, "id": namespace + "@1.0.0", "operations": ops,
		})
		if err != nil {
			tb.Fatal(err)
		}
		if err = lib.Install(raw); err != nil {
			tb.Fatal(err)
		}
	}
	return lib
}

func TestRegistryAndHubAtFiveThousandVersions(t *testing.T) {
	const n = 5_000
	atoms := syntheticAtoms(n)
	var r al.Registry
	registerSyntheticAtoms(t, &r, atoms)
	s := r.Snapshot()
	entries := s.Catalog()
	if len(entries) != n {
		t.Fatalf("native count = %d; want %d", len(entries), n)
	}
	if !slices.IsSortedFunc(entries, func(a, b al.Spec) int {
		if a.Key() < b.Key() {
			return -1
		}
		if a.Key() > b.Key() {
			return 1
		}
		return 0
	}) {
		t.Fatal("native catalog not sorted by exact key")
	}
	for _, atom := range atoms {
		want := atom.Descriptor
		got, ok := s.Lookup(want.Key())
		if !ok || want.Key() != got.Key() || got.Inputs["value"] != al.Int || got.Output != al.Int {
			t.Fatalf("wrong version or ports for %q", want.Key())
		}
	}
	unpinned, missing := atoms[0].Descriptor.Name, atoms[0].Descriptor.Name+"@9.0.0"
	for _, key := range []string{unpinned, missing} {
		if _, ok := s.Lookup(key); ok {
			t.Fatalf("nonexistent key resolved: %q", key)
		}
	}
	if err := r.Register(atoms[1]); !al.Is(err, al.Conflict) {
		t.Fatalf("exact duplicate not rejected: %v", err)
	}
	got, _ := s.Lookup(atoms[0].Descriptor.Key())
	got.Inputs["value"] = al.String
	got, _ = s.Lookup(atoms[0].Descriptor.Key())
	if got.Inputs["value"] != al.Int {
		t.Fatal("lookup metadata mutation escaped snapshot")
	}

	lib := syntheticHub(t, n)
	if count := len(lib.Catalog()); count != n {
		t.Fatalf("packed count = %d; want %d", count, n)
	}
	q := packs.Query{Text: "SeLeCt_", Pack: "scale15@1.0.0", Version: "1.1.0"}
	results := lib.Search(q)
	if len(results) != 125 {
		t.Fatalf("search returned %d entries; want 125", len(results))
	}
	for j, match := range results {
		want := fmt.Sprintf("scale15.select_%03d@1.1.0", j)
		if match.Key != want || match.Pack != q.Pack || len(match.ManifestSHA256) != 64 {
			t.Fatalf("wrong search entry at %d", j)
		}
	}
	if _, ok := lib.Lookup("scale15.select_000@9.0.0"); ok {
		t.Fatal("packed lookup resolved nonexistent version")
	}
}

func BenchmarkVersionedRegistryScale(b *testing.B) {
	for _, n := range []int{5_000, 10_000} {
		b.Run(fmt.Sprintf("entries_%d", n), func(b *testing.B) {
			atoms := syntheticAtoms(n)
			var r al.Registry
			registerSyntheticAtoms(b, &r, atoms)
			snapshot := r.Snapshot()
			c := al.Compiler{Atoms: snapshot}
			keys := make([]string, n)
			for i, atom := range atoms {
				keys[i] = atom.Descriptor.Key()
			}
			miss := atoms[0].Descriptor.Name + "@9.0.0"
			b.Run("register", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					var fresh al.Registry
					registerSyntheticAtoms(b, &fresh, atoms)
				}
				b.ReportMetric(float64(n), "versions/op")
			})
			b.Run("lookup_mixed", func(b *testing.B) {
				b.ReportAllocs()
				i, nextHit := 0, 0
				for b.Loop() {
					key, want := miss, i%4 != 3
					if want {
						key = keys[nextHit%n]
						nextHit++
					}
					if _, ok := snapshot.Lookup(key); ok != want {
						b.Fatalf("unexpected lookup %q: %t", key, ok)
					}
					i++
				}
			})
			b.Run("compiler_catalog", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if got := len(c.Catalog().Atoms); got != n {
						b.Fatalf("catalog contains %d versions; want %d", got, n)
					}
				}
			})
			lib := syntheticHub(b, n)
			q := packs.Query{Text: "SeLeCt_", Pack: "scale15@1.0.0", Version: "1.1.0"}
			b.Run("hub_search", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if got := len(lib.Search(q)); got != 125 {
						b.Fatalf("search returned %d entries; want 125", got)
					}
				}
			})
		})
	}
}
