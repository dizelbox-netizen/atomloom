package std

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRelationalWave58ExactExample(t *testing.T) {
	inputRaw, e := os.ReadFile("../examples/relational-schema-wave58/input.json")
	if e != nil {
		t.Fatal(e)
	}
	expectedRaw, e := os.ReadFile("../examples/relational-schema-wave58/expected.json")
	if e != nil {
		t.Fatal(e)
	}
	input, e := al.Decode(inputRaw)
	if e != nil {
		t.Fatal(e)
	}
	expected, e := al.Decode(expectedRaw)
	if e != nil {
		t.Fatal(e)
	}
	x := input.(al.Inputs)
	want := expected.(al.Inputs)
	fds := al.Inputs{"fields": x["fields"], "rules": x["rules"]}
	comps := al.Inputs{"fields": x["fields"], "rules": x["rules"], "components": x["components"]}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
	}{
		{"keys", fd58Keys, fds}, {"normal", fd58Normal, fds}, {"projection", fd58Project, al.Inputs{"fields": x["fields"], "rules": x["rules"], "selected": x["selected"]}}, {"lossless", fd58Lossless, comps}, {"preservation", fd58Preserve, comps}, {"bcnf", fd58BCNF, fds}, {"third", fd583NF, fds}, {"mvd", fd58MVD, al.Inputs{"fields": x["observation_fields"], "rows": x["rows"], "determinant": x["determinant"], "dependent": x["dependent"]}}, {"join", fd58Join, al.Inputs{"fields": x["observation_fields"], "rows": x["rows"], "components": x["observation_components"]}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := tc.fn(t.Context(), tc.in)
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(want[tc.name])
			if e != nil || !bytes.Equal(a, b) {
				t.Fatal(e, string(a), string(b))
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := tc.fn(ctx, tc.in); v != nil || !al.Is(e, al.Canceled) {
				t.Fatal("canceled", v, e)
			}
		})
	}
}
func TestRelationalWave58RefusalsAndBoundaries(t *testing.T) {
	ctx := t.Context()
	fields := []any{"a", "b"}
	rules := []any{al.Inputs{"lhs": []any{"a"}, "rhs": "b"}}
	bad := []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{fd58Keys, al.Inputs{"fields": []any{"a", "a"}, "rules": rules}, al.Conflict},
		{fd58Keys, al.Inputs{"fields": fields, "rules": []any{rules[0], rules[0]}}, al.Conflict},
		{fd58Normal, al.Inputs{"fields": fields, "rules": []any{al.Inputs{"lhs": []any{"a"}, "rhs": "missing"}}}, al.Invalid},
		{fd58Project, al.Inputs{"fields": fields, "rules": rules, "selected": []any{"missing"}}, al.Invalid},
		{fd58Lossless, al.Inputs{"fields": fields, "rules": rules, "components": []any{[]any{"a"}}}, al.Invalid},
		{fd58Preserve, al.Inputs{"fields": fields, "rules": rules, "components": []any{[]any{"a", "b"}, []any{"b", "a"}}}, al.Conflict},
		{fd58MVD, al.Inputs{"fields": fields, "rows": []any{}, "determinant": []any{"a"}, "dependent": []any{"a"}}, al.Invalid},
		{fd58Join, al.Inputs{"fields": fields, "rows": []any{al.Inputs{"a": int64(1), "b": int64(2), "extra": true}}, "components": []any{fields}}, al.Invalid},
	}
	for _, b := range bad {
		if v, e := b.fn(ctx, b.in); v != nil || !al.Is(e, b.code) {
			t.Fatal(b.code, v, e)
		}
	}
	many := []any{}
	for i := 0; i < 256; i++ {
		many = append(many, al.Inputs{"a": int64(i), "b": int64(i)})
	}
	if v, e := fd58Join(ctx, al.Inputs{"fields": fields, "rows": many, "components": []any{[]any{"a"}, []any{"b"}}}); v != nil || !al.Is(e, al.Limit) {
		t.Fatal("join explosion not refused", v, e)
	}
	// No dependencies: the full relation is its only key; no false violation.
	out, e := fd58Normal(ctx, al.Inputs{"fields": fields, "rules": []any{}})
	if e != nil || out.(al.Inputs)["bcnf"] != true {
		t.Fatal(out, e)
	}
	// Empty determinant can be a genuine key, not an absent key.
	out, e = fd58Keys(ctx, al.Inputs{"fields": fields, "rules": []any{al.Inputs{"lhs": []any{}, "rhs": "a"}, al.Inputs{"lhs": []any{"a"}, "rhs": "b"}}})
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(out)
	if string(raw) != `{"keys":[[]],"prime_fields":[]}` {
		t.Fatal(string(raw))
	}
}
