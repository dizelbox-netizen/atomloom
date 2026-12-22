package std

import (
	"context"
	"maps"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestArraySequenceAtoms(t *testing.T) {
	var r al.Registry
	if e := registerArraySequence(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "array."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	before := []any{"unchanged", nil, "old", al.Inputs{"n": int64(math.MaxInt64)}}
	after := []any{"unchanged", false, "new", int64(math.MinInt64), al.Inputs{"n": int64(math.MaxInt64)}}
	diff := func(a, b []any) (al.Inputs, error) {
		got, e := call("splice_diff", al.Inputs{"before": a, "after": b})
		if e != nil {
			return nil, e
		}
		return got.(al.Inputs), nil
	}
	apply := func(base []any, patch al.Inputs) (any, error) {
		return call("splice_apply", al.Inputs{"base": base, "patch": patch})
	}
	patch, e := diff(before, after)
	if e != nil || patch["index"] != int64(1) || !reflect.DeepEqual(patch["remove"], []any{nil, "old"}) || !reflect.DeepEqual(patch["insert"], []any{false, "new", int64(math.MinInt64)}) {
		t.Fatal(patch, e)
	}
	got, e := apply(before, patch)
	if e != nil || !reflect.DeepEqual(got, after) {
		t.Fatal(got, e)
	}
	reverse, e := call("splice_invert", al.Inputs{"patch": patch})
	if e != nil {
		t.Fatal(e)
	}
	got, e = apply(after, reverse.(al.Inputs))
	if e != nil || !reflect.DeepEqual(got, before) {
		t.Fatal(got, e)
	}
	redo, e := call("splice_invert", al.Inputs{"patch": reverse})
	if e != nil || !reflect.DeepEqual(redo, patch) {
		t.Fatal(redo, e)
	}
	if _, e = apply([]any{"changed outside removed portion", nil, "old", al.Inputs{"n": int64(math.MaxInt64)}}, patch); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	for _, change := range []struct {
		key   string
		value any
		code  al.Code
	}{
		{"remove", []any{nil, "tampered"}, al.Conflict},
		{"insert", []any{"tampered"}, al.Conflict},
		{"index", int64(4097), al.Limit},
		{"index", int64(-1), al.Invalid},
		{"remove", nil, al.Invalid},
		{"index", "1", al.Invalid},
		{"unknown", true, al.Invalid},
		{"after_sha256", strings.ToUpper(patch["after_sha256"].(string)), al.Invalid},
	} {
		bad := maps.Clone(patch)
		bad[change.key] = change.value
		if v, e := apply(before, bad); v != nil || !al.Is(e, change.code) {
			t.Fatal(change.key, v, e)
		}
	}
	nop, e := diff(before, before)
	if e != nil || nop["index"] != int64(len(before)) || !reflect.DeepEqual(nop["insert"], []any{}) {
		t.Fatal(nop, e)
	}
	emptyPatch, e := diff([]any{}, after)
	if e != nil || emptyPatch["index"] != int64(0) {
		t.Fatal(emptyPatch, e)
	}
	if got, e := apply([]any{}, emptyPatch); e != nil || !reflect.DeepEqual(got, after) {
		t.Fatal(got, e)
	}
	over := make([]any, sequenceMaxItems+1)
	if _, e := diff(over, []any{}); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
	if _, e := diff([]any{strings.Repeat("a", sequenceMaxBytes/2+1)}, []any{strings.Repeat("b", sequenceMaxBytes/2+1)}); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
	if before[1] != nil || before[2] != "old" || after[1] != false {
		t.Fatal("mutated input")
	}
}

func TestArraySequenceRepeatedValuesRoundTrip(t *testing.T) {
	values := [][]any{{}, {"a"}, {"b"}, {"a", "a"}, {"a", "b"}, {"b", "a"}, {"b", "b"}, {"a", "a", "a"}, {"a", "b", "a"}, {"b", "a", "b"}}
	for _, before := range values {
		for _, after := range values {
			raw, e := arraySequenceDiff(al.Inputs{"before": before, "after": after})
			if e != nil {
				t.Fatal(before, after, e)
			}
			patch := raw.(al.Inputs)
			got, e := arraySequenceApply(al.Inputs{"base": before, "patch": patch})
			if e != nil || !reflect.DeepEqual(got, after) {
				t.Fatal(before, after, got, e)
			}
		}
	}
}
