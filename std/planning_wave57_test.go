package std

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func w57I(x int64) any { return x }
func w57A(xs ...any) []any {
	if xs == nil {
		return []any{}
	}
	return xs
}
func w57R(kv ...any) al.Inputs {
	r := al.Inputs{}
	for i := 0; i < len(kv); i += 2 {
		r[kv[i].(string)] = kv[i+1]
	}
	return r
}
func TestPlanningWave57Exact(t *testing.T) {
	i := w57I
	a := w57A
	r := w57R
	cases := []struct {
		fn       func(context.Context, al.Inputs) (any, error)
		in, want al.Inputs
	}{
		{w57Unrelated, r("durations", a(a(i(4), i(2)), a(i(3), nil), a(i(2), i(3)))), r("feasible", true, "makespan", "5", "assignment", a(i(1), i(0), i(0)), "loads", a("5", "2"))},
		{w57Release, r("start_tick", i(0), "jobs", a(r("release", i(0), "duration", i(4), "weight", i(1)), r("release", i(1), "duration", i(1), "weight", i(10)))), r("objective", "26", "order", a(i(1), i(0)), "schedule", a(r("job", i(1), "start", "1", "end", "2"), r("job", i(0), "start", "2", "end", "6")))},
		{w57NoWait, r("jobs", a(r("first", i(4), "second", i(1)), r("first", i(1), "second", i(4)))), r("makespan", "6", "order", a(i(1), i(0)), "schedule", a(r("job", i(1), "first_start", "0", "second_start", "1", "end", "5"), r("job", i(0), "first_start", "1", "second_start", "5", "end", "6")))},
		{w57Batch, r("capacity", i(3), "jobs", a(r("size", i(2), "duration", i(3), "weight", i(1)), r("size", i(1), "duration", i(1), "weight", i(5)))), r("feasible", true, "objective", "9", "batches", a(r("jobs", a(i(1)), "start", "0", "end", "1"), r("jobs", a(i(0)), "start", "1", "end", "4")))},
		{w57Project, r("deadline", i(5), "tasks", a(r("modes", a(r("duration", i(4), "cost", i(0)), r("duration", i(2), "cost", i(3)))), r("modes", a(r("duration", i(3), "cost", i(0)), r("duration", i(1), "cost", i(8))))), "arcs", a(r("from", i(0), "to", i(1)))), r("feasible", true, "cost", "3", "makespan", "5", "modes", a(i(1), i(0)), "schedule", a(r("task", i(0), "mode", i(1), "start", "0", "end", "2"), r("task", i(1), "mode", i(0), "start", "2", "end", "5")))},
		{w57Calendar, r("jobs", a(r("release", i(0), "deadline", i(7), "duration", i(4)), r("release", i(1), "deadline", i(3), "duration", i(1))), "availability", a(r("start", i(0), "end", i(2)), r("start", i(4), "end", i(7)))), r("feasible", true, "missed_job", nil, "segments", a(r("job", i(0), "start", i(0), "end", i(1)), r("job", i(1), "start", i(1), "end", i(2)), r("job", i(0), "start", i(4), "end", i(7))))},
		{w57Periodic, r("ticks", a(i(8), i(0), i(4), i(5)), "period", i(10), "k", i(2)), r("max_gap", i(5), "selected", a(i(0), i(5)))},
		{w57Continuity, r("availability", a(a(true, true), a(false, true), a(true, true)), "demand", a(i(1), i(1), i(1))), r("feasible", true, "switches", i(2), "assignments", a(a(i(1)), a(i(1)), a(i(1))))},
	}
	for _, c := range cases {
		got, e := c.fn(t.Context(), c.in)
		if e != nil || !reflect.DeepEqual(got, c.want) {
			t.Fatalf("input %#v got %#v want %#v err=%v", c.in, got, c.want, e)
		}
	}
}
func TestPlanningWave57ExtremesAndRefusals(t *testing.T) {
	i := w57I
	a := w57A
	r := w57R
	got, e := w57Unrelated(t.Context(), r("durations", a(a(i(math.MaxInt64)), a(i(math.MaxInt64)))))
	if e != nil || got.(al.Inputs)["makespan"] != "18446744073709551614" {
		t.Fatal(got, e)
	}
	got, e = w57Release(t.Context(), r("start_tick", i(math.MinInt64), "jobs", a(r("release", i(math.MaxInt64), "duration", i(math.MaxInt64), "weight", i(1)))))
	if e != nil || got.(al.Inputs)["objective"] != "27670116110564327422" {
		t.Fatal(got, e)
	}
	got, e = w57Calendar(t.Context(), r("jobs", a(r("release", i(math.MinInt64), "deadline", i(math.MaxInt64), "duration", i(math.MaxInt64))), "availability", a(r("start", i(math.MinInt64), "end", i(math.MaxInt64)))))
	if e != nil || !reflect.DeepEqual(got, r("feasible", true, "missed_job", nil, "segments", a(r("job", i(0), "start", i(math.MinInt64), "end", i(-1))))) {
		t.Fatal(got, e)
	}
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{w57Unrelated, r("durations", a(a(i(0)))), al.Invalid},
		{w57Release, r("start_tick", i(0), "jobs", a(r("release", i(0), "duration", i(1), "weight", i(0)))), al.Invalid},
		{w57NoWait, r("jobs", a(r("first", i(1), "second", i(-1)))), al.Invalid},
		{w57Batch, r("capacity", i(0), "jobs", a(r("size", i(1), "duration", i(1), "weight", i(1)))), al.Invalid},
		{w57Project, r("deadline", i(9), "tasks", a(r("modes", a(r("duration", i(1), "cost", i(1))))), "arcs", a(r("from", i(0), "to", i(0)))), al.Invalid},
		{w57Calendar, r("jobs", a(), "availability", a(r("start", i(0), "end", i(2)), r("start", i(1), "end", i(3)))), al.Invalid},
		{w57Periodic, r("ticks", a(i(0), i(0)), "period", i(1), "k", i(1)), al.Invalid},
		{w57Continuity, r("availability", a(a(true), a(false, true)), "demand", a(i(1), i(1))), al.Invalid},
	} {
		got, e := c.fn(t.Context(), c.in)
		if got != nil || !al.Is(e, c.code) {
			t.Fatal(c.in, got, e)
		}
	}
	for _, c := range []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{w57Unrelated, r("durations", a(a(nil)))},
		{w57Batch, r("capacity", i(1), "jobs", a(r("size", i(2), "duration", i(1), "weight", i(1))))},
		{w57Project, r("deadline", i(0), "tasks", a(r("modes", a(r("duration", i(1), "cost", i(0))))), "arcs", a())},
		{w57Continuity, r("availability", a(a(false)), "demand", a(i(1)))},
	} {
		got, e := c.fn(t.Context(), c.in)
		if e != nil || !reflect.DeepEqual(got, w57Infeasible()) {
			t.Fatal(c.in, got, e)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := w57Periodic(ctx, r("ticks", a(i(0)), "period", i(1), "k", i(1))); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}

// Independent small exhaustive assignments, with exact lexicographic tie
// witness. Uses only four input cells and direct placement, not pruning.
func TestPlanningWave57ExhaustiveAssignments(t *testing.T) {
	vals := []any{nil, int64(1), int64(2)}
	for code := 0; code < 81; code++ {
		x := code
		cells := make([]any, 4)
		for i := range cells {
			cells[i] = vals[x%3]
			x /= 3
		}
		input := al.Inputs{"durations": []any{cells[:2], cells[2:]}}
		best := int64(math.MaxInt64)
		var want any = w57Infeasible()
		for a := 0; a < 2; a++ {
			for b := 0; b < 2; b++ {
				p, pa := cells[a].(int64)
				q, pb := cells[2+b].(int64)
				if !pa || !pb {
					continue
				}
				loads := []int64{0, 0}
				loads[a] += p
				loads[b] += q
				peak := max(loads[0], loads[1])
				if peak < best {
					best = peak
					want = al.Inputs{"feasible": true, "makespan": fmt.Sprint(peak), "assignment": []any{int64(a), int64(b)}, "loads": []any{fmt.Sprint(loads[0]), fmt.Sprint(loads[1])}}
				}
			}
		}
		got, e := w57Unrelated(t.Context(), input)
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("case %d got %#v want %#v err %v", code, got, want, e)
		}
	}
}

// Independent per-tick brute feasibility: exactly two availability ticks,
// each idle or one released job. Compare outcome and actual witness lengths.
func TestPlanningWave57CalendarExhaustive(t *testing.T) {
	for ar := int64(0); ar < 2; ar++ {
		for br := int64(0); br < 2; br++ {
			for ad := int64(1); ad < 3; ad++ {
				for bd := int64(1); bd < 3; bd++ {
					releases := []int64{ar, br}
					durations := []int64{ad, bd}
					feasible := false
					for p := -1; p < 2; p++ {
						for q := -1; q < 2; q++ {
							counts := []int64{0, 0}
							valid := true
							for pos, k := range []int{p, q} {
								if k < 0 {
									continue
								}
								tick := int64(pos * 2)
								if tick < releases[k] {
									valid = false
								}
								counts[k]++
							}
							if valid && reflect.DeepEqual(counts, durations) {
								feasible = true
							}
						}
					}
					jobs := []any{al.Inputs{"release": ar, "deadline": int64(3), "duration": ad}, al.Inputs{"release": br, "deadline": int64(3), "duration": bd}}
					calendar := []any{al.Inputs{"start": int64(0), "end": int64(1)}, al.Inputs{"start": int64(2), "end": int64(3)}}
					got, e := w57Calendar(t.Context(), al.Inputs{"jobs": jobs, "availability": calendar})
					if e != nil || got.(al.Inputs)["feasible"] != feasible {
						t.Fatal(ar, br, ad, bd, got, e)
					}
					m := got.(al.Inputs)
					segs := m["segments"].([]any)
					if !feasible {
						if len(segs) != 0 || m["missed_job"] == nil {
							t.Fatal(got)
						}
						continue
					}
					counts := []int64{0, 0}
					last := int64(-1)
					for _, v := range segs {
						s := v.(al.Inputs)
						i := s["job"].(int64)
						a := s["start"].(int64)
						b := s["end"].(int64)
						if i < 0 || i > 1 || a < last || a < releases[i] || !(a == 0 && b == 1 || a == 2 && b == 3) {
							t.Fatal(got)
						}
						counts[i] += b - a
						last = b
					}
					if !reflect.DeepEqual(counts, durations) {
						t.Fatal(got)
					}
				}
			}
		}
	}
}
