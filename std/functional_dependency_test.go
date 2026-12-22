package std

import (
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestFunctionalDependencyExactAudit(t *testing.T) {
	makeRow := func(a, b, unit, scale any) al.Inputs {
		return al.Inputs{"a": a, "b": b, "unit": unit, "scale": scale}
	}
	data := []any{
		makeRow("a|b", "c", "C", int64(1)),
		makeRow("a", "b|c", "C", int64(1)),
		makeRow("a", "b|c", "C", "1"), // This group's conflict is observed first.
		makeRow("a|b", "c", "C", int64(1)),
		makeRow("a|b", "c", "C", int64(-9223372036854775808)),
		makeRow(int64(1), "b|c", "C", int64(1)),
		makeRow("1", "b|c", "C", int64(2)),
	}
	in := al.Inputs{"rows": data, "determinants": []any{"a", "b"}, "dependents": []any{"unit", "scale"}, "witness_limit": int64(1)}
	report, err := functionalDependency(in)
	want := al.Inputs{"rows": int64(7), "groups": int64(4), "conflicting_groups": int64(2), "affected_rows": int64(5),
		"witnesses": []any{al.Inputs{"first_row": int64(0), "different_row": int64(4)}}, "truncated": true}
	if err != nil || !reflect.DeepEqual(report, want) {
		t.Fatalf("got %#v %v", report, err)
	}
	for _, tc := range []struct {
		value any
		code  al.Code
	}{
		{nil, al.Invalid}, {true, al.Invalid}, {[]any{}, al.Invalid}, {strings.Repeat("s", 1025), al.Limit},
	} {
		data[6] = makeRow("1", "b|c", "C", tc.value)
		if got, e := functionalDependency(in); got != nil || !al.Is(e, tc.code) {
			t.Fatalf("far tail: got %#v %v", got, e)
		}
	}
	in["rows"], in["witness_limit"] = []any{}, int64(0)
	report, err = functionalDependency(in)
	want = al.Inputs{"rows": int64(0), "groups": int64(0), "conflicting_groups": int64(0), "affected_rows": int64(0),
		"witnesses": []any{}, "truncated": false}
	if err != nil || !reflect.DeepEqual(report, want) {
		t.Fatalf("empty: got %#v %v", report, err)
	}
	in["dependents"] = []any{"a"}
	if got, e := functionalDependency(in); got != nil || !al.Is(e, al.Invalid) {
		t.Fatalf("overlap: got %#v %v", got, e)
	}
	in["dependents"], in["witness_limit"] = []any{"scale"}, int64(129)
	if got, e := functionalDependency(in); got != nil || !al.Is(e, al.Limit) {
		t.Fatalf("cap: got %#v %v", got, e)
	}
}
