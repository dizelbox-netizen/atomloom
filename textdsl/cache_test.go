package textdsl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTextCacheLowering(t *testing.T) {
	const src = `loom 1;
formula memo;
input n: int64;
cache saved # a normal comment after the step ID
  then fixture.identity@1.0.0(when = $inputs.n);
output result = $steps.saved;`
	f, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Steps) != 1 || f.Steps[0].ID != "saved" || f.Steps[0].Use != "fixture.identity@1.0.0" ||
		f.Steps[0].Control == nil || f.Steps[0].Control.Op != "cache" || len(f.Steps[0].With) != 1 {
		t.Fatalf("unexpected cache lowering: %+v", f)
	}
	control, err := json.Marshal(f.Steps[0].Control)
	if err != nil || string(control) != `{"op":"cache"}` {
		t.Fatalf("cache added execution knobs: %s %v", control, err)
	}
	raw, err := json.Marshal(f.Steps[0].With["when"])
	if err != nil || string(raw) != `{"ref":"inputs.n"}` {
		t.Fatalf("cache changed the ordinary named argument: %s %v", raw, err)
	}
}

func TestTextCacheSyntaxRejectsPartialFormula(t *testing.T) {
	for _, tc := range []struct {
		source string
		code   al.Code
	}{
		{"cache saved fixture.identity@1.0.0(n=1);", al.Invalid},
		{"cache saved thenfixture.identity@1.0.0(n=1);", al.Invalid},
		{"cache saved entries 5 then fixture.identity@1.0.0(n=1);", al.Invalid},
		{"cache saved then fixture.identity(n=1);", al.Version},
		{"cache saved then fixture.identity@1.0.0(n=1,n=2);", al.Invalid},
		{"cache saved then fixture.identity@1.0.0(n=1) else fixture.identity@1.0.0(n=2);", al.Invalid},
		{"cache saved then fixture.identity@1.0.0(n=1); cache saved then fixture.identity@1.0.0(n=2);", al.Invalid},
	} {
		t.Run(tc.source, func(t *testing.T) {
			f, err := Parse([]byte("loom 1; formula memo;\n" + tc.source + " output result=1;"))
			if !al.Is(err, tc.code) || !strings.Contains(err.Error(), "line 2, column ") || f.Schema != 0 || len(f.Steps) != 0 {
				t.Fatalf("expected a positioned %s with no partial formula, got %+v %v", tc.code, f, err)
			}
		})
	}
}

func TestTextCacheCanonicalParityAndExecutionScope(t *testing.T) {
	const source = `loom 1;
formula memo;
input n: int64;
cache first then fixture.memo@1.0.0(n = $inputs.n);
cache second then fixture.memo@1.0.0(n = $inputs.n);
cache distinct then fixture.memo@1.0.0(n = -9223372036854775808);
output a = $steps.first;
output b = $steps.second;
output c = $steps.distinct;`
	const equivalent = `{"schema":1,"name":"memo","inputs":{"n":"int64"},"steps":[
		{"id":"first","use":"fixture.memo@1.0.0","with":{"n":{"ref":"inputs.n"}},"control":{"op":"cache"}},
		{"id":"second","use":"fixture.memo@1.0.0","with":{"n":{"ref":"inputs.n"}},"control":{"op":"cache"}},
		{"id":"distinct","use":"fixture.memo@1.0.0","with":{"n":{"value":-9223372036854775808}},"control":{"op":"cache"}}
	],"outputs":{"a":{"ref":"steps.first"},"b":{"ref":"steps.second"},"c":{"ref":"steps.distinct"}}}`
	var reg al.Registry
	calls := 0
	if err := reg.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.memo", Version: "1.0.0", Effect: al.Pure, Inputs: al.Ports{"n": al.Int}, Output: al.Int},
		Apply: func(_ context.Context, args al.Inputs) (any, error) {
			calls++
			return args["n"], nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	f, err := Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	compiler := al.Compiler{Atoms: reg.Snapshot()}
	textPlan, err := compiler.Compile(f)
	if err != nil {
		t.Fatal(err)
	}
	jsonPlan, err := compiler.CompileJSON([]byte(equivalent))
	if err != nil {
		t.Fatal(err)
	}
	if textPlan.Hash() != jsonPlan.Hash() || !bytes.Equal(textPlan.Canonical(), jsonPlan.Canonical()) || calls != 0 {
		t.Fatal("the two frontends did not compile the same cache plan without execution")
	}
	for i, plan := range []*al.Plan{textPlan, textPlan, jsonPlan} {
		out, err := plan.Run(context.Background(), al.Inputs{"n": int64(math.MaxInt64)})
		if err != nil || out["a"] != int64(math.MaxInt64) || out["b"] != int64(math.MaxInt64) || out["c"] != int64(math.MinInt64) {
			t.Fatalf("execution %d lost boundary result: %+v %v", i+1, out, err)
		}
		if want := (i + 1) * 2; calls != want {
			t.Fatalf("execution %d: got %d total calls, want %d (one hit, no shared cache between executions)", i+1, calls, want)
		}
	}
}

func TestTextCacheCompilePolicyParity(t *testing.T) {
	const source = `loom 1; formula memo; cache saved then TARGET(n = 7); output result = $steps.saved;`
	const equivalent = `{"schema":1,"name":"memo","inputs":{},"steps":[
		{"id":"saved","use":"TARGET","with":{"n":{"value":7}},"control":{"op":"cache"}}
	],"outputs":{"result":{"ref":"steps.saved"}}}`
	var registry al.Registry
	var calls int
	apply := func(_ context.Context, in al.Inputs) (any, error) {
		calls++
		return in["n"], nil
	}
	for _, fixture := range []struct {
		name   string
		effect al.Effect
		caps   []string
	}{
		{"fixture.pure", al.Pure, nil},
		{"fixture.read", al.Read, []string{"fixture.read"}},
	} {
		if err := registry.Register(al.Func{
			Descriptor: al.Spec{Name: fixture.name, Version: "1.0.0", Effect: fixture.effect, Capabilities: fixture.caps, Inputs: al.Ports{"n": al.Int}, Output: al.Int},
			Apply:      apply,
		}); err != nil {
			t.Fatal(err)
		}
	}
	composed := al.New("composed", al.Ports{"n": al.Int})
	composed.Outputs["result"] = composed.Add("pure", "fixture.pure@1.0.0", al.Args{"n": al.Ref("inputs.n")})
	compiler := al.Compiler{
		Atoms:    registry.Snapshot(),
		Formulas: map[string]al.Formula{"fixture.composed@1.0.0": composed},
		Allow:    map[al.Effect]bool{al.Read: true},
	}
	for _, tc := range []struct {
		target string
		code   al.Code
		node   string
	}{
		{"fixture.read@1.0.0", al.Denied, "saved.control"},
		{"fixture.composed@1.0.0", al.Denied, "saved.control"},
		{"fixture.pure@9.0.0", al.Version, "saved.use"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			f, err := Parse([]byte(strings.Replace(source, "TARGET", tc.target, 1)))
			if err != nil {
				t.Fatal(err)
			}
			textPlan, textErr := compiler.Compile(f)
			jsonPlan, jsonErr := compiler.CompileJSON([]byte(strings.Replace(equivalent, "TARGET", tc.target, 1)))
			for _, err := range []error{textErr, jsonErr} {
				var detail *al.Error
				if !errors.As(err, &detail) || detail == nil || detail.Code != tc.code || detail.Stage != "compile" || detail.Node != tc.node {
					t.Fatalf("unexpected policy rejection: %v", err)
				}
			}
			if textPlan != nil || jsonPlan != nil || textErr.Error() != jsonErr.Error() || calls != 0 {
				t.Fatalf("text widened cache authority or produced a partial plan: %v vs %v; calls=%d", textErr, jsonErr, calls)
			}
		})
	}
}
