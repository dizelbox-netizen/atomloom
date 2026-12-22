package std

import (
	"context"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCoalesceLabeledIntervals(t *testing.T) {
	ctx := context.Background()
	reg := new(al.Registry)
	if err := registerIntervalTime(reg); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	row := func(group, id string, start, end int64) al.Inputs {
		return al.Inputs{"group": group, "id": id, "start": start, "end": end}
	}
	call := func(rows []any, touch bool) (any, error) {
		return c.Invoke(ctx, "time.coalesce_labeled_intervals@1.0.0",
			al.Inputs{"rows": rows, "join_touching": touch}, al.Limits{})
	}
	report := func(group string, start, end int64, members ...any) al.Inputs {
		return al.Inputs{"group": group, "start": start, "end": end, "members": members}
	}
	rows := []any{
		row("B", "late", 7, 8), row("A", "second-half", 0, math.MaxInt64),
		row("B", "tie-first", 1, 3), row("B", "tie-second", 1, 5),
		row("A", "first-half", math.MinInt64, 0), row("B", "bridge", 4, 7),
		row("b", "separate-case", 1, 8),
	}
	for _, test := range []struct {
		touch bool
		want  []any
	}{
		{false, []any{report("B", 1, 7, "tie-first", "tie-second", "bridge"), report("B", 7, 8, "late"),
			report("A", math.MinInt64, 0, "first-half"), report("A", 0, math.MaxInt64, "second-half"),
			report("b", 1, 8, "separate-case")}},
		{true, []any{report("B", 1, 8, "tie-first", "tie-second", "bridge", "late"),
			report("A", math.MinInt64, math.MaxInt64, "first-half", "second-half"),
			report("b", 1, 8, "separate-case")}},
	} {
		got, err := call(rows, test.touch)
		if err != nil || !reflect.DeepEqual(got, test.want) {
			t.Errorf("touch=%t: result %v / %v; want %v", test.touch, got, err, test.want)
		}
	}
	if got, err := call([]any{}, false); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Errorf("empty result %v / %v", got, err)
	}
	invalidType := row("B", "bad", 0, 1)
	invalidType["end"] = false
	for _, tc := range []struct {
		bad  al.Inputs
		code al.Code
	}{
		{row("cross-group", "late", 0, 1), al.Conflict},
		{row("B", "bad", 2, 2), al.Invalid},
		{row("B", "bad", 2, 1), al.Invalid},
		{row("B", "", 0, 1), al.Invalid},
		{row(strings.Repeat("ё", 33), "bad", 0, 1), al.Limit},
		{invalidType, al.Invalid},
		{al.Inputs{"group": "x", "id": "bad", "start": int64(2), "end": int64(3), "extra": true}, al.Invalid},
	} {
		got, err := call(append(append([]any(nil), rows...), tc.bad), true)
		if got != nil || !al.Is(err, tc.code) {
			t.Errorf("expected %s, got %v / %v", tc.code, got, err)
		}
	}
	many := make([]any, coalesceLabeledRows+1)
	for i := range many {
		many[i] = row("w", strconv.Itoa(i), 0, 1)
	}
	if got, err := call(many, true); got != nil || !al.Is(err, al.Limit) {
		t.Errorf("row cap: %v / %v", got, err)
	}
	many = many[:coalesceLabeledGroups+1]
	for i := range many {
		many[i].(al.Inputs)["group"] = strconv.Itoa(i)
	}
	if got, err := call(many, true); got != nil || !al.Is(err, al.Limit) {
		t.Errorf("group cap: %v / %v", got, err)
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if got, err := coalesceIntervalsWithLabels(canceled, al.Inputs{"rows": rows, "join_touching": true}); got != nil || !al.Is(err, al.Canceled) {
		t.Errorf("canceled: %v / %v", got, err)
	}
}
