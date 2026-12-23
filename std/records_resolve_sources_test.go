package std

import (
	"context"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func resolveTestRule(f, k, p string, ss ...string) al.Inputs {
	sources := make([]any, len(ss))
	for i, s := range ss {
		sources[i] = s
	}
	return al.Inputs{"field": f, "kind": k, "null_policy": p, "sources": sources}
}
func resolveTestRow(k, s string, v al.Inputs) al.Inputs {
	return al.Inputs{"key": k, "source": s, "values": v}
}
func resolveTestCell(f, state string, s, v any, n int64, d bool) al.Inputs {
	return al.Inputs{"field": f, "state": state, "source": s, "value": v, "eligible_count": n, "disagrees": d}
}
func TestResolveFieldsBySourceExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	rules := []any{resolveTestRule("price", "int64", "skip", "A", "B"), resolveTestRule("ready", "bool", "prefer", "B", "A"), resolveTestRule("title", "string", "skip", "B", "A"), resolveTestRule("unset", "string", "prefer", "A", "B")}
	rows := []any{
		resolveTestRow("б", "B", al.Inputs{"price": int64(0), "ready": nil, "title": ""}),
		resolveTestRow("б", "A", al.Inputs{"price": nil, "ready": false, "title": "x"}),
		resolveTestRow("a", "A", al.Inputs{"ready": false}),
	}
	want := []any{al.Inputs{"key": "a", "fields": []any{
		resolveTestCell("price", "missing", nil, nil, 0, false), resolveTestCell("ready", "value", "A", false, 1, false),
		resolveTestCell("title", "missing", nil, nil, 0, false), resolveTestCell("unset", "missing", nil, nil, 0, false),
	}}, al.Inputs{"key": "б", "fields": []any{
		resolveTestCell("price", "value", "B", int64(0), 1, false), resolveTestCell("ready", "null", "B", nil, 2, true),
		resolveTestCell("title", "value", "B", "", 2, true), resolveTestCell("unset", "missing", nil, nil, 0, false),
	}}}
	for i := 0; i < 2; i++ {
		got, e := c.Invoke(t.Context(), "records.resolve_fields_by_source@1.0.0", al.Inputs{"rows": rows, "rules": rules}, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v %v want %#v", got, e, want)
		}
		rows[0], rows[2] = rows[2], rows[0]
		rules[0], rules[3] = rules[3], rules[0]
	}
}
func TestResolveFieldsBySourceBounds(t *testing.T) {
	call := func(rows, rules []any) (any, error) {
		return resolveFieldsBySource(t.Context(), al.Inputs{"rows": rows, "rules": rules})
	}
	rules := []any{resolveTestRule("v", "string", "skip", "A", "B"), resolveTestRule("other", "bool", "prefer", "B")}
	row := resolveTestRow("x", "A", al.Inputs{"v": "ok"})
	reject := func(rr, ru []any) {
		t.Helper()
		if v, e := call(rr, ru); e == nil || v != nil {
			t.Fatalf("bad result %#v", v)
		}
	}
	for _, bad := range []any{
		resolveTestRow("x", "A", al.Inputs{"v": "ok"}), resolveTestRow("y", "C", al.Inputs{}),
		resolveTestRow("y", "A", al.Inputs{"other": true}), resolveTestRow("y", "A", al.Inputs{"other": nil}), resolveTestRow("y", "A", al.Inputs{"unknown": nil}),
		resolveTestRow("y", "A", al.Inputs{"v": false}), resolveTestRow("y", "A", al.Inputs{"v": "\uFFFD"}),
		resolveTestRow("y", "A", al.Inputs{"v": strings.Repeat("a", 4097)}), resolveTestRow("", "A", al.Inputs{}),
		al.Inputs{"key": "z", "source": "A", "values": al.Inputs{}, "extra": true},
	} {
		reject([]any{row, bad}, rules)
	}
	for _, bad := range []any{resolveTestRule("v", "string", "skip", "A"), resolveTestRule("x", "string", "skip", "A", "A"),
		resolveTestRule("x", "float", "skip", "A"), resolveTestRule("x", "string", "other", "A"), resolveTestRule("x", "string", "skip"),
	} {
		reject([]any{row}, append(append([]any{}, rules...), bad))
	}
	if v, e := call([]any{}, rules); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatalf("valid empty rows refused")
	}
	rows := make([]any, 4097)
	for i := range rows {
		rows[i] = resolveTestRow(fmt.Sprintf("%04d", i), "A", al.Inputs{})
	}
	single := []any{resolveTestRule("v", "string", "skip", "A")}
	if _, e := call(rows[:4096], single); e != nil {
		t.Fatalf("row exact cap refused: %v", e)
	}
	reject(rows, single)
	labels := make([]string, 17)
	labels[0] = "A"
	for i := 1; i < len(labels); i++ {
		labels[i] = fmt.Sprintf("S%02d", i)
	}
	many := make([]any, 65)
	for i := range many {
		many[i] = resolveTestRule(fmt.Sprintf("f%02d", i), "string", "skip", labels[:16]...)
	}
	if _, e := call(rows[:32], many[:64]); e != nil {
		t.Fatalf("exact work/rule/label cap refused %v", e)
	}
	reject(rows[:33], many[:64])
	reject(rows[:1], many)
	reject(rows[:1], []any{resolveTestRule("v", "string", "skip", labels...)})
	for i := range rows {
		rows[i] = resolveTestRow(fmt.Sprintf("%04d", i), "A", al.Inputs{"v": strings.Repeat("\x00", 4096)})
	}
	reject(rows[:64], single)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if v, e := resolveFieldsBySource(ctx, al.Inputs{"rows": []any{row}, "rules": rules}); e == nil || v != nil {
		t.Fatal("canceled accepted")
	}
}
