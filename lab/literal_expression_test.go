package lab

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

type explicitOracleTerm struct {
	kind al.Kind
	mask int
	sig  string
}

// Independent bottom-up, typed tree enumeration (no native expression
// reachability, bitset partition search, or candidate compilation).
func literalExpressionOracle(g LiteralExpressionGoal, s al.Snapshot) map[string]bool {
	result := map[string]bool{}
	keys := []string{}
	for k := range g.Inputs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, literal := range g.Literals {
		wire, _ := json.Marshal(literal.Value)
		levels := make([][]explicitOracleTerm, g.MaxCalls+1)
		levels[0] = []explicitOracleTerm{{g.Inputs[keys[0]], 1, "in:" + keys[0]}, {g.Inputs[keys[1]], 2, "in:" + keys[1]}, {literal.Kind, 4, "lit:" + string(wire)}}
		for calls := 1; calls <= g.MaxCalls; calls++ {
			for _, key := range g.Allow {
				spec, _ := s.Lookup(key)
				ports := []string{}
				for k := range spec.Inputs {
					ports = append(ports, k)
				}
				slices.Sort(ports)
				p := ports[0]
				if len(ports) == 1 {
					for _, x := range levels[calls-1] {
						if x.kind == spec.Inputs[p] {
							levels[calls] = append(levels[calls], explicitOracleTerm{spec.Output, x.mask, key + "(" + p + "=" + x.sig + ")"})
						}
					}
				} else {
					q := ports[1]
					for lc := 0; lc < calls; lc++ {
						rc := calls - 1 - lc
						for _, x := range levels[lc] {
							if x.kind != spec.Inputs[p] {
								continue
							}
							for _, y := range levels[rc] {
								if y.kind == spec.Inputs[q] {
									levels[calls] = append(levels[calls], explicitOracleTerm{spec.Output, x.mask | y.mask, key + "(" + p + "=" + x.sig + "," + q + "=" + y.sig + ")"})
								}
							}
						}
					}
				}
			}
			for _, x := range levels[calls] {
				if x.kind == g.Output && x.mask == 7 {
					result[x.sig] = true
				}
			}
		}
	}
	return result
}
func literalExpressionSignature(t *testing.T, doc string, expected al.Ports) string {
	t.Helper()
	v, e := al.Decode([]byte(doc))
	if e != nil {
		t.Fatal(e)
	}
	m := v.(al.Inputs)
	in := m["inputs"].(al.Inputs)
	if len(in) != len(expected) {
		t.Fatal("virtual leaf leaked", in)
	}
	for k, v := range expected {
		if in[k] != string(v) {
			t.Fatal(in)
		}
	}
	refs := map[string]string{}
	for k := range in {
		refs["inputs."+k] = "in:" + k
	}
	resolve := func(x any) string {
		b := x.(al.Inputs)
		if r, ok := b["ref"].(string); ok {
			sig, ok := refs[r]
			if !ok {
				t.Fatalf("unresolved reference %s", r)
			}
			return sig
		}
		wire, e := json.Marshal(b["value"])
		if e != nil {
			t.Fatal(e)
		}
		return "lit:" + string(wire)
	}
	for _, x := range m["steps"].([]any) {
		step := x.(al.Inputs)
		args := step["with"].(al.Inputs)
		ports := []string{}
		for k := range args {
			ports = append(ports, k)
		}
		slices.Sort(ports)
		parts := []string{}
		for _, k := range ports {
			parts = append(parts, k+"="+resolve(args[k]))
		}
		refs["steps."+step["id"].(string)] = step["use"].(string) + "(" + strings.Join(parts, ",") + ")"
	}
	return resolve(m["outputs"].(al.Inputs)["result"])
}

func TestLiteralExpressionOracleAndBounds(t *testing.T) {
	r := new(al.Registry)
	calls := 0
	add := func(name string, in al.Ports, out al.Kind, effect al.Effect) {
		caps := []string(nil)
		if effect != al.Pure {
			caps = []string{"test.effect"}
		}
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: in, Output: out, Effect: effect, Capabilities: caps},
			Apply: func(context.Context, al.Inputs) (any, error) { calls++; return nil, al.Reject(al.Failed) }}); e != nil {
			t.Fatal(e)
		}
	}
	add("test.lookup", al.Ports{"key": al.Int, "row": al.Object}, al.String, al.Pure)
	add("test.concat", al.Ports{"left": al.String, "right": al.String}, al.String, al.Pure)
	add("test.compare", al.Ports{"left": al.String, "right": al.String}, al.Bool, al.Pure)
	add("test.utf", al.Ports{"key": al.String, "row": al.Object}, al.Int, al.Pure)
	add("test.eq", al.Ports{"left": al.Int, "right": al.Int}, al.Bool, al.Pure)
	add("test.bin", al.Ports{"left": al.Int, "right": al.Int}, al.Int, al.Pure)
	add("test.identity", al.Ports{"x": al.Bool}, al.Bool, al.Pure)
	add("test.effect", al.Ports{"x": al.Int}, al.Int, al.Write)
	s := r.Snapshot()
	cases := []LiteralExpressionGoal{
		{1, al.Ports{"loom_literal0": al.Object, "loom_literal1": al.String}, al.Bool, []string{"test.lookup@1.0.0", "test.compare@1.0.0"}, []LiteralChainLiteral{{al.Int, int64(math.MaxInt64)}, {al.Int, int64(math.MinInt64)}}, 2, 4096, 8},
		{1, al.Ports{"record": al.Object, "base": al.Int}, al.Bool, []string{"test.utf@1.0.0", "test.eq@1.0.0"}, []LiteralChainLiteral{{al.String, "😀"}, {al.String, "�"}}, 2, 4096, 8},
		{1, al.Ports{"a": al.Int, "b": al.Int}, al.Int, []string{"test.bin@1.0.0"}, []LiteralChainLiteral{{al.Int, int64(1)}}, 2, 4096, 8},
		{1, al.Ports{"a": al.Bool, "b": al.Bool}, al.Bool, []string{"test.identity@1.0.0"}, []LiteralChainLiteral{{al.String, "x"}}, 3, 4096, 8},
		{1, al.Ports{"a": al.Object, "b": al.String}, al.Bool, []string{"test.lookup@1.0.0", "test.concat@1.0.0", "test.compare@1.0.0", "test.identity@1.0.0"}, []LiteralChainLiteral{{al.Int, int64(1)}}, 3, 4096, 8},
		{1, al.Ports{"a": al.Object, "b": al.String}, al.Bool, []string{"test.lookup@1.0.0", "test.compare@1.0.0", "test.identity@1.0.0"}, []LiteralChainLiteral{{al.Int, int64(1)}}, 3, 4096, 8},
	}
	for n, g := range cases {
		want := literalExpressionOracle(g, s)
		got, e := GenerateLiteralExpressionCandidates(t.Context(), s, g)
		if len(want) > 8 {
			if al.CodeOf(e) != al.Limit || !reflect.DeepEqual(got, LiteralExpressionReport{}) {
				t.Fatal(n, len(want), got, e)
			}
			continue
		}
		if e != nil {
			t.Fatal(n, len(want), e)
		}
		actual := map[string]bool{}
		for _, c := range got.Candidates {
			if chainDigest([]byte(c.FormulaJSON)) != c.FormulaSHA256 {
				t.Fatal(c)
			}
			actual[literalExpressionSignature(t, c.FormulaJSON, g.Inputs)] = true
		}
		if !reflect.DeepEqual(want, actual) || len(actual) != len(got.Candidates) {
			t.Fatalf("case %d oracle mismatch: want %v, got %v", n, want, actual)
		}
		if len(got.Candidates) > 0 {
			// Exact total state cap; one less across multiple literal choices
			// must refuse, not restart the counter per literal.
			bounded := g
			bounded.MaxStates = got.SearchStates
			x, e := GenerateLiteralExpressionCandidates(t.Context(), s, bounded)
			if e != nil || !reflect.DeepEqual(x, got) {
				t.Fatal(n, "exact states", e)
			}
			bounded.MaxStates--
			if x, e := GenerateLiteralExpressionCandidates(t.Context(), s, bounded); al.CodeOf(e) != al.Limit || !reflect.DeepEqual(x, LiteralExpressionReport{}) {
				t.Fatal(n, "shared state refusal", e)
			}
			bounded = g
			bounded.Allow = slices.Clone(g.Allow)
			slices.Reverse(bounded.Allow)
			bounded.Literals = slices.Clone(g.Literals)
			slices.Reverse(bounded.Literals)
			if x, e := GenerateLiteralExpressionCandidates(t.Context(), s, bounded); e != nil || !reflect.DeepEqual(x, got) {
				t.Fatal(n, "nondeterministic", e)
			}
		}
	}
	if calls != 0 {
		t.Fatal("compile-only handler calls", calls)
	}
	bad := cases[0]
	bad.Allow = []string{"test.effect@1.0.0"}
	if x, e := GenerateLiteralExpressionCandidates(t.Context(), s, bad); al.CodeOf(e) != al.Denied || !reflect.DeepEqual(x, LiteralExpressionReport{}) {
		t.Fatal(x, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if x, e := GenerateLiteralExpressionCandidates(ctx, s, cases[0]); al.CodeOf(e) != al.Canceled || !reflect.DeepEqual(x, LiteralExpressionReport{}) {
		t.Fatal(x, e)
	}
}
func TestLiteralExpressionNativeTimestampAndStrictWire(t *testing.T) {
	const raw = `{"schema":1,"inputs":{"record":"object","baseline":"string"},"output":"int64","allow":["object.get_string@1.0.0","time.delta@1.0.0"],"literals":[{"kind":"string","value":"observed_at"},{"kind":"string","value":"reported_at"}],"max_calls":2,"max_states":4096,"max_candidates":8}`
	g, e := ParseLiteralExpressionGoal([]byte(raw))
	if e != nil {
		t.Fatal(e)
	}
	s := std.Registry().Snapshot()
	rep, e := GenerateLiteralExpressionCandidates(t.Context(), s, g)
	if e != nil || len(rep.Candidates) != 8 {
		t.Fatal(len(rep.Candidates), e)
	}
	want := literalExpressionOracle(g, s)
	if len(want) != 8 {
		t.Fatal(want)
	}
	for _, c := range rep.Candidates {
		if !want[literalExpressionSignature(t, c.FormulaJSON, g.Inputs)] {
			t.Fatal(c)
		}
	}
	for _, bad := range []string{
		strings.Replace(raw, `"schema":1`, `"schema":1,"schema":1`, 1),
		strings.Replace(raw, `"schema":1`, `"schema":1,"extra":0`, 1),
		strings.Replace(raw, `"max_calls":2`, `"max_calls":true`, 1),
		strings.Replace(raw, `"observed_at"`, `"\ud800"`, 1),
		strings.Replace(raw, `"observed_at"`, `"\udc00"`, 1),
		strings.Replace(raw, `"observed_at"`, `"reported_at"`, 1),
		strings.Replace(raw, `"max_states":4096`, `"max_states":4097`, 1),
		strings.Replace(raw, `"kind":"string","value":"observed_at"`, `"kind":"int64","value":9223372036854775808`, 1),
		strings.Replace(raw, `"kind":"string","value":"observed_at"`, `"kind":"int64","value":1.0`, 1),
	} {
		if _, e := ParseLiteralExpressionGoal([]byte(bad)); e == nil {
			t.Fatal("accepted malformed goal", bad)
		}
	}
	for _, valid := range []string{`"\ud83d\ude00"`, `"\ufffd"`, `"\\ud800"`} {
		if _, e := ParseLiteralExpressionGoal([]byte(strings.Replace(raw, `"observed_at"`, valid, 1))); e != nil {
			t.Fatal(valid, e)
		}
	}
	exact := strings.Replace(raw, `"kind":"string","value":"observed_at"`, `"kind":"int64","value":9223372036854775807`, 1)
	if g, e := ParseLiteralExpressionGoal([]byte(exact)); e != nil || g.Literals[0].Value != int64(math.MaxInt64) {
		t.Fatal(g, e)
	}
	g.MaxCandidates = 7
	if x, e := GenerateLiteralExpressionCandidates(t.Context(), s, g); al.CodeOf(e) != al.Limit || !reflect.DeepEqual(x, LiteralExpressionReport{}) {
		t.Fatal(x, e)
	}
}
