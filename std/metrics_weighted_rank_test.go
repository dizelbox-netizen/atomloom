package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWeightedRank(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(samples, queries []any) (any, error) {
		return c.Invoke(context.Background(), "metrics.weighted_rank_int@1.0.0", al.Inputs{"samples": samples, "queries": queries}, al.Limits{})
	}
	s := func(v, w int64) al.Inputs { return al.Inputs{"value": v, "weight": w} }
	row := func(q, a, b, d, total int64) al.Inputs {
		return al.Inputs{"query": q, "below": a, "equal": b, "above": d, "total": total}
	}
	const lo, hi = math.MinInt64, math.MaxInt64
	samples := []any{s(hi, 4), s(-2, 2), s(0, 0), s(lo, 1), s(-2, 3)}
	queries := []any{int64(hi), int64(-2), int64(0), int64(lo), int64(-2)}
	want := []any{row(hi, 6, 4, 0, 10), row(-2, 1, 5, 4, 10), row(0, 6, 0, 4, 10), row(lo, 0, 1, 9, 10), row(-2, 1, 5, 4, 10)}
	if v, e := call(samples, queries); e != nil || !reflect.DeepEqual(v, want) {
		t.Fatal(v, e, want)
	}
	if v, e := call([]any{s(0, hi-1), s(0, 1), s(0, 0)}, []any{int64(-1), int64(0), int64(1)}); e != nil || !reflect.DeepEqual(v, []any{row(-1, 0, 0, hi, hi), row(0, 0, hi, 0, hi), row(1, hi, 0, 0, hi)}) {
		t.Fatal(v, e)
	}
	if v, e := call(samples, []any{}); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatal(v, e)
	}
	// Independent direct scan for unsorted small cohorts crossing many ties.
	wide := make([]any, 97)
	for i := range wide {
		wide[i] = s(int64((i*17)%13-6), int64((i*5)%11))
	}
	qList, oracle := []any{}, []any{}
	for q := int64(9); q >= -9; q-- {
		qList = append(qList, q)
		var below, equal, above int64
		for _, entry := range wide {
			p := entry.(al.Inputs)
			value, weight := p["value"].(int64), p["weight"].(int64)
			switch {
			case value < q:
				below += weight
			case value == q:
				equal += weight
			default:
				above += weight
			}
		}
		oracle = append(oracle, row(q, below, equal, above, below+equal+above))
	}
	if v, e := call(wide, qList); e != nil || !reflect.DeepEqual(v, oracle) {
		t.Fatal(v, e)
	}
	for _, bad := range []struct {
		samples, queries []any
		code             al.Code
	}{
		{[]any{}, queries, al.Invalid}, {[]any{s(1, 0)}, queries, al.Invalid},
		{[]any{s(lo, hi), s(hi, 1)}, queries, al.Invalid}, {[]any{s(1, -1)}, queries, al.Invalid},
		{[]any{al.Inputs{"value": int64(1), "weight": int64(1), "unexpected": true}}, queries, al.Invalid},
		{[]any{al.Inputs{"value": "1", "weight": int64(1)}}, queries, al.Invalid},
		{samples, []any{"0"}, al.Invalid},
		{make([]any, weightedRankSamples+1), queries, al.Invalid},
	} {
		if v, e := call(bad.samples, bad.queries); v != nil || !al.Is(e, bad.code) {
			t.Fatal(v, e, bad.code)
		}
	}
	tooMany := make([]any, weightedRankQueries+1)
	for i := range tooMany {
		tooMany[i] = int64(i)
	}
	if v, e := call(samples, tooMany); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	large := make([]any, weightedRankSamples+1)
	for i := range large {
		large[i] = s(0, 1)
	}
	if v, e := call(large, queries); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}
