package std

import (
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDistinctGroupsExactTypedAndStable(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	run := func(data []any) (any, error) {
		return c.Invoke(t.Context(), "records.group_distinct_count@1.0.0", al.Inputs{"rows": data, "group": "source", "field": "id"}, al.Limits{})
	}
	row := func(g, x any) any { return al.Inputs{"source": g, "id": x} }
	bin := func(g any, rows, n int64) any { return al.Inputs{"group": g, "rows": rows, "distinct": n} }
	data := []any{row(int64(7), int64(math.MaxInt64)), row("7", int64(math.MaxInt64)), row(int64(7), "9223372036854775807"),
		row(int64(7), int64(math.MaxInt64)), row(false, int64(math.MinInt64)), row("7", true)}
	want := []any{bin(int64(7), 3, 2), bin("7", 2, 2), bin(false, 1, 1)}
	if got, err := run(data); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v / %v", got, err)
	}
	for _, bad := range []any{row("a", []any{}), row(nil, "x"), al.Inputs{"source": "a"}} {
		if got, err := run(append(data, bad)); got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("invalid row accepted: %v %v", got, err)
		}
	}
	if got, err := run([]any{}); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("wrong empty result %v %v", got, err)
	}
}
