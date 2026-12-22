package textdsl_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// Deliberately narrower than the product parser's limit. This property run
// does not measure the limit or try to execute a plan or invoke an atom.
const fuzzTextBytes = 8 << 10

func fuzzTextCompiler(f *testing.F) al.Compiler {
	f.Helper()
	reg := std.Registry()
	if err := webdata.Register(reg); err != nil {
		f.Fatal(err)
	}
	return al.Compiler{Atoms: reg.Snapshot()}
}
func fuzzFixtures(f *testing.F, examples ...string) [][]byte {
	f.Helper()
	var seeds [][]byte
	for _, example := range examples {
		body, err := os.ReadFile(filepath.Join("..", "examples", example, "flow.loom"))
		if err != nil {
			f.Fatalf("cannot read curated public seed %s", example)
		}
		if len(body) > fuzzTextBytes {
			f.Fatalf("curated seed exceeds the harness cap: %s", example)
		}
		seeds = append(seeds, body)
		f.Add(body)
	}
	return seeds
}

func FuzzTextFormula(f *testing.F) {
	c := fuzzTextCompiler(f)
	seeds := fuzzFixtures(f, "text-capacity", "ini-literal-interchange", "geojson-point-collection-filter")
	seeds = append(seeds, []byte("loom 1; formula io; input x: int64; output y = $inputs.x;"))
	f.Add(seeds[len(seeds)-1])
	f.Add([]byte(""))
	f.Add([]byte("loom 1; formula incomplete;"))
	f.Add([]byte("loom 1; formula comment; # комментарий\n"))
	for _, raw := range seeds {
		if _, err := textdsl.CompileWorkflowDocument(raw, c); err != nil {
			f.Fatal("curated flat seed does not compile")
		}
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > fuzzTextBytes {
			return
		}
		first, err := textdsl.Parse(raw)
		p1, e1 := textdsl.CompileWorkflowDocument(raw, c)
		p2, e2 := textdsl.CompileWorkflowDocument(bytes.Clone(raw), c)
		checkTextPlans(t, p1, e1, p2, e2)
		// CompileWorkflowDocument also accepts bundle/JSON. The flat-only
		// cross-transport invariant applies exactly when Parse accepts.
		if err != nil || e1 != nil {
			return
		}
		// Compare the text parser's accepted AST through the public JSON path.
		portable, e := json.Marshal(first)
		if e != nil {
			t.Fatal("accepted flat AST could not be serialized")
		}
		p3, e3 := textdsl.CompileWorkflowDocument(portable, c)
		checkTextPlans(t, p1, nil, p3, e3)
	})
}

func FuzzTextBundle(f *testing.F) {
	c := fuzzTextCompiler(f)
	seeds := fuzzFixtures(f, "text-filter", "calendar-utc-overlaps")
	seeds = append(seeds, []byte("loom bundle 1; entry { loom 1; formula i; input x: int64; output y = $inputs.x; }"))
	f.Add(seeds[len(seeds)-1])
	f.Add([]byte("loom bundle 1;"))
	f.Add([]byte("loom bundle 1; entry { # закрытие\n }"))
	for _, raw := range seeds {
		b, err := textdsl.ParseBundle(raw)
		if err != nil {
			f.Fatal("curated bundle seed is not a bundle")
		}
		if _, err = b.Compile(c); err != nil {
			f.Fatal("curated bundle seed does not compile")
		}
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > fuzzTextBytes {
			return
		}
		b, err := textdsl.ParseBundle(raw)
		other, again := textdsl.ParseBundle(bytes.Clone(raw))
		if (err == nil) != (again == nil) {
			t.Fatal("bundle parse acceptance changed")
		}
		if err != nil {
			return
		}
		for _, body := range b.Declarations {
			if body.Start < 0 || body.End <= body.Start || body.End > len(raw) {
				t.Fatal("invalid declaration byte span")
			}
			if _, e := textdsl.Parse(raw[body.Start:body.End]); e != nil {
				t.Fatal("accepted declaration span does not parse")
			}
		}
		p1, e1 := b.Compile(c)
		p2, e2 := other.Compile(c)
		checkTextPlans(t, p1, e1, p2, e2)
		if e1 != nil {
			return
		}
		portable, e := json.Marshal(b.JSONDocument(p1))
		if e != nil {
			t.Fatal("accepted bundle could not be serialized")
		}
		p3, e3 := textdsl.CompileWorkflowDocument(portable, c)
		checkTextPlans(t, p1, nil, p3, e3)
	})
}

func checkTextPlans(t *testing.T, a *al.Plan, ae error, b *al.Plan, be error) {
	t.Helper()
	if (ae == nil) != (be == nil) {
		t.Fatal("compile acceptance changed")
	}
	if ae != nil {
		return
	}
	if a.Hash() != b.Hash() || !bytes.Equal(a.Canonical(), b.Canonical()) {
		t.Fatal("accepted plan identity changed")
	}
}
