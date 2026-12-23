package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func tableHeaderRule(name, kind string, aliases ...any) al.Inputs {
	if aliases == nil {
		aliases = []any{}
	}
	return al.Inputs{"name": name, "kind": kind, "aliases": aliases}
}

func TestTableHeaderAlignmentExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	rows := []any{
		tableHeaderRule("id", "string", "sku", "product_code"),
		tableHeaderRule("quantity", "int64", "qty", "Количество "),
		tableHeaderRule("ready", "bool", "active", "enabled"),
	}
	invoke := func(headers []any) (any, error) {
		return c.Invoke(t.Context(), "table.align_headers@1.0.0", al.Inputs{"headers": headers, "columns": rows}, al.Limits{})
	}
	schema := al.Inputs{"id": "string", "quantity": "int64", "ready": "bool"}
	columns := []any{"id", "quantity", "ready"}
	want := al.Inputs{"ok": true, "missing": []any{}, "unexpected": []any{}, "ambiguous": []any{},
		"mapping":        al.Inputs{"id": "sku", "quantity": "Количество ", "ready": "active"},
		"source_schema":  al.Inputs{"sku": "string", "Количество ": "int64", "active": "bool"},
		"target_columns": columns, "target_schema": schema}
	got, err := invoke([]any{"active", "Количество ", "sku"})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("clean alignment got %v (%v)", got, err)
	}
	// A literal spelling difference is unexpected, two recognized names
	// for one target are ambiguous, and a missing target is not inferred.
	want = al.Inputs{"ok": false, "missing": []any{"quantity"}, "unexpected": []any{"Количество", "extra"},
		"ambiguous": []any{al.Inputs{"target": "id", "headers": []any{"product_code", "sku"}}},
		"mapping":   nil, "source_schema": nil, "target_columns": columns, "target_schema": schema}
	got, err = invoke([]any{"product_code", "active", "Количество", "sku", "extra"})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("dirty alignment got %v (%v), want %v", got, err, want)
	}
	// Multiple ambiguity groups and missing targets are emitted in canonical
	// rule order, not header order; within each hit list use header order.
	got, err = invoke([]any{"enabled", "active", "id", "sku"})
	want = al.Inputs{"ok": false, "missing": []any{"quantity"}, "unexpected": []any{},
		"ambiguous": []any{al.Inputs{"target": "id", "headers": []any{"id", "sku"}}, al.Inputs{"target": "ready", "headers": []any{"enabled", "active"}}},
		"mapping":   nil, "source_schema": nil, "target_columns": columns, "target_schema": schema}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("multiple ambiguity groups got %v (%v)", got, err)
	}
	// Canonical names are implicit, including Unicode alias with literal
	// whitespace in a different source. Never trim or lower-case.
	got, err = invoke([]any{"quantity", "id", "ready"})
	want = al.Inputs{"ok": true, "missing": []any{}, "unexpected": []any{}, "ambiguous": []any{},
		"mapping":       al.Inputs{"id": "id", "quantity": "quantity", "ready": "ready"},
		"source_schema": schema, "target_columns": columns, "target_schema": schema}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("canonical header got %v (%v)", got, err)
	}
	if len(rows[1].(al.Inputs)["aliases"].([]any)) != 2 {
		t.Fatal("input mutated")
	}
}

func TestTableHeaderAlignmentRefusals(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	okHeaders := []any{"a"}
	okRules := []any{tableHeaderRule("a", "string")}
	manyAliases := make([]any, tableHeaderAliasLimit+1)
	for i := range manyAliases {
		manyAliases[i] = fmt.Sprintf("alias%d", i)
	}
	manyHeaders := make([]any, tableHeaderColumnLimit+1)
	for i := range manyHeaders {
		manyHeaders[i] = fmt.Sprintf("h%d", i)
	}
	for _, tc := range []struct {
		name             string
		headers, columns []any
		code             al.Code
	}{
		{"empty headers", []any{}, okRules, al.Invalid},
		{"empty schema", okHeaders, []any{}, al.Invalid},
		{"duplicate header", []any{"a", "a"}, okRules, al.Invalid},
		{"non-string header", []any{int64(1)}, okRules, al.Invalid},
		{"empty header", []any{""}, okRules, al.Invalid},
		{"whitespace header", []any{"  "}, okRules, al.Invalid},
		{"control header", []any{"a\nb"}, okRules, al.Invalid},
		{"invalid UTF8 header", []any{"\xff"}, okRules, al.Invalid},
		{"replacement rune header", []any{"bad\ufffdname"}, okRules, al.Invalid},
		{"replacement rune alias", okHeaders, []any{tableHeaderRule("a", "string", "bad\ufffdname")}, al.Invalid},
		{"replacement rune canonical", okHeaders, []any{tableHeaderRule("bad\ufffdname", "string")}, al.Invalid},
		{"duplicate target", okHeaders, []any{tableHeaderRule("a", "string"), tableHeaderRule("a", "bool")}, al.Invalid},
		{"duplicate synonym", okHeaders, []any{tableHeaderRule("a", "string", "x", "x")}, al.Invalid},
		{"implicit canonical collision", okHeaders, []any{tableHeaderRule("a", "string", "a")}, al.Invalid},
		{"future target collision", okHeaders, []any{tableHeaderRule("a", "string", "b"), tableHeaderRule("b", "bool")}, al.Invalid},
		{"cross-rule synonym collision", okHeaders, []any{tableHeaderRule("a", "string", "z"), tableHeaderRule("b", "bool", "z")}, al.Invalid},
		{"unsupported kind", okHeaders, []any{tableHeaderRule("a", "object")}, al.Invalid},
		{"non-string alias", okHeaders, []any{tableHeaderRule("a", "string", false)}, al.Invalid},
		{"whitespace alias", okHeaders, []any{tableHeaderRule("a", "string", " ")}, al.Invalid},
		{"extra grammar field", okHeaders, []any{al.Inputs{"name": "a", "kind": "string", "aliases": []any{}, "extra": false}}, al.Invalid},
		{"missing alias list", okHeaders, []any{al.Inputs{"name": "a", "kind": "string"}}, al.Invalid},
		{"too many headers", manyHeaders, okRules, al.Limit},
		{"too many aliases", okHeaders, []any{tableHeaderRule("a", "string", manyAliases...)}, al.Limit},
		{"long header", []any{strings.Repeat("x", tableHeaderNameBytes+1)}, okRules, al.Limit},
		{"long alias", okHeaders, []any{tableHeaderRule("a", "string", strings.Repeat("x", tableHeaderNameBytes+1))}, al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.Invoke(t.Context(), "table.align_headers@1.0.0", al.Inputs{"headers": tc.headers, "columns": tc.columns}, al.Limits{})
			if got != nil || !al.Is(err, tc.code) {
				t.Fatalf("got %v (%v), want %s", got, err, tc.code)
			}
		})
	}
	tooManyRules := make([]any, tableHeaderColumnLimit+1)
	for i := range tooManyRules {
		tooManyRules[i] = tableHeaderRule(fmt.Sprintf("c%d", i), "string")
	}
	got, err := c.Invoke(t.Context(), "table.align_headers@1.0.0", al.Inputs{"headers": okHeaders, "columns": tooManyRules}, al.Limits{})
	if got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("rule cap: %v %v", got, err)
	}
	// Exact maximum headers, target rules and aliases per rule are accepted.
	maxHeaders, maxRules := make([]any, tableHeaderColumnLimit), make([]any, tableHeaderColumnLimit)
	for i := range maxHeaders {
		n := fmt.Sprintf("target%d", i)
		maxHeaders[i] = n
		aliases := make([]any, tableHeaderAliasLimit)
		for j := range aliases {
			aliases[j] = fmt.Sprintf("alias%d_%d", i, j)
		}
		maxRules[i] = tableHeaderRule(n, "string", aliases...)
	}
	got, err = c.Invoke(t.Context(), "table.align_headers@1.0.0", al.Inputs{"headers": maxHeaders, "columns": maxRules}, al.Limits{})
	if err != nil || !got.(al.Inputs)["ok"].(bool) || len(got.(al.Inputs)["mapping"].(al.Inputs)) != tableHeaderColumnLimit {
		t.Fatalf("exact caps: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, err = alignTableHeaders(ctx, nil)
	if got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel: %v %v", got, err)
	}
}
