package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSourceAgreementExactEvidence(t *testing.T) {
	ledger := []any{"A", "B", "C", "D", "E"}
	row := func(id any, s string, values ...any) al.Inputs {
		m := al.Inputs{"id": id, "source": s, "irrelevant": "not-exported"}
		if len(values) > 0 {
			m["value"] = values[0]
		}
		return m
	}
	base := func(kind string, rows ...any) al.Inputs {
		return al.Inputs{"rows": rows, "sources": ledger, "key_field": "id", "source_field": "source", "value_field": "value", "kind": kind}
	}
	view := func(k any, status string, known, null, missing, absent []any) al.Inputs {
		return al.Inputs{"key": k, "status": status, "known_sources": known, "null_sources": null,
			"missing_field_sources": missing, "not_supplied_sources": absent}
	}
	none := []any{}
	tests := []struct {
		name string
		in   al.Inputs
		want []any
	}{
		{"exact adjacent integers and order", base("int64",
			row(int64(-4), "D", int64(9007199254740993)), row(int64(0), "B", int64(1)), row(int64(-4), "A", int64(9007199254740992)),
			row(int64(-4), "B", nil), row(int64(-4), "C")),
			[]any{view(int64(-4), "disagrees", []any{"A", "D"}, []any{"B"}, []any{"C"}, []any{"E"}),
				view(int64(0), "insufficient", []any{"B"}, none, none, []any{"A", "C", "D", "E"})}},
		{"false is known and partial agreement", base("bool",
			row("false", "B", false), row("false", "A", false), row("false", "C", nil), row("false", "D")),
			[]any{view("false", "agrees", []any{"A", "B"}, []any{"C"}, []any{"D"}, []any{"E"})}},
		{"exact Unicode", base("string", row("house", "D", "café"), row("house", "B", "cafe\u0301")),
			[]any{view("house", "disagrees", []any{"B", "D"}, none, none, []any{"A", "C", "E"})}},
		{"empty string value is known", base("string", row("house", "B", ""), row("house", "A", "")),
			[]any{view("house", "agrees", []any{"A", "B"}, none, none, []any{"C", "D", "E"})}},
		{"only null or missing", base("bool", row("house", "A", nil), row("house", "B")),
			[]any{view("house", "insufficient", none, []any{"A"}, []any{"B"}, []any{"C", "D", "E"})}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, e := auditSourceAgreement(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatal(got, e)
			}
		})
	}
	good := row("house", "A", false)
	for _, tc := range []struct {
		bad  any
		code al.Code
	}{
		{row("house", "A", false), al.Conflict},
		{row(int64(1), "B", false), al.Invalid},
		{row("bad", "outside", false), al.Invalid},
		{row("bad", "B", int64(0)), al.Invalid},
		{row("bad", "B", al.Inputs{}), al.Invalid},
		{row("bad", "B", strings.Repeat("x", sourceAgreementValueBytes+1)), al.Invalid},
	} {
		if got, e := auditSourceAgreement(t.Context(), base("bool", good, tc.bad)); got != nil || !al.Is(e, tc.code) {
			t.Fatal(got, e)
		}
	}
	v := base("bool", good)
	v["value_field"] = "source"
	if got, e := auditSourceAgreement(t.Context(), v); got != nil || !al.Is(e, al.Invalid) {
		t.Fatal(got, e)
	}
	v = base("bool", good)
	v["sources"] = []any{"A", "A"}
	if got, e := auditSourceAgreement(t.Context(), v); got != nil || !al.Is(e, al.Invalid) {
		t.Fatal(got, e)
	}
	v = base("string", row("good", "B", strings.Repeat("x", sourceAgreementValueBytes+1)))
	if got, e := auditSourceAgreement(t.Context(), v); got != nil || !al.Is(e, al.Limit) {
		t.Fatal(got, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := auditSourceAgreement(ctx, base("bool", good)); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}

func TestSourceAgreementCrossProductAndOutputLimit(t *testing.T) {
	src := make([]any, 16)
	for i := range src {
		src[i] = string(rune('A' + i))
	}
	rows := make([]any, 1025)
	for i := range rows {
		rows[i] = al.Inputs{"id": int64(i), "source": "A", "value": false}
	}
	in := al.Inputs{"rows": rows, "sources": src, "key_field": "id", "source_field": "source", "value_field": "value", "kind": "bool"}
	if g, e := auditSourceAgreement(t.Context(), in); g != nil || !al.Is(e, al.Limit) {
		t.Fatal(g, e)
	}
	for i := range src {
		src[i] = strings.Repeat("x", 119) + string(rune('A'+i))
	}
	for _, v := range rows {
		v.(al.Inputs)["source"] = src[0]
	}
	in["rows"] = rows[:1024]
	if g, e := auditSourceAgreement(t.Context(), in); g != nil || !al.Is(e, al.Limit) {
		t.Fatal(g, e)
	}
}
