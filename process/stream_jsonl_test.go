package process

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

type streamReader func([]byte) (int, error)

func (r streamReader) Read(b []byte) (int, error) { return r(b) }

type streamWriter func([]byte) (int, error)

func (w streamWriter) Write(b []byte) (int, error) { return w(b) }

func TestPureJSONLBoundaries(t *testing.T) {
	ctx := context.Background()
	var r al.Registry
	var calls int
	desc := al.Spec{Name: "fixture.number", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}
	h := func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }
	if e := r.Register(al.Func{Descriptor: desc, Apply: h}); e != nil {
		t.Fatal(e)
	}
	desc.Name, desc.Effect, desc.Capabilities = "fixture.read", al.Read, []string{"fixture.read"}
	if e := r.Register(al.Func{Descriptor: desc, Apply: h}); e != nil {
		t.Fatal(e)
	}
	compile := func(key string) *al.Plan {
		t.Helper()
		f := al.New("fixture", al.Ports{"n": al.Int})
		f.Outputs["n"] = f.Add("copy", key, al.Args{"n": al.Ref("inputs.n")})
		p, e := (al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}}).Compile(f)
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	p, effect := compile("fixture.number@1.0.0"), compile("fixture.read@1.0.0")
	never := streamReader(func([]byte) (int, error) { t.Fatal("forbidden stream read"); return 0, io.EOF })
	for _, tc := range []struct {
		plan *al.Plan
		pin  string
		code al.Code
	}{
		{p, "other", al.Conflict}, {effect, effect.Hash(), al.Denied},
	} {
		if e := RunPureJSONL(ctx, tc.plan, tc.pin, never, io.Discard, 2); !al.Is(e, tc.code) {
			t.Fatal(e)
		}
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if e := RunPureJSONL(cancelCtx, p, p.Hash(), never, io.Discard, 2); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
	var out bytes.Buffer
	frames := 0
	ordered := streamWriter(func(b []byte) (int, error) {
		frames++
		expected := min(frames, 2)
		if calls != expected {
			t.Fatal("next record executed before frame was written", calls, frames)
		}
		return out.Write(b)
	})
	src := "{\"n\":9223372036854775807}\r\n{\"n\":-9223372036854775808}"
	want := "{\"index\":0,\"outputs\":{\"n\":9223372036854775807},\"type\":\"record\"}\n" +
		"{\"index\":1,\"outputs\":{\"n\":-9223372036854775808},\"type\":\"record\"}\n{\"records\":2,\"type\":\"complete\"}\n"
	if e := RunPureJSONL(ctx, p, p.Hash(), strings.NewReader(src), ordered, 2); e != nil || out.String() != want {
		t.Fatal(out.String(), e)
	}
	for _, tc := range []struct {
		input string
		count int
		code  al.Code
		calls int
	}{
		{"", 2, "", 0},
		{"{\"n\":1}\n{\"n\":2,\"n\":3}\n{\"n\":3}\n", 4, al.Invalid, 1},
		{"{\"n\":1}\n{\"n\":2}\n", 1, al.Limit, 1},
		{strings.Repeat(" ", MaxJSONLLineBytes+1) + "\n", 2, al.Limit, 0},
		{"\n", 2, al.Invalid, 0}, {"{\"n\":true}\n", 2, al.Invalid, 0},
	} {
		calls = 0
		out.Reset()
		e := RunPureJSONL(ctx, p, p.Hash(), strings.NewReader(tc.input), &out, tc.count)
		if tc.code == "" {
			if e != nil || out.String() != "{\"records\":0,\"type\":\"complete\"}\n" {
				t.Fatal(out.String(), e)
			}
		} else if !al.Is(e, tc.code) || calls != tc.calls || strings.Contains(out.String(), "complete") {
			t.Fatal(out.String(), e, calls)
		}
	}
	calls = 0
	short := streamWriter(func([]byte) (int, error) { return 2, nil })
	if e := RunPureJSONL(ctx, p, p.Hash(), strings.NewReader(src), short, 2); !al.Is(e, al.Unavailable) || calls != 1 {
		t.Fatal(e, calls)
	}
	calls = 0
	out.Reset()
	wrappedEOF := streamReader(func(p []byte) (int, error) {
		return copy(p, []byte(`{"n":7}`)), fmt.Errorf("private truncation cause: %w", io.EOF)
	})
	if e := RunPureJSONL(ctx, p, p.Hash(), wrappedEOF, &out, 2); !al.Is(e, al.Unavailable) || out.Len() != 0 || calls != 0 || strings.Contains(e.Error(), "private truncation") {
		t.Fatal(out.String(), e, calls)
	}
	failing := streamReader(func([]byte) (int, error) { return 0, io.ErrUnexpectedEOF })
	if e := RunPureJSONL(ctx, p, p.Hash(), failing, io.Discard, 2); !al.Is(e, al.Unavailable) || calls != 0 {
		t.Fatal(e, calls)
	}
}
