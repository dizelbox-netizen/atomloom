package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

const (
	catalogBehaviorBytes = 128 << 10
	catalogBehaviorOps   = 64
	catalogBehaviorCases = 8
)

type catalogBehaviorEntry struct {
	key   string
	plan  *al.Plan
	cases []catalogBehaviorCase
}

type catalogBehaviorCase struct {
	name   string
	input  al.Inputs
	expect any
	code   al.Code
}

func catalogBehaviorSnapshot(t *testing.T) al.Snapshot {
	t.Helper()
	r := std.Registry()
	if e := webdata.Register(r); e != nil {
		t.Fatal(e)
	}
	return r.Snapshot()
}

func catalogBehaviorLine(v any, max int) bool {
	s, ok := v.(string)
	return ok && s != "" && s == strings.TrimSpace(s) && len(s) <= max && strings.IndexFunc(s, unicode.IsControl) < 0
}

func catalogBehaviorSlug(name string) bool {
	if len(name) < 1 || len(name) > 64 {
		return false
	}
	for i, ch := range name {
		if ch >= 'a' && ch <= 'z' || i > 0 && (ch >= '0' && ch <= '9' || ch == '-') {
			continue
		}
		return false
	}
	return true
}

func catalogBehaviorFailure(raw any) (al.Code, bool) {
	v, ok := raw.(string)
	if !ok {
		return "", false
	}
	code := al.Code(v)
	switch code {
	case al.Invalid, al.Limit, al.Conflict, al.Unavailable, al.Version:
		return code, true
	default:
		return "", false
	}
}

func catalogBehaviorRead(raw []byte, snap al.Snapshot, prefix string) ([]catalogBehaviorEntry, error) {
	if len(raw) > catalogBehaviorBytes {
		return nil, fmt.Errorf("ledger byte limit")
	}
	doc, e := al.Decode(raw)
	if e != nil {
		return nil, fmt.Errorf("strict ledger JSON: %w", e)
	}
	m, ok := doc.(al.Inputs)
	ops, opsOK := m["operations"].([]any)
	if !ok || len(m) != 3 || m["schema"] != int64(1) || m["prefix"] != prefix || !opsOK || len(ops) == 0 || len(ops) > catalogBehaviorOps {
		return nil, fmt.Errorf("invalid %s behavior ledger envelope", prefix)
	}
	want := map[string]al.Spec{}
	for _, spec := range snap.Catalog() {
		if strings.HasPrefix(spec.Name, prefix) {
			if spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
				return nil, fmt.Errorf("impure native %s operation %s", strings.TrimSuffix(prefix, "."), spec.Key())
			}
			want[spec.Key()] = spec
		}
	}
	if len(want) == 0 || len(want) > catalogBehaviorOps {
		return nil, fmt.Errorf("unexpected native %s roster size %d", strings.TrimSuffix(prefix, "."), len(want))
	}
	c := al.Compiler{Atoms: snap}
	seen := map[string]bool{}
	entries := make([]catalogBehaviorEntry, 0, len(ops))
	for _, value := range ops {
		row, ok := value.(al.Inputs)
		key, keyOK := row["operation"].(string)
		rawCases, casesOK := row["cases"].([]any)
		if !ok || len(row) != 4 || !keyOK || !casesOK || len(rawCases) < 2 || len(rawCases) > catalogBehaviorCases ||
			!catalogBehaviorLine(row["behavior"], 512) || !catalogBehaviorLine(row["limits"], 512) {
			return nil, fmt.Errorf("invalid behavior entry")
		}
		spec, exists := want[key]
		if !exists || seen[key] {
			return nil, fmt.Errorf("unknown or duplicate operation %s", key)
		}
		seen[key] = true
		f := al.New("catalog_behavior", spec.Inputs)
		args := al.Args{}
		for port := range spec.Inputs {
			args[port] = al.Ref("inputs." + port)
		}
		f.Outputs["value"] = f.Add("evidence", key, args)
		p, e := c.Compile(f)
		if e != nil {
			return nil, fmt.Errorf("compile %s: %w", key, e)
		}
		entry := catalogBehaviorEntry{key: key, plan: p, cases: make([]catalogBehaviorCase, 0, len(rawCases))}
		names, inputs := map[string]bool{}, map[string]bool{}
		success := false
		for _, value := range rawCases {
			fixture, ok := value.(al.Inputs)
			name, nameOK := fixture["name"].(string)
			input, inputOK := fixture["inputs"].(al.Inputs)
			expect, hasExpect := fixture["expect"]
			rawCode, hasCode := fixture["error_code"]
			if !ok || len(fixture) != 3 || !nameOK || !catalogBehaviorSlug(name) || !inputOK || hasExpect == hasCode || names[name] {
				return nil, fmt.Errorf("invalid fixture for %s", key)
			}
			names[name] = true
			if e := p.ValidateInputs(input); e != nil {
				return nil, fmt.Errorf("%s/%s does not satisfy advertised outer input ports: %w", key, name, e)
			}
			b, e := json.Marshal(input)
			if e != nil || inputs[string(b)] {
				return nil, fmt.Errorf("%s/%s has an invalid or repeated input", key, name)
			}
			inputs[string(b)] = true
			item := catalogBehaviorCase{name: name, input: input, expect: expect}
			if hasCode {
				code, valid := catalogBehaviorFailure(rawCode)
				if !valid {
					return nil, fmt.Errorf("%s/%s has unsupported error_code", key, name)
				}
				item.code = code
			} else {
				if !al.Matches(spec.Output, expect) {
					return nil, fmt.Errorf("%s/%s expected result has wrong outer type", key, name)
				}
				success = true
			}
			entry.cases = append(entry.cases, item)
		}
		if !success {
			return nil, fmt.Errorf("%s requires an exact successful case", key)
		}
		entries = append(entries, entry)
	}
	if len(seen) != len(want) {
		missing := make([]string, 0)
		for _, key := range slices.Sorted(maps.Keys(want)) {
			if !seen[key] {
				missing = append(missing, key)
			}
		}
		return nil, fmt.Errorf("missing native %s operations: %s", strings.TrimSuffix(prefix, "."), strings.Join(missing, ", "))
	}
	return entries, nil
}

func TestGraphCatalogBehaviorLedger(t *testing.T) {
	runCatalogBehaviorLedger(t, "../../catalog-behavior/graph.json", "graph.")
}

func TestStateCatalogBehaviorLedger(t *testing.T) {
	runCatalogBehaviorLedger(t, "../../catalog-behavior/state.json", "state.")
}

func TestSRTCatalogBehaviorLedger(t *testing.T) {
	runCatalogBehaviorLedger(t, "../../catalog-behavior/srt.json", "srt.")
}

func TestMailCatalogBehaviorLedger(t *testing.T) {
	runCatalogBehaviorLedger(t, "../../catalog-behavior/mail.json", "mail.")
}

func TestCSVCatalogBehaviorLedger(t *testing.T) {
	runCatalogBehaviorLedger(t, "../../catalog-behavior/csv.json", "csv.")
}

func runCatalogBehaviorLedger(t *testing.T, path, prefix string) {
	t.Helper()
	raw, e := readHubFile(path, catalogBehaviorBytes)
	if e != nil {
		t.Fatal(e)
	}
	entries, e := catalogBehaviorRead(raw, catalogBehaviorSnapshot(t), prefix)
	if e != nil {
		t.Fatal(e)
	}
	ops, cases := 0, 0
	for _, entry := range entries {
		if t.Run(entry.key, func(t *testing.T) {
			for _, item := range entry.cases {
				if t.Run(item.name, func(t *testing.T) {
					got, e := entry.plan.Execute(context.Background(), item.input, al.Limits{Timeout: time.Second, Steps: 32, Bytes: 1 << 20})
					if item.code != "" {
						var detail *al.Error
						if !al.Is(e, item.code) || !errors.As(e, &detail) || detail.Stage != "run" || detail.Node != "evidence" {
							t.Fatalf("expected operation-level %s, got %v", item.code, e)
						}
					} else if v, exists := got["value"]; e != nil || len(got) != 1 || !exists || !reflect.DeepEqual(v, item.expect) {
						t.Fatalf("expected %v, got %v (%v)", item.expect, got, e)
					}
				}) {
					cases++
				}
			}
		}) {
			ops++
		}
	}
	t.Logf("native %s behavior verified: %d operations, %d cases", strings.TrimSuffix(prefix, "."), ops, cases)
}

func TestGraphCatalogBehaviorLedgerRejectsMalformed(t *testing.T) {
	raw, e := readHubFile("../../catalog-behavior/graph.json", catalogBehaviorBytes)
	if e != nil {
		t.Fatal(e)
	}
	s := catalogBehaviorSnapshot(t)
	change := func(fn func(al.Inputs, []any, al.Inputs, []any, al.Inputs)) []byte {
		t.Helper()
		v, e := al.Decode(raw)
		if e != nil {
			t.Fatal(e)
		}
		doc := v.(al.Inputs)
		ops := doc["operations"].([]any)
		op := ops[0].(al.Inputs)
		tests := op["cases"].([]any)
		first := tests[0].(al.Inputs)
		fn(doc, ops, op, tests, first)
		b, e := json.Marshal(doc)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	for _, tc := range []struct {
		name    string
		raw     []byte
		snippet string
	}{
		{"bytes", make([]byte, catalogBehaviorBytes+1), "byte limit"},
		{"duplicate JSON", []byte(strings.Replace(string(raw), `"schema": 1`, `"schema": 1, "schema": 1`, 1)), "strict ledger JSON"},
		{"unknown envelope field", change(func(doc al.Inputs, _ []any, _ al.Inputs, _ []any, _ al.Inputs) { doc["extra"] = true }), "envelope"},
		{"wrong family", change(func(doc al.Inputs, _ []any, _ al.Inputs, _ []any, _ al.Inputs) { doc["prefix"] = "other." }), "envelope"},
		{"missing operation", change(func(doc al.Inputs, ops []any, _ al.Inputs, _ []any, _ al.Inputs) { doc["operations"] = ops[1:] }), "missing native graph operations"},
		{"duplicate operation", change(func(doc al.Inputs, ops []any, _ al.Inputs, _ []any, _ al.Inputs) {
			doc["operations"] = append(ops, ops[0])
		}), "duplicate operation"},
		{"stale operation", change(func(_ al.Inputs, _ []any, op al.Inputs, _ []any, _ al.Inputs) {
			op["operation"] = "graph.critical_path_int@99.0.0"
		}), "unknown or duplicate operation"},
		{"missing semantics", change(func(_ al.Inputs, _ []any, op al.Inputs, _ []any, _ al.Inputs) { op["behavior"] = " " }), "invalid behavior entry"},
		{"only one test", change(func(_ al.Inputs, _ []any, op al.Inputs, tests []any, _ al.Inputs) { op["cases"] = tests[:1] }), "invalid behavior entry"},
		{"case has both outcomes", change(func(_ al.Inputs, _ []any, _ al.Inputs, _ []any, first al.Inputs) {
			first["error_code"] = "invalid_input"
		}), "invalid fixture"},
		{"duplicate case inputs", change(func(_ al.Inputs, _ []any, _ al.Inputs, tests []any, first al.Inputs) {
			tests[1].(al.Inputs)["inputs"] = first["inputs"]
		}), "repeated input"},
		{"generic invalid ports", change(func(_ al.Inputs, _ []any, _ al.Inputs, tests []any, _ al.Inputs) {
			delete(tests[1].(al.Inputs)["inputs"].(al.Inputs), "nodes")
		}), "advertised outer input ports"},
		{"no successful case", change(func(_ al.Inputs, _ []any, _ al.Inputs, _ []any, first al.Inputs) {
			delete(first, "expect")
			first["error_code"] = "invalid_input"
		}), "requires an exact successful"},
		{"wrong expected kind", change(func(_ al.Inputs, _ []any, _ al.Inputs, _ []any, first al.Inputs) { first["expect"] = "not-an-object" }), "wrong outer type"},
		{"infrastructure-only error code", change(func(_ al.Inputs, _ []any, _ al.Inputs, tests []any, _ al.Inputs) {
			tests[1].(al.Inputs)["error_code"] = "canceled"
		}), "unsupported error_code"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if out, e := catalogBehaviorRead(tc.raw, s, "graph."); out != nil || e == nil || !strings.Contains(e.Error(), tc.snippet) {
				t.Fatal(out, e)
			}
		})
	}
	impure := std.Registry()
	if e := impure.Register(al.Func{Descriptor: al.Spec{Name: "graph.impure_fixture", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Bool,
		Effect: al.Read, Capabilities: []string{"synthetic.read"}}, Apply: func(context.Context, al.Inputs) (any, error) {
		t.Fatal("a behavior ledger must not dispatch an impure atom")
		return nil, nil
	}}); e != nil {
		t.Fatal(e)
	}
	if out, e := catalogBehaviorRead(raw, impure.Snapshot(), "graph."); out != nil || e == nil || !strings.Contains(e.Error(), "impure native graph operation") {
		t.Fatal(out, e)
	}
}
