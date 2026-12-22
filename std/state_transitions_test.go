package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStateTransitionAtoms(t *testing.T) {
	var r al.Registry
	if e := registerStateTransitions(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, start, end int64, initial string, events, allowed []any) (any, error) {
		in := al.Inputs{"start": start, "end": end, "initial": initial, "events": events}
		if op == "transition_violations" {
			in["allowed"] = allowed
		}
		return c.Invoke(context.Background(), "state."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	event := func(t int64, state string) al.Inputs { return al.Inputs{"time": t, "state": state} }
	edge := func(a, b string) al.Inputs { return al.Inputs{"from": a, "to": b} }
	violation := func(t int64, a, b string) al.Inputs { return al.Inputs{"time": t, "from": a, "to": b} }
	segment := func(a, b int64, s string) al.Inputs { return al.Inputs{"start": a, "end": b, "state": s} }
	dwell := func(s string, d int64) al.Inputs { return al.Inputs{"state": s, "duration": d} }
	const lo = int64(math.MinInt64)
	const hi = int64(math.MaxInt64)
	e := []any{event(9, "run"), event(3, "run"), event(12, "done"), event(6, "run"), event(-1, "earlier"), event(7, "pause")}
	allowed := []any{edge("idle", "run"), edge("run", "pause")}
	empty := []any{}
	many := make([]any, stateTransitionMaxRows+1)
	for i := range many {
		many[i] = event(int64(i), "a")
	}
	large := make([]any, 900)
	for i := range large {
		suffix := "a"
		if i%2 == 0 {
			suffix = "b"
		}
		large[i] = event(int64(i), strings.Repeat("\x00", stateTransitionMaxLabel-1)+suffix)
	}
	for _, tc := range []struct {
		op                    string
		start, end            int64
		initial               string
		events, allowed, want []any
		code                  al.Code
	}{
		{"segments", 0, 12, "idle", e, nil, []any{segment(0, 3, "idle"), segment(3, 7, "run"), segment(7, 9, "pause"), segment(9, 12, "run")}, ""},
		{"dwell_durations", 0, 12, "idle", e, nil, []any{dwell("idle", 3), dwell("run", 7), dwell("pause", 2)}, ""},
		{"transition_violations", 0, 12, "idle", e, allowed, []any{violation(9, "pause", "run")}, ""},
		{"transition_violations", 0, 12, "idle", e, empty, []any{violation(3, "idle", "run"), violation(7, "run", "pause"), violation(9, "pause", "run")}, ""},
		{"transition_violations", 0, 5, "idle", []any{event(0, "run"), event(1, "run"), event(3, "done")}, []any{edge("run", "done")}, []any{violation(0, "idle", "run")}, ""},
		{"segments", 0, 5, "idle", []any{event(0, "run"), event(5, "done")}, nil, []any{segment(0, 5, "run")}, ""},
		{"dwell_durations", 0, 5, "idle", []any{event(0, "run")}, nil, []any{dwell("run", 5)}, ""},
		{"dwell_durations", 0, 5, "idle", empty, nil, []any{dwell("idle", 5)}, ""},
		{"transition_violations", 0, 5, "idle", empty, empty, empty, ""},
		{"segments", lo, hi, "a", empty, nil, []any{segment(lo, hi, "a")}, ""},
		{"dwell_durations", lo, hi, "a", []any{event(-1, "b"), event(0, "c")}, nil, []any{dwell("a", hi), dwell("b", 1), dwell("c", hi)}, ""},
		{"dwell_durations", lo, hi, "a", []any{event(-1, "b"), event(0, "a")}, nil, nil, al.Invalid},
		{"dwell_durations", lo, hi, "a", empty, nil, nil, al.Invalid},
		{"segments", 0, 5, "idle", []any{event(-1, "a"), event(-1, "b")}, nil, nil, al.Conflict},
		{"segments", 0, 5, "idle", []any{event(5, "a"), event(5, "a")}, nil, nil, al.Conflict},
		{"segments", 5, 5, "idle", empty, nil, nil, al.Invalid},
		{"segments", 6, 5, "idle", empty, nil, nil, al.Invalid},
		{"segments", 0, 5, "", empty, nil, nil, al.Invalid},
		{"segments", 0, 5, "idle", []any{al.Inputs{"time": "2", "state": "run"}}, nil, nil, al.Invalid},
		{"segments", 0, 5, "idle", []any{event(9, strings.Repeat("x", stateTransitionMaxLabel+1))}, nil, nil, al.Limit},
		{"segments", 0, 5, "idle", many, nil, nil, al.Limit},
		{"segments", 0, 900, "idle", large, nil, nil, al.Limit},
		{"transition_violations", 0, 5, "idle", empty, []any{edge("a", "a")}, nil, al.Invalid},
		{"transition_violations", 0, 5, "idle", empty, []any{edge("a", "b"), edge("a", "b")}, nil, al.Conflict},
	} {
		got, err := call(tc.op, tc.start, tc.end, tc.initial, tc.events, tc.allowed)
		if tc.code != "" {
			if got != nil || !al.Is(err, tc.code) {
				t.Fatalf("%s want %s got %T (%v)", tc.op, tc.code, got, err)
			}
		} else if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s want %v got %v (%v)", tc.op, tc.want, got, err)
		}
	}
	if !reflect.DeepEqual(e[0], event(9, "run")) {
		t.Fatal("caller data reordered")
	}
}
