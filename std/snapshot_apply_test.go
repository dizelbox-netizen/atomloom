package std

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSnapshotApplyInvoke(t *testing.T) {
	r := new(al.Registry)
	if e := registerSnapshotApply(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	row := func(id any, value string) al.Inputs { return al.Inputs{"id": id, "value": value} }
	patch := func(id any, before, after any) al.Inputs {
		return al.Inputs{"id": id, "before": before, "after": after}
	}
	apply := func(base, changes []any, key string) (any, error) {
		return c.Invoke(context.Background(), "records.snapshot_apply@1.0.0", al.Inputs{"base": base, "changes": changes, "key": key}, al.Limits{})
	}
	min, maxID := int64(math.MinInt64), int64(math.MaxInt64)
	first, unchanged, last := row(maxID, "old"), row(int64(7), "kept"), row(min, "gone")
	changed, addA, addB := row(maxID, "new"), row(int64(12), "A"), row(int64(-8), "B")
	base := []any{first, unchanged, last}
	changes := []any{patch(int64(12), nil, addA), patch(min, last, nil), patch(maxID, first, changed), patch(int64(-8), nil, addB)}
	before, _ := json.Marshal([]any{base, changes})
	result, e := apply(base, changes, "id")
	if e != nil || !reflect.DeepEqual(result, []any{changed, unchanged, addA, addB}) {
		t.Fatalf("%v %v", result, e)
	}
	after, _ := json.Marshal([]any{base, changes})
	if string(before) != string(after) {
		t.Fatal("changed caller input")
	}
	if out, e := apply(result.([]any), changes, "id"); out != nil || !al.Is(e, al.Conflict) {
		t.Fatalf("stale replay result %v %v", out, e)
	}
	if out, e := apply([]any{}, []any{}, "id"); e != nil || !reflect.DeepEqual(out, []any{}) {
		t.Fatalf("empty %v %v", out, e)
	}
	beforeNested := al.Inputs{"id": "id", "nested": al.Inputs{"label": "a", "list": []any{int64(1), int64(2)}}}
	sameNested := al.Inputs{"nested": al.Inputs{"list": []any{int64(1), int64(2)}, "label": "a"}, "id": "id"}
	newNested := al.Inputs{"id": "id", "nested": al.Inputs{"label": "b"}}
	if out, e := apply([]any{beforeNested}, []any{patch("id", sameNested, newNested)}, "id"); e != nil || !reflect.DeepEqual(out, []any{newNested}) {
		t.Fatalf("nested apply %v %v", out, e)
	}
	long := strings.Repeat("i", 257)
	for _, tc := range []struct {
		name, key     string
		base, changes []any
		code          al.Code
	}{
		{"empty key", "", []any{}, []any{}, al.Invalid},
		{"long key", strings.Repeat("i", 257), []any{}, []any{}, al.Limit},
		{"base missing key", "id", []any{al.Inputs{"other": "a"}}, []any{}, al.Invalid},
		{"base duplicate", "id", []any{row("a", "one"), row("a", "two")}, []any{}, al.Invalid},
		{"base mixed", "id", []any{row("a", "one"), row(int64(1), "two")}, []any{}, al.Invalid},
		{"change duplicate", "id", []any{}, []any{patch("a", nil, row("a", "one")), patch("a", nil, row("a", "two"))}, al.Invalid},
		{"change mixed", "id", []any{row("a", "one")}, []any{patch(int64(1), nil, row(int64(1), "two"))}, al.Invalid},
		{"change wrong id", "id", []any{}, []any{patch("a", nil, row("b", "one"))}, al.Invalid},
		{"change wrong side type", "id", []any{}, []any{patch("a", nil, []any{row("a", "one")})}, al.Invalid},
		{"change null both", "id", []any{}, []any{patch("a", nil, nil)}, al.Invalid},
		{"change explicit no-op", "id", []any{beforeNested}, []any{patch("id", beforeNested, sameNested)}, al.Invalid},
		{"change missing field", "id", []any{}, []any{al.Inputs{"id": "a", "after": row("a", "one")}}, al.Invalid},
		{"change wrong key kind", "id", []any{}, []any{patch(true, nil, al.Inputs{"id": true})}, al.Invalid},
		{"change overlength id", "id", []any{}, []any{patch(long, nil, row(long, "one"))}, al.Limit},
		{"empty id", "id", []any{row("", "one")}, []any{}, al.Invalid},
		{"change stale old", "id", []any{row("a", "real")}, []any{patch("a", row("a", "stale"), row("a", "new"))}, al.Conflict},
		{"change unexpected existing", "id", []any{row("a", "real")}, []any{patch("a", nil, row("a", "new"))}, al.Conflict},
		{"change unexpected missing", "id", []any{}, []any{patch("a", row("a", "before"), nil)}, al.Conflict},
		{"stale after valid edit", "id", []any{row("a", "real")}, []any{patch("b", nil, row("b", "new")), patch("a", row("a", "stale"), nil)}, al.Conflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, e := apply(tc.base, tc.changes, tc.key)
			if out != nil || !al.Is(e, tc.code) {
				t.Fatalf("%v %v want %s", out, e, tc.code)
			}
		})
	}
	many := make([]any, snapshotApplyMaxRows+1)
	for i := range many {
		many[i] = row(int64(i), "v")
	}
	if out, e := apply(many, []any{}, "id"); out != nil || !al.Is(e, al.Limit) {
		t.Fatalf("base limit: %v %v", out, e)
	}
	if out, e := apply(many[:snapshotApplyMaxRows], []any{patch(int64(snapshotApplyMaxRows), nil, many[snapshotApplyMaxRows])}, "id"); out != nil || !al.Is(e, al.Limit) {
		t.Fatalf("output limit: %v %v", out, e)
	}
	oversizedChanges := make([]any, snapshotApplyMaxChanges+1)
	for i := range oversizedChanges {
		oversizedChanges[i] = patch(int64(i), nil, row(int64(i), "v"))
	}
	if out, e := apply([]any{}, oversizedChanges, "id"); out != nil || !al.Is(e, al.Limit) {
		t.Fatalf("edits limit: %v %v", out, e)
	}
}
