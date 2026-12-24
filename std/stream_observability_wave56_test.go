package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"reflect"
	"testing"
)

func w56TestEvent(k string, t, v int64) al.Inputs {
	return al.Inputs{"kind": "event", "key": k, "at": t, "value": v}
}
func w56TestWater(t int64) al.Inputs { return al.Inputs{"kind": "watermark", "at": t} }
func w56TestSlo(at, total, failed int64) al.Inputs {
	return al.Inputs{"at": at, "total": total, "failed": failed}
}
func w56TestFrequency(k string, c int64) al.Inputs { return al.Inputs{"key": k, "count": c} }
func w56TestCount(k, c string) al.Inputs           { return al.Inputs{"key": k, "count": c} }
func TestStreamObservabilityWave56Exact(t *testing.T) {
	i := func(n int) int64 { return int64(n) }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	ev := []any{w56TestEvent("x", -1, 5), w56TestWater(0), w56TestEvent("x", -1, 7), w56TestWater(3), w56TestEvent("x", -1, 9)}
	sv := []any{w56TestEvent("x", 0, 1), w56TestEvent("x", 10, 2), w56TestWater(6), w56TestEvent("x", 5, 3), w56TestWater(18), w56TestEvent("x", 5, 7)}
	rows := []any{w56TestSlo(0, 10, 2), w56TestSlo(5, 10, 1)}
	freq := []any{w56TestFrequency("a", 3), w56TestFrequency("b", 2), w56TestFrequency("c", 1)}
	cm := al.Inputs{"width": i(2), "depth": i(2), "seed": "s", "total": "6", "counters": []any{[]any{"3", "3"}, []any{"2", "4"}}}
	mg := al.Inputs{"capacity": i(2), "total": "6", "decrements": "1", "counters": []any{w56TestCount("a", "2"), w56TestCount("b", "1")}}
	for _, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{w56Windows, al.Inputs{"events": ev, "origin": i(0), "width": i(10), "allowed_lateness": i(3)}, al.Inputs{"observations": []any{al.Inputs{"ordinal": i(0), "key": "x", "start": "-10", "end": "0", "state": "on_time"}, al.Inputs{"ordinal": i(2), "key": "x", "start": "-10", "end": "0", "state": "late_accepted"}, al.Inputs{"ordinal": i(4), "key": "x", "start": "-10", "end": "0", "state": "too_late"}}, "finalized": []any{al.Inputs{"key": "x", "start": "-10", "end": "0", "close_at": "3", "count": i(2), "sum": "12", "watermark_ordinal": i(3), "watermark": i(3)}}, "open": []any{}, "last_watermark": i(3)}},
		{w56Sessions, al.Inputs{"events": sv, "gap": i(5), "allowed_lateness": i(3)}, al.Inputs{"observations": []any{
			al.Inputs{"ordinal": i(0), "key": "x", "first": i(0), "last": i(0), "state": "on_time", "session_id": i(0), "merged_session_ids": []any{}},
			al.Inputs{"ordinal": i(1), "key": "x", "first": i(10), "last": i(10), "state": "on_time", "session_id": i(1), "merged_session_ids": []any{}},
			al.Inputs{"ordinal": i(3), "key": "x", "first": i(0), "last": i(10), "state": "late_accepted", "session_id": i(0), "merged_session_ids": []any{i(0), i(1)}},
			al.Inputs{"ordinal": i(5), "key": "x", "first": i(5), "last": i(5), "state": "too_late", "session_id": nil, "merged_session_ids": []any{}}},
			"finalized": []any{al.Inputs{"key": "x", "session_id": i(0), "first": i(0), "last": i(10), "close_at": "18", "count": i(3), "sum": "6", "watermark_ordinal": i(4), "watermark": i(18)}}, "open": []any{}, "last_watermark": i(18)}},
		{w56Burn, al.Inputs{"rows": rows, "evaluations": []any{i(5), i(-1)}, "width": i(5), "allowed_num": i(1), "allowed_den": i(20)}, []any{
			al.Inputs{"ordinal": i(0), "evaluation": i(5), "start_exclusive": "0", "total": "10", "failed": "1", "failure_ratio": rat("1", "10"), "burn_ratio": rat("2", "1"), "remaining_failure_budget": rat("-1", "2")},
			al.Inputs{"ordinal": i(1), "evaluation": i(-1), "start_exclusive": "-6", "total": "0", "failed": "0", "failure_ratio": nil, "burn_ratio": nil, "remaining_failure_budget": rat("0", "1")}}},
		{w56Top, al.Inputs{"rows": []any{al.Inputs{"at": i(0), "key": "z", "count": i(9)}, al.Inputs{"at": i(5), "key": "b", "count": i(2)}, al.Inputs{"at": i(3), "key": "a", "count": i(2)}}, "evaluations": []any{i(5)}, "width": i(5), "k": i(1)}, []any{al.Inputs{"ordinal": i(0), "evaluation": i(5), "start_exclusive": "0", "distinct": i(2), "total": "4", "top": []any{w56TestCount("a", "2")}}}},
		{w56CMBuild, al.Inputs{"rows": freq, "width": i(2), "depth": i(2), "seed": "s"}, cm},
		{w56CMQuery, al.Inputs{"sketch": cm, "keys": []any{"a", "b", "c"}}, []any{al.Inputs{"ordinal": i(0), "key": "a", "estimate": "3"}, al.Inputs{"ordinal": i(1), "key": "b", "estimate": "2"}, al.Inputs{"ordinal": i(2), "key": "c", "estimate": "3"}}},
		{w56MGBuild, al.Inputs{"rows": freq, "capacity": i(2)}, mg},
	} {
		got, e := tt.fn(t.Context(), tt.in)
		if e != nil || !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("in=%#v got=%#v want=%#v error=%v", tt.in, got, tt.want, e)
		}
	}
	a, e := w56CMBuild(t.Context(), al.Inputs{"rows": freq[:2], "width": i(2), "depth": i(2), "seed": "s"})
	if e != nil {
		t.Fatal(e)
	}
	b, e := w56CMBuild(t.Context(), al.Inputs{"rows": freq[2:], "width": i(2), "depth": i(2), "seed": "s"})
	if e != nil {
		t.Fatal(e)
	}
	got, e := w56CMMerge(t.Context(), al.Inputs{"left": a, "right": b})
	if e != nil || !reflect.DeepEqual(got, cm) {
		t.Fatal(got, e)
	}
	a, e = w56MGBuild(t.Context(), al.Inputs{"rows": freq[:2], "capacity": i(2)})
	if e != nil {
		t.Fatal(e)
	}
	b, e = w56MGBuild(t.Context(), al.Inputs{"rows": freq[2:], "capacity": i(2)})
	if e != nil {
		t.Fatal(e)
	}
	got, e = w56MGMerge(t.Context(), al.Inputs{"left": a, "right": b})
	if e != nil || !reflect.DeepEqual(got, mg) {
		t.Fatal(got, e)
	}
	rules := []any{al.Inputs{"id": "hit", "short_width": i(5), "long_width": i(10), "threshold_num": i(2), "threshold_den": i(1), "minimum_total": i(10)},
		al.Inputs{"id": "no-data", "short_width": i(5), "long_width": i(10), "threshold_num": i(2), "threshold_den": i(1), "minimum_total": i(11)}}
	got, e = w56MultiBurn(t.Context(), al.Inputs{"rows": rows, "evaluations": []any{i(5)}, "rules": rules, "allowed_num": i(1), "allowed_den": i(20)})
	if e != nil {
		t.Fatal(e)
	}
	out := got.([]any)
	if out[0].(al.Inputs)["active"] != true || out[1].(al.Inputs)["state"] != "insufficient" || out[1].(al.Inputs)["active"] != nil {
		t.Fatal(got)
	}
	// Min/Max widened time/count evidence cannot wrap.
	got, e = w56Burn(t.Context(), al.Inputs{"rows": []any{w56TestSlo(math.MinInt64, math.MaxInt64, math.MaxInt64), w56TestSlo(math.MinInt64, math.MaxInt64, 0)}, "evaluations": []any{int64(math.MinInt64)}, "width": i(1), "allowed_num": i(1), "allowed_den": i(2)})
	if e != nil {
		t.Fatal(e)
	}
	x := got.([]any)[0].(al.Inputs)
	if x["start_exclusive"] != "-9223372036854775809" || x["total"] != "18446744073709551614" || !reflect.DeepEqual(x["burn_ratio"], rat("1", "1")) {
		t.Fatal(got)
	}
}
func TestStreamObservabilityWave56BoundaryEvidence(t *testing.T) {
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	ev := []any{w56TestEvent("x", lo, 1), w56TestWater(lo + 1), w56TestEvent("x", lo, 99), w56TestEvent("x", hi, 2), w56TestWater(hi)}
	got, e := w56Windows(t.Context(), al.Inputs{"events": ev, "origin": lo, "width": int64(1), "allowed_lateness": int64(0)})
	if e != nil {
		t.Fatal(e)
	}
	m := got.(al.Inputs)
	obs := m["observations"].([]any)
	if obs[1].(al.Inputs)["state"] != "too_late" || m["open"].([]any)[0].(al.Inputs)["end"] != "9223372036854775808" {
		t.Fatal(m)
	}
	ev = []any{w56TestEvent("x", lo, 1), w56TestWater(lo), w56TestEvent("x", lo, 99), w56TestEvent("x", hi, 2), w56TestWater(hi), w56TestEvent("x", hi, 99)}
	got, e = w56Sessions(t.Context(), al.Inputs{"events": ev, "gap": int64(0), "allowed_lateness": int64(0)})
	if e != nil {
		t.Fatal(e)
	}
	m = got.(al.Inputs)
	obs = m["observations"].([]any)
	closed := m["finalized"].([]any)
	if len(closed) != 2 || len(m["open"].([]any)) != 0 || obs[1].(al.Inputs)["state"] != "too_late" || obs[3].(al.Inputs)["state"] != "too_late" || closed[0].(al.Inputs)["session_id"] != int64(0) || closed[1].(al.Inputs)["session_id"] != int64(3) {
		t.Fatal(m)
	}
	rules := []any{al.Inputs{"id": "equal", "short_width": int64(1), "long_width": hi, "threshold_num": int64(2), "threshold_den": int64(1), "minimum_total": hi}, al.Inputs{"id": "above", "short_width": int64(1), "long_width": hi, "threshold_num": int64(3), "threshold_den": int64(1), "minimum_total": hi}}
	got, e = w56MultiBurn(t.Context(), al.Inputs{"rows": []any{w56TestSlo(lo, hi, hi)}, "evaluations": []any{lo}, "rules": rules, "allowed_num": int64(1), "allowed_den": int64(2)})
	if e != nil {
		t.Fatal(e)
	}
	out := got.([]any)
	if out[0].(al.Inputs)["active"] != true || out[1].(al.Inputs)["active"] != false {
		t.Fatal(got)
	}
}

func TestStreamObservabilityWave56WeightedMGExhaustive(t *testing.T) {
	// Exhaust all length-5 streams over three keys with weights 1 or 2.
	// Compare weighted candidate algorithm with literal unit-event elimination,
	// and check the count bound/mass invariant against exact frequencies.
	for code := 0; code < 7776; code++ {
		x := code
		rows := []any{}
		exact := map[string]int64{}
		unit := map[string]int64{}
		debt, total := int64(0), int64(0)
		for j := 0; j < 5; j++ {
			v := x % 6
			x /= 6
			key := []string{"a", "b", "c"}[v/2]
			weight := int64(v%2 + 1)
			rows = append(rows, w56TestFrequency(key, weight))
			exact[key] += weight
			total += weight
			for z := int64(0); z < weight; z++ {
				if unit[key] > 0 || len(unit) < 2 {
					unit[key]++
				} else {
					debt++
					for k, n := range unit {
						if n == 1 {
							delete(unit, k)
						} else {
							unit[k] = n - 1
						}
					}
				}
			}
		}
		got, e := w56MGBuild(t.Context(), al.Inputs{"rows": rows, "capacity": int64(2)})
		if e != nil {
			t.Fatal(e)
		}
		s, e := w56MGParse(t.Context(), got)
		if e != nil || s.total.Int64() != total || s.debt.Int64() != debt || len(s.counts) != len(unit) {
			t.Fatal(code, got, e)
		}
		for k, n := range exact {
			c := int64(0)
			if s.counts[k] != nil {
				c = s.counts[k].Int64()
			}
			if c != unit[k] || c > n || n > c+debt {
				t.Fatal(code, k, c, n, debt)
			}
		}
		// Merge two independently summarized partitions and verify both honest
		// count bounds and total conservation (MG residuals can depend on order).
		a, e := w56MGBuild(t.Context(), al.Inputs{"rows": rows[:2], "capacity": int64(2)})
		if e != nil {
			t.Fatal(e)
		}
		b, e := w56MGBuild(t.Context(), al.Inputs{"rows": rows[2:], "capacity": int64(2)})
		if e != nil {
			t.Fatal(e)
		}
		m, e := w56MGMerge(t.Context(), al.Inputs{"left": a, "right": b})
		if e != nil {
			t.Fatal(e)
		}
		merged, e := w56MGParse(t.Context(), m)
		if e != nil {
			t.Fatal(e)
		}
		if merged.total.Int64() != total {
			t.Fatal(code, m)
		}
		for k, n := range exact {
			c := new(big.Int)
			if merged.counts[k] != nil {
				c.Set(merged.counts[k])
			}
			if c.Cmp(w56N(n)) > 0 || new(big.Int).Add(c, &merged.debt).Cmp(w56N(n)) < 0 {
				t.Fatal(code, k, m, n)
			}
		}
	}
}
func TestStreamObservabilityWave56Refusals(t *testing.T) {
	i := func(n int) int64 { return int64(n) }
	for _, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{w56Windows, al.Inputs{"events": []any{w56TestWater(2), w56TestWater(1)}, "origin": i(0), "width": i(2), "allowed_lateness": i(0)}, al.Invalid},
		{w56Windows, al.Inputs{"events": []any{}, "origin": i(0), "width": i(0), "allowed_lateness": i(0)}, al.Invalid},
		{w56Sessions, al.Inputs{"events": []any{}, "gap": i(-1), "allowed_lateness": i(0)}, al.Invalid},
		{w56Burn, al.Inputs{"rows": []any{w56TestSlo(0, 1, 2)}, "evaluations": []any{}, "width": i(1), "allowed_num": i(1), "allowed_den": i(2)}, al.Invalid},
		{w56Burn, al.Inputs{"rows": []any{}, "evaluations": []any{i(0)}, "width": i(1), "allowed_num": i(0), "allowed_den": i(2)}, al.Invalid},
		{w56MultiBurn, al.Inputs{"rows": []any{}, "evaluations": []any{}, "rules": []any{al.Inputs{"id": "x", "short_width": i(2), "long_width": i(1), "threshold_num": i(1), "threshold_den": i(1), "minimum_total": i(1)}}, "allowed_num": i(1), "allowed_den": i(2)}, al.Invalid},
		{w56Top, al.Inputs{"rows": []any{}, "evaluations": []any{}, "width": i(1), "k": i(33)}, al.Limit},
		{w56CMBuild, al.Inputs{"rows": []any{w56TestFrequency("x", -1)}, "width": i(2), "depth": i(2), "seed": "s"}, al.Invalid},
		{w56CMQuery, al.Inputs{"sketch": al.Inputs{"width": i(2), "depth": i(1), "seed": "s", "total": "1", "counters": []any{[]any{"0", "0"}}}, "keys": []any{"x"}}, al.Invalid},
		{w56CMMerge, al.Inputs{"left": al.Inputs{}, "right": al.Inputs{}}, al.Invalid},
		{w56MGBuild, al.Inputs{"rows": []any{}, "capacity": i(129)}, al.Limit},
		{w56MGMerge, al.Inputs{"left": al.Inputs{"capacity": i(2), "total": "2", "decrements": "1", "counters": []any{}}, "right": al.Inputs{"capacity": i(2), "total": "0", "decrements": "0", "counters": []any{}}}, al.Invalid},
	} {
		got, e := tt.fn(t.Context(), tt.in)
		if got != nil || !al.Is(e, tt.code) {
			t.Fatal(tt.in, got, e, tt.code)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := w56Events(ctx, []any{w56TestWater(1)}); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
}
