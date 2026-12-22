package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRecordMultisetDiff(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	run := func(before, after []any) (any, error) {
		return c.Invoke(context.Background(), "records.multiset_diff@1.0.0", al.Inputs{"before": before, "after": after}, al.Limits{Bytes: 4 << 20})
	}
	a := al.Inputs{"n": int64(9223372036854775807), "value": nil}
	reordered := al.Inputs{"value": nil, "n": int64(9223372036854775807)}
	absent := al.Inputs{"n": int64(9223372036854775807)}
	near := al.Inputs{"n": int64(9223372036854775806), "value": nil}
	arr := al.Inputs{"value": []any{int64(1), nil}}
	rev := al.Inputs{"value": []any{nil, int64(1)}}
	count := func(v al.Inputs, a, b int64) al.Inputs {
		return al.Inputs{"row": v, "before": a, "after": b, "delta": b - a}
	}
	before := []any{a, reordered, absent, arr, arr}
	after := []any{rev, a, absent, near, near}
	want := []any{count(a, 2, 1), count(arr, 2, 0), count(rev, 0, 1), count(near, 0, 2)}
	if got, e := run(before, after); e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	if got, e := run([]any{a, arr}, []any{arr, reordered}); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	bigRow := al.Inputs{"a": strings.Repeat("x", 600<<10)}
	if got, e := run([]any{bigRow}, []any{bigRow}); got != nil || !al.Is(e, al.Limit) {
		t.Fatal(got, e)
	}
}
