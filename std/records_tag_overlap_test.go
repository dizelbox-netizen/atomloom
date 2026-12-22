package std_test

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestRecordsRankTagOverlap(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	invoke := func(rows, query []any, limit int64) (any, error) {
		return c.Invoke(t.Context(), "records.rank_tag_overlap@1.0.0", al.Inputs{"rows": rows, "query": query, "limit": limit}, al.Limits{})
	}
	row := func(id string, tags ...any) al.Inputs {
		if tags == nil {
			tags = []any{}
		}
		return al.Inputs{"id": id, "tags": tags}
	}
	score := func(id string, shared, union int64) al.Inputs {
		return al.Inputs{"id": id, "shared": shared, "union": union}
	}
	data := []any{row("Half1", "sensor", "extra", "x", "extra"), row("one", "sensor"),
		row("Exact", "sensor", "manual", "sensor"), row("Half2", "manual", "extra", "x"),
		row("capital", "Sensor"), row("none"), row("strict", "manual ")}
	q := []any{"sensor", "manual", "sensor"}
	v, e := invoke(data, q, 10)
	expect := []any{score("Exact", 2, 2), score("one", 1, 2), score("Half1", 1, 4), score("Half2", 1, 4)}
	if e != nil || !reflect.DeepEqual(v, expect) {
		t.Fatal("rank, identity or stable ties mismatched", v, e)
	}
	v, e = invoke(data, q, 2)
	if e != nil || !reflect.DeepEqual(v, expect[:2]) {
		t.Fatal("bounded output disagreed", e)
	}
	v, e = invoke([]any{row("x", "SENSOR")}, q, 10)
	if e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatal("non-match should be detached empty", e)
	}
	big := make([]any, 65)
	for j := range big {
		big[j] = "x"
	}
	tooMany := make([]any, 4097)
	for j := range tooMany {
		tooMany[j] = row(strconv.Itoa(j))
	}
	dense := make([]any, 64)
	for j := range dense {
		dense[j] = strings.Repeat("x", 128)
	}
	tooLarge := make([]any, 150)
	for j := range tooLarge {
		tooLarge[j] = row(strconv.Itoa(j), dense...)
	}
	for _, x := range []struct {
		rows, query []any
		limit       int64
		code        al.Code
	}{
		{[]any{row("yes", "sensor"), row("yes", "other")}, q, 1, al.Conflict},
		{[]any{row("yes", "sensor"), row("tail", true)}, q, 1, al.Invalid},
		{[]any{row("yes", "sensor"), al.Inputs{"id": "tail", "tags": "never-echo"}}, q, 1, al.Invalid},
		{[]any{row("yes", "sensor"), al.Inputs{"id": "tail", "tags": []any{"none"}, "extra": 0}}, q, 1, al.Invalid},
		{[]any{row("yes", "sensor"), row("tail", strings.Repeat("q", 129))}, q, 1, al.Limit},
		{[]any{row("yes", "sensor"), row("tail", big...)}, q, 1, al.Limit},
		{[]any{row("yes", "sensor")}, []any{}, 1, al.Invalid},
		{[]any{row("yes", "sensor")}, []any{""}, 1, al.Invalid},
		{data, q, 0, al.Invalid}, {data, q, 257, al.Limit},
		{tooMany, q, 1, al.Limit}, {tooLarge, q, 1, al.Limit},
	} {
		got, err := invoke(x.rows, x.query, x.limit)
		if got != nil || !al.Is(err, x.code) || strings.Contains(err.Error(), "never-echo") {
			t.Fatal("invalid unselected row did not fail closed", x.code, err)
		}
	}
}
