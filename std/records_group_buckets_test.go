package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestAssignGroupBuckets(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(rows []any, ns string, n int64) (any, error) {
		return c.Invoke(t.Context(), "records.assign_group_buckets@1.0.0", al.Inputs{"rows": rows, "field": "subject", "namespace": ns, "bucket_count": n}, al.Limits{})
	}
	row := func(s any) any { return al.Inputs{"subject": s, "private": "not returned"} }
	input := []any{row("β"), row("A"), row("β"), row("a\x00"), row("a")}
	got, e := call(input, "test", 7)
	if e != nil {
		t.Fatal(e)
	}
	want := []any{
		al.Inputs{"group": "A", "bucket": int64(0), "count": int64(1)},
		al.Inputs{"group": "a", "bucket": int64(2), "count": int64(1)},
		al.Inputs{"group": "a\x00", "bucket": int64(2), "count": int64(1)},
		al.Inputs{"group": "β", "bucket": int64(4), "count": int64(2)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got, want)
	}
	reversed := []any{input[4], input[3], input[2], input[1], input[0]}
	if g, e := call(reversed, "test", 7); e != nil || !reflect.DeepEqual(g, want) {
		t.Fatal(g, e)
	}
	more := append(reversed, row("β"), row("z"))
	g, e := call(more, "test", 7)
	if e != nil {
		t.Fatal(e)
	}
	m := map[string]al.Inputs{}
	for _, x := range g.([]any) {
		v := x.(al.Inputs)
		m[v["group"].(string)] = v
	}
	for _, x := range want {
		v := x.(al.Inputs)
		if m[v["group"].(string)]["bucket"] != v["bucket"] {
			t.Fatal("unstable assignment")
		}
	}
	if m["β"]["count"] != int64(3) {
		t.Fatal(m)
	}
	if g, e := call([]any{}, "test", 7); e != nil || !reflect.DeepEqual(g, []any{}) {
		t.Fatal(g, e)
	}
	for _, v := range []any{"", nil, int64(1), true, "\uFFFD", strings.Repeat("x", 129)} {
		g, e := call([]any{row(v)}, "test", 7)
		if e == nil || g != nil {
			t.Fatal("invalid accepted", v, g)
		}
	}
	for _, n := range []int64{1, 129, 0, -1} {
		if g, e := call(input, "test", n); e == nil || g != nil {
			t.Fatal(g, e)
		}
	}
	for _, ns := range []string{"", "\uFFFD", strings.Repeat("x", 257)} {
		if g, e := call(input, ns, 7); e == nil || g != nil {
			t.Fatal(g, e)
		}
	}
	if g, e := call([]any{al.Inputs{}}, "test", 7); e == nil || g != nil {
		t.Fatal(g, e)
	}
	many := make([]any, groupBucketRows)
	for i := range many {
		many[i] = row(fmt.Sprintf("%04d", i%groupBucketGroups))
	}
	if g, e := call(many, "test", 128); e != nil || len(g.([]any)) != groupBucketGroups {
		t.Fatal(e)
	}
	if g, e := call(append(many, row("z")), "test", 128); !al.Is(e, al.Limit) || g != nil {
		t.Fatal(e)
	}
	for i := range many {
		many[i] = row(fmt.Sprintf("%04d", i))
	}
	if g, e := call(many, "test", 128); !al.Is(e, al.Limit) || g != nil {
		t.Fatal(e)
	}
	// Expanded JSON escaping must respect output cap, without returning a partial mapping.
	for i := range many[:groupBucketGroups] {
		many[i] = row(fmt.Sprintf("%04d", i) + strings.Repeat("\x00", 124))
	}
	if g, e := assignGroupBuckets(t.Context(), al.Inputs{"rows": many[:groupBucketGroups], "field": "subject", "namespace": "test", "bucket_count": int64(128)}); !al.Is(e, al.Limit) || g != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if g, e := assignGroupBuckets(ctx, al.Inputs{"rows": input, "field": "subject", "namespace": "test", "bucket_count": int64(7)}); !al.Is(e, al.Canceled) || g != nil {
		t.Fatal(g, e)
	}
}
