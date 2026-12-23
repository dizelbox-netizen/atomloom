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

func literalChainRegistry(t *testing.T) (al.Snapshot, *int) {
	t.Helper()
	r := new(al.Registry)
	calls := new(int)
	add := func(name string, inputs al.Ports, output al.Kind, effect al.Effect) {
		t.Helper()
		caps := []string(nil)
		if effect != al.Pure {
			caps = []string{"test.effect"}
		}
		e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: inputs, Output: output, Effect: effect, Capabilities: caps}, Apply: func(context.Context, al.Inputs) (any, error) { (*calls)++; return int64(0), nil }})
		if e != nil {
			t.Fatal(e)
		}
	}
	add("test.binary", al.Ports{"left": al.Int, "right": al.Int}, al.Int, al.Pure)
	add("test.unary", al.Ports{"value": al.Int}, al.Int, al.Pure)
	add("test.to_string", al.Ports{"value": al.Int}, al.String, al.Pure)
	add("test.ternary", al.Ports{"a": al.Int, "b": al.Int, "c": al.Int}, al.Int, al.Pure)
	add("test.effect", al.Ports{"value": al.Object}, al.Object, al.Write)
	return r.Snapshot(), calls
}

func literalChainGoal() LiteralChainGoal {
	return LiteralChainGoal{Schema: 1, Input: al.Int, Output: al.Int, Allow: []string{"test.binary@1.0.0"},
		Literals: []LiteralChainLiteral{{al.Int, int64(3)}, {al.Int, int64(2)}}, MaxDepth: 1, MaxStates: 16, MaxCandidates: 8}
}

func TestLiteralChainCompileOnlyStablePortPermutations(t *testing.T) {
	s, calls := literalChainRegistry(t)
	g := literalChainGoal()
	got, e := GenerateLiteralChainCandidates(t.Context(), s, g)
	if e != nil || len(got.Candidates) != 4 || got.SearchStates != 5 || *calls != 0 {
		t.Fatalf("result %v err=%v handlers=%d", got, e, *calls)
	}
	var forms []string
	for i, c := range got.Candidates {
		f, e := al.Parse([]byte(c.FormulaJSON))
		if e != nil {
			t.Fatal(e)
		}
		p, e := al.Compile(s, f)
		if e != nil || c.ID != "candidate"+string(rune('1'+i)) || p.Hash() != c.PlanSHA256 || chainDigest([]byte(c.FormulaJSON)) != c.FormulaSHA256 || p.RequirePure() != nil {
			t.Fatal("bad candidate receipt", c, e)
		}
		if len(f.Steps) != 1 || !reflect.DeepEqual(p.Inputs(), al.Ports{"value": al.Int}) || !reflect.DeepEqual(p.Explain().Outputs, al.Ports{"result": al.Int}) {
			t.Fatal("wrong contract")
		}
		// Opposite dynamic-port permutations must be explicit.
		wire, e := json.Marshal(f.Steps[0].With)
		if e != nil {
			t.Fatal(e)
		}
		forms = append(forms, string(wire))
	}
	want := []string{
		`{"left":{"ref":"inputs.value"},"right":{"value":2}}`,
		`{"left":{"ref":"inputs.value"},"right":{"value":3}}`,
		`{"left":{"value":2},"right":{"ref":"inputs.value"}}`,
		`{"left":{"value":3},"right":{"ref":"inputs.value"}}`,
	}
	if !reflect.DeepEqual(forms, want) {
		t.Fatalf("wrong deterministic literal orientation %v", forms)
	}
	slices.Reverse(g.Literals)
	again, e := GenerateLiteralChainCandidates(t.Context(), s, g)
	if e != nil || !reflect.DeepEqual(again, got) || *calls != 0 {
		t.Fatal("pool order changed evidence or ran a handler")
	}
}

func TestLiteralChainNativeAtomsTargetKind(t *testing.T) {
	s := std.Registry().Snapshot()
	g := LiteralChainGoal{Schema: 1, Input: al.Object, Output: al.Int, MaxDepth: 2, MaxStates: 64, MaxCandidates: 8,
		Allow:    []string{"object.get_string@1.0.0", "integer.parse_decimal@1.0.0", "object.get_int64@1.0.0"},
		Literals: []LiteralChainLiteral{{al.String, "reading"}, {al.String, "other"}}}
	r, e := GenerateLiteralChainCandidates(t.Context(), s, g)
	if e != nil || len(r.Candidates) != 4 {
		t.Fatalf("candidate report %v %v", r, e)
	}
	if !reflect.DeepEqual(r.Candidates[3].Operations, []string{"object.get_string@1.0.0", "integer.parse_decimal@1.0.0"}) {
		t.Fatal("wrong target chain")
	}
	f, e := al.Parse([]byte(r.Candidates[3].FormulaJSON))
	if e != nil {
		t.Fatal(e)
	}
	p, e := al.Compile(s, f)
	if e != nil {
		t.Fatal(e)
	}
	// This is an explicit separate run, never part of candidate generation.
	for _, c := range []struct {
		text string
		want int64
	}{{"9223372036854775807", math.MaxInt64}, {"-9223372036854775808", math.MinInt64}} {
		out, e := p.Execute(t.Context(), al.Inputs{"value": al.Inputs{"reading": c.text, "other": "9"}}, al.Limits{})
		if e != nil || out["result"] != c.want {
			t.Fatal("exact native result", out, e)
		}
	}
}

func TestLiteralChainRefusalsAndCancellation(t *testing.T) {
	s, calls := literalChainRegistry(t)
	refuse := func(name string, g LiteralChainGoal, code al.Code) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			r, e := GenerateLiteralChainCandidates(t.Context(), s, g)
			if !reflect.DeepEqual(r, LiteralChainReport{}) || !al.Is(e, code) || *calls != 0 {
				t.Fatalf("want whole refusal %s, got %v %v", code, r, e)
			}
		})
	}
	edit := func(f func(*LiteralChainGoal)) LiteralChainGoal { g := literalChainGoal(); f(&g); return g }
	refuse("candidate cap", edit(func(g *LiteralChainGoal) { g.MaxCandidates = 3 }), al.Limit)
	refuse("state cap", edit(func(g *LiteralChainGoal) { g.MaxStates = 4 }), al.Limit)
	refuse("depth cap", edit(func(g *LiteralChainGoal) { g.MaxDepth = 4 }), al.Limit)
	refuse("duplicate allow", edit(func(g *LiteralChainGoal) { g.Allow = append(g.Allow, g.Allow[0]) }), al.Invalid)
	refuse("duplicate literal", edit(func(g *LiteralChainGoal) { g.Literals = append(g.Literals, g.Literals[0]) }), al.Invalid)
	refuse("wrong literal type", edit(func(g *LiteralChainGoal) { g.Literals[0].Value = true }), al.Invalid)
	refuse("literal too large", edit(func(g *LiteralChainGoal) { g.Literals = []LiteralChainLiteral{{al.String, strings.Repeat("a", 257)}} }), al.Limit)
	refuse("invalid UTF8", edit(func(g *LiteralChainGoal) { g.Literals = []LiteralChainLiteral{{al.String, "\xff"}} }), al.Invalid)
	refuse("arity three", edit(func(g *LiteralChainGoal) { g.Allow = []string{"test.ternary@1.0.0"} }), al.Invalid)
	refuse("unknown op", edit(func(g *LiteralChainGoal) { g.Allow = []string{"test.missing@1.0.0"} }), al.Version)
	refuse("effect even type-incompatible", edit(func(g *LiteralChainGoal) { g.Allow = []string{"test.effect@1.0.0"} }), al.Denied)
	g := literalChainGoal()
	g.Input = al.Bool
	if got, e := GenerateLiteralChainCandidates(t.Context(), s, g); e != nil || len(got.Candidates) != 0 || got.SearchStates != 1 {
		t.Fatal("empty typed search", got, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := GenerateLiteralChainCandidates(ctx, s, literalChainGoal()); !reflect.DeepEqual(got, LiteralChainReport{}) || !al.Is(e, al.Canceled) {
		t.Fatal("cancel must have no report")
	}

}

func TestLiteralChainGoalStrictExactWire(t *testing.T) {
	base := literalChainGoal()
	raw, e := json.Marshal(base)
	if e != nil {
		t.Fatal(e)
	}
	g, e := ParseLiteralChainGoal(raw)
	if e != nil || !reflect.DeepEqual(g, base) {
		t.Fatal("parse", g, e)
	}
	for _, bad := range []string{
		strings.Replace(string(raw), `"schema":1`, `"schema":1,"schema":1`, 1),
		strings.Replace(string(raw), `"schema":1`, `"schema":1,"extra":0`, 1),
		strings.Replace(string(raw), `"max_depth":1`, `"max_depth":true`, 1),
		strings.Replace(string(raw), `"value":3`, `"value":3.0`, 1),
		strings.Replace(string(raw), `"value":3`, `"value":9223372036854775808`, 1),
	} {
		if _, e := ParseLiteralChainGoal([]byte(bad)); e == nil {
			t.Fatal("accepted malformed goal", bad)
		}
	}
	base.Literals = []LiteralChainLiteral{{al.Int, int64(math.MaxInt64)}, {al.Int, int64(math.MinInt64)}}
	raw, e = json.Marshal(base)
	if e != nil {
		t.Fatal(e)
	}
	g, e = ParseLiteralChainGoal(raw)
	if e != nil || !reflect.DeepEqual(g, base) {
		t.Fatal("exact signed literal", g, e)
	}
}

func TestLiteralChainGoalScalarUnicode(t *testing.T) {
	base := literalChainGoal()
	base.Literals = []LiteralChainLiteral{{al.String, "placeholder"}}
	raw, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		raw, want string
		valid     bool
	}{
		{`"\ud800"`, "", false}, {`"\udc00"`, "", false},
		{`"\ud800\u0041"`, "", false},
		{`"\ud83d\ude00"`, "😀", true},
		{`"\ufffd"`, "�", true}, {`"�"`, "�", true},
		{`"\\ud800"`, `\ud800`, true},
	} {
		got, err := ParseLiteralChainGoal([]byte(strings.Replace(string(raw), `"placeholder"`, tc.raw, 1)))
		if tc.valid {
			if err != nil || got.Literals[0].Value != tc.want {
				t.Fatalf("%q: %#v %v", tc.raw, got, err)
			}
		} else if err == nil {
			t.Fatalf("accepted %q", tc.raw)
		}
	}
}
