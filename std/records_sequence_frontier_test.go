package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func frontierTestRange(a, b int64) al.Inputs { return al.Inputs{"first": a, "last": b} }
func frontierTestState(a, b int64, next any, p ...any) al.Inputs {
	if p == nil {
		p = []any{}
	}
	return al.Inputs{"first": a, "last": b, "next": next, "pending": p}
}
func frontierTestSeen(v ...int64) []any {
	r := make([]any, len(v))
	for i, x := range v {
		r[i] = x
	}
	return r
}
func TestSequenceFrontierExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	state := frontierTestState(-4, 8, int64(-2), frontierTestRange(1, 3), frontierTestRange(5, 8))
	for _, tc := range []struct {
		seen          []any
		state         al.Inputs
		fresh, replay int64
	}{
		{frontierTestSeen(4, -2, 4, 1, -4), frontierTestState(-4, 8, int64(-1), frontierTestRange(1, 8)), 2, 3},
		{frontierTestSeen(-1, 0, 8), frontierTestState(-4, 8, nil), 2, 1},
		{frontierTestSeen(-1, 0, 8), frontierTestState(-4, 8, nil), 0, 3},
	} {
		got, e := c.Invoke(t.Context(), "records.advance_sequence_frontier_int@1.0.0", al.Inputs{"state": state, "seen": tc.seen}, al.Limits{})
		want := al.Inputs{"state": tc.state, "new_unique": tc.fresh, "already_seen": tc.replay}
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v %v want %#v", got, e, want)
		}
		state = tc.state
	}
	for _, tc := range []struct {
		state al.Inputs
		seen  []any
		want  al.Inputs
	}{
		{frontierTestState(math.MinInt64, math.MaxInt64, int64(math.MinInt64), frontierTestRange(math.MinInt64+1, math.MaxInt64)), frontierTestSeen(math.MinInt64), frontierTestState(math.MinInt64, math.MaxInt64, nil)},
		{frontierTestState(math.MinInt64, math.MaxInt64, int64(math.MaxInt64)), frontierTestSeen(math.MaxInt64), frontierTestState(math.MinInt64, math.MaxInt64, nil)},
		{frontierTestState(math.MaxInt64, math.MaxInt64, int64(math.MaxInt64)), frontierTestSeen(math.MaxInt64), frontierTestState(math.MaxInt64, math.MaxInt64, nil)},
	} {
		got, e := advanceSequenceFrontier(t.Context(), al.Inputs{"state": tc.state, "seen": tc.seen})
		want := al.Inputs{"state": tc.want, "new_unique": int64(1), "already_seen": int64(0)}
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("extreme got %#v %v", got, e)
		}
	}
}
func TestSequenceFrontierBounds(t *testing.T) {
	state := frontierTestState(0, 10000, int64(0))
	direct := func(s al.Inputs, seen []any) (any, error) {
		return advanceSequenceFrontier(t.Context(), al.Inputs{"state": s, "seen": seen})
	}
	reject := func(s al.Inputs, seen []any) {
		t.Helper()
		if got, e := direct(s, seen); e == nil || got != nil {
			t.Fatal("bad accepted")
		}
	}
	for _, bad := range []al.Inputs{
		frontierTestState(1, 0, int64(0)), frontierTestState(0, 5, int64(-1)), frontierTestState(0, 5, int64(6)),
		frontierTestState(0, 5, nil, frontierTestRange(1, 2)), frontierTestState(0, 5, int64(0), frontierTestRange(0, 1)),
		frontierTestState(0, 5, int64(0), frontierTestRange(4, 3)), frontierTestState(0, 5, int64(0), frontierTestRange(4, 6)),
		frontierTestState(0, 5, int64(0), frontierTestRange(1, 2), frontierTestRange(3, 4)),
		frontierTestState(0, 5, int64(0), frontierTestRange(1, 3), frontierTestRange(3, 5)),
		frontierTestState(0, 5, int64(0), frontierTestRange(4, 4), frontierTestRange(1, 1)),
	} {
		reject(bad, []any{})
	}
	for _, v := range []any{nil, "0", true, int64(-1), int64(10001), float64(0)} {
		reject(state, []any{int64(0), v})
	}
	seen := make([]any, 4097)
	for i := range seen {
		seen[i] = int64(0)
	}
	if v, e := direct(state, seen[:4096]); e != nil || v == nil {
		t.Fatalf("exact observation cap refused %v", e)
	}
	reject(state, seen)
	ranges := make([]any, 1025)
	fresh := make([]any, 1025)
	for i := range ranges {
		v := int64(2*i + 1)
		ranges[i] = frontierTestRange(v, v)
		fresh[i] = v
	}
	if v, e := direct(frontierTestState(0, 10000, int64(0), ranges[:1024]...), []any{}); e != nil || v == nil {
		t.Fatalf("exact pending cap refused %v", e)
	}
	reject(frontierTestState(0, 10000, int64(0), ranges...), []any{})
	reject(state, fresh)
	if v, e := direct(state, fresh[:1024]); e != nil || v == nil {
		t.Fatalf("exact compacted cap refused %v", e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := advanceSequenceFrontier(ctx, al.Inputs{"state": state, "seen": []any{}}); e == nil || got != nil {
		t.Fatal("canceled accepted")
	}
}
