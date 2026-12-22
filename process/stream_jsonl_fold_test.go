package process

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestFoldPureJSONLBoundaries(t *testing.T) {
	var r al.Registry
	calls := 0
	var stop context.CancelFunc
	err := r.Register(al.Func{Descriptor: al.Spec{Name: "fixture.next", Version: "1.0.0", Inputs: al.Ports{"item": al.Object, "state": al.Object}, Output: al.Object, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			if stop != nil {
				stop()
			}
			if _, large := in["item"].(al.Inputs)["large"]; large {
				return al.Inputs{"x": strings.Repeat("x", MaxJSONLFoldStateBytes)}, nil
			}
			return in["item"], nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := (al.Compiler{Atoms: r.Snapshot()}).CompileJSON([]byte(`{"schema":1,"name":"fold","inputs":{"item":"object","state":"object"},"steps":[{"id":"next","use":"fixture.next@1.0.0","with":{"item":{"ref":"inputs.item"},"state":{"ref":"inputs.state"}}}],"outputs":{"state":{"ref":"steps.next"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	neverRead := streamReader(func([]byte) (int, error) { t.Fatal("unexpected read"); return 0, errors.New("read") })
	for _, tc := range []struct {
		pin, seed string
		code      al.Code
	}{
		{"wrong", "bad", al.Conflict}, {p.Hash(), `{"dup":1,"dup":2}`, al.Invalid}, {p.Hash(), "null", al.Invalid},
	} {
		if result, e := FoldPureJSONL(t.Context(), p, tc.pin, neverRead, []byte(tc.seed), 10); result != nil || !al.Is(e, tc.code) || calls != 0 {
			t.Fatalf("preflight %#v %v calls=%d", result, e, calls)
		}
	}
	for _, tc := range []struct {
		text         string
		limit, count int
		code         al.Code
	}{
		{"{}\ninvalid\n{}\n", 10, 1, al.Invalid}, {"{}\n{}\n", 1, 1, al.Limit},
		{"{\"large\":1}\n{}\n", 10, 1, al.Limit},
	} {
		calls = 0
		if result, e := FoldPureJSONL(t.Context(), p, p.Hash(), strings.NewReader(tc.text), []byte("{}"), tc.limit); result != nil || !al.Is(e, tc.code) || calls != tc.count {
			t.Fatalf("failure %#v %v calls=%d", result, e, calls)
		}
	}
	calls = 0
	wrapped := streamReader(func(b []byte) (int, error) { return copy(b, "{}"), errors.Join(io.EOF, errors.New("read ended")) })
	if result, e := FoldPureJSONL(t.Context(), p, p.Hash(), wrapped, []byte("{}"), 10); result != nil || !al.Is(e, al.Unavailable) || calls != 0 {
		t.Fatalf("wrapped EOF %#v %v calls=%d", result, e, calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	stop = cancel
	if result, e := FoldPureJSONL(ctx, p, p.Hash(), strings.NewReader("{}\n{}\n"), []byte("{}"), 10); result != nil || !al.Is(e, al.Canceled) || calls != 1 {
		t.Fatalf("cancel %#v %v calls=%d", result, e, calls)
	}
	stop = nil
	result, e := FoldPureJSONL(t.Context(), p, p.Hash(), strings.NewReader("{\"n\":-9223372036854775808}\r\n{\"n\":9223372036854775807}"), []byte("{}"), 2)
	if e != nil || result.Records != 2 || result.State["n"] != int64(9223372036854775807) {
		t.Fatalf("exact final %#v %v", result, e)
	}
	result, e = FoldPureJSONL(t.Context(), p, p.Hash(), strings.NewReader(""), []byte(`{"n":-9223372036854775808}`), 2)
	if e != nil || result.Records != 0 || result.State["n"] != int64(-9223372036854775808) {
		t.Fatalf("empty %#v %v", result, e)
	}
}
