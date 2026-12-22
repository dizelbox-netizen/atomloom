package std

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTraceSpanWallTimeExactForest(t *testing.T) {
	makeSpan := func(trace, id string, parent any, start, end int64) al.Inputs {
		return al.Inputs{"trace_id": trace, "span_id": id, "parent_id": parent, "start": start, "end": end}
	}
	root := makeSpan("t", "root", nil, 0, 10)
	p := makeSpan("t", "p", "root", 1, 6)
	e := makeSpan("t", "e", "root", 4, 8)
	touch := makeSpan("t", "v", "root", 8, 9)
	nested := makeSpan("t", "z", "p", 2, 4)
	lower := makeSpan("x", "root", nil, math.MinInt64, math.MinInt64+4)
	pos := []any{nested, root, lower, touch, p, e}
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(rows []any) (any, error) {
		return c.Invoke(t.Context(), "trace.span_wall_time_int@1.0.0", al.Inputs{"spans": rows}, al.Limits{})
	}
	actual, err := call(pos)
	if err != nil {
		t.Fatal(err)
	}
	expect := []any{}
	for _, x := range []struct {
		row           al.Inputs
		wall, covered int64
	}{
		{e, 4, 0}, {p, 5, 2}, {root, 10, 8}, {touch, 1, 0}, {nested, 2, 0}, {lower, 4, 0},
	} {
		out := al.Inputs{}
		for k, v := range x.row {
			out[k] = v
		}
		out["wall_ticks"], out["child_union_ticks"], out["uncovered_ticks"] = x.wall, x.covered, x.wall-x.covered
		expect = append(expect, out)
	}
	if !reflect.DeepEqual(actual, expect) {
		t.Fatal(actual)
	}
	for _, tc := range []struct {
		rows []any
		code al.Code
	}{
		{[]any{root, root}, al.Conflict},
		{[]any{root, makeSpan("x", "a", "root", 1, 2)}, al.Invalid},
		{[]any{root, makeSpan("t", "a", "root", 2, 11)}, al.Invalid},
		{[]any{root, makeSpan("t", "a", "a", 0, 1)}, al.Invalid},
		{[]any{makeSpan("t", "a", "b", 0, 1), makeSpan("t", "b", "a", 0, 1)}, al.Invalid},
		{[]any{makeSpan("t", "wide", nil, math.MinInt64, math.MaxInt64)}, al.Invalid},
		{[]any{makeSpan("t", "empty", nil, 1, 1)}, al.Invalid},
		{[]any{makeSpan("t", strings.Repeat("x", 129), nil, 1, 2)}, al.Limit},
	} {
		if got, e := call(tc.rows); got != nil || !al.Is(e, tc.code) {
			t.Fatal(got, e)
		}
	}
	if got, e := call([]any{}); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := traceSpanWallTime(ctx, al.Inputs{"spans": pos}); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}

	batch := make([]any, traceSpanMaxRows)
	for i := range batch {
		batch[i] = makeSpan(strings.Repeat("t", 80), strings.Repeat("s", 73)+fmt.Sprintf("%04d", i), nil, 0, 1)
	}
	raw, err := json.Marshal(batch)
	if err != nil || len(raw) > traceSpanMaxBytes {
		t.Fatal("output-cap fixture exceeds input cap", len(raw), err)
	}
	if got, e := traceSpanWallTime(t.Context(), al.Inputs{"spans": batch}); got != nil || !al.Is(e, al.Limit) {
		t.Fatal("expected output cap", e)
	}
	inputHuge := make([]any, traceSpanMaxRows)
	for i := range inputHuge {
		inputHuge[i] = makeSpan(strings.Repeat("t", 128), strings.Repeat("s", 124)+fmt.Sprintf("%04d", i), nil, 0, 1)
	}
	if got, e := traceSpanWallTime(t.Context(), al.Inputs{"spans": inputHuge}); got != nil || !al.Is(e, al.Limit) {
		t.Fatal("expected input cap", e)
	}
}
