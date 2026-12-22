package textdsl

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestTextTimeoutCanonicalParity(t *testing.T) {
	const text = `loom 1;
formula bounded;
input number: int64;
timeout selected within_ms 250# a comment is trivia
  then integer.add@1.0.0(left = $inputs.number, right = 1);
output result = $steps.selected;`
	const document = `{
		"schema":1, "name":"bounded", "inputs":{"number":"int64"},
		"steps":[{"id":"selected","use":"integer.add@1.0.0",
			"with":{"left":{"ref":"inputs.number"},"right":{"value":1}},
			"control":{"op":"timeout","timeout_ms":250}}],
		"outputs":{"result":{"ref":"steps.selected"}}
	}`
	f, err := Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	step := f.Steps[0]
	if step.Control == nil || step.Control.Op != "timeout" || step.Control.TimeoutMS != 250 ||
		len(step.With) != 2 || step.Use != "integer.add@1.0.0" {
		t.Fatalf("timeout changed the operation's native call shape: %+v", step)
	}
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	fromText, err := c.Compile(f)
	if err != nil {
		t.Fatal(err)
	}
	fromJSON, err := c.CompileJSON([]byte(document))
	if err != nil {
		t.Fatal(err)
	}
	if fromText.Hash() != fromJSON.Hash() || !bytes.Equal(fromText.Canonical(), fromJSON.Canonical()) {
		t.Fatalf("JSON/text mismatch:\n%s\n%s", fromText.Canonical(), fromJSON.Canonical())
	}
	for _, plan := range []*al.Plan{fromText, fromJSON} {
		result, err := plan.Run(context.Background(), al.Inputs{"number": int64(math.MaxInt64 - 1)})
		if err != nil || result["result"] != int64(math.MaxInt64) {
			t.Fatalf("unexpected timed output: %#v (%v)", result, err)
		}
	}
	changed, err := Parse([]byte(strings.Replace(text, "250#", "251#", 1)))
	if err != nil {
		t.Fatal(err)
	}
	different, err := c.Compile(changed)
	if err != nil || different.Hash() == fromText.Hash() {
		t.Fatalf("timeout literal did not distinguish plan identity: %v", err)
	}
}

func TestTextTimeoutLiteralAndArgumentRejections(t *testing.T) {
	const head = "loom 1; formula bounded; input n: int64;\n"
	const tail = " output result=$steps.x;"
	for _, ms := range []int{1, 30000} {
		source := fmt.Sprintf("timeout x within_ms# separated\n%d then integer.add@1.0.0(left=$inputs.n,right=1);", ms)
		f, err := Parse([]byte(head + source + tail))
		if err != nil || f.Steps[0].Control.TimeoutMS != ms {
			t.Fatalf("boundary %d did not parse: %v", ms, err)
		}
	}
	for _, tt := range []struct {
		source string
		code   al.Code
	}{
		{"timeout x within_ms 0 then integer.add@1.0.0(left=1,right=2);", al.Limit},
		{"timeout x within_ms 30001 then integer.add@1.0.0(left=1,right=2);", al.Limit},
		{"timeout x within_ms 999999999999999999999999 then integer.add@1.0.0(left=1,right=2);", al.Limit},
		{"timeout x within_ms -1 then integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"timeout x within_ms +1 then integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"timeout x within_ms 01 then integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"timeout x within_ms 1.0 then integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"timeout x within_ms 1e2 then integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"timeout x within_ms $inputs.n then integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"timeout x within_ms \"1\" then integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"timeout x within_ms 1then integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"timeout x within_ms1 then integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"timeout x within_ms 1 integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"timeout x within_ms 1 then integer.add(left=1,right=2);", al.Version},
		{"timeout x within_ms 1 then integer.add@1.0.0(left=1,left=2);", al.Invalid},
		{"timeout x within_ms 1 then integer.add@1.0.0(left=1,right=2,);", al.Invalid},
	} {
		t.Run(tt.source, func(t *testing.T) {
			_, err := Parse([]byte(head + tt.source + tail))
			if !al.Is(err, tt.code) || !strings.Contains(err.Error(), "parse line 2, column ") {
				t.Fatalf("wanted %s and source coordinates, got %v", tt.code, err)
			}
		})
	}
}

func TestTextTimeoutStillRequiresExactPureTypedTarget(t *testing.T) {
	r := std.Registry()
	called := false
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.read", Version: "1.0.0", Inputs: al.Ports{"name": al.String},
			Output: al.String, Effect: al.Read, Capabilities: []string{"fixture.read"}},
		Apply: func(context.Context, al.Inputs) (any, error) { called = true; return "", nil },
	}); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		op   string
		code al.Code
	}{
		{"fixture.read@1.0.0(name=\"x\")", al.Denied},
		{"integer.add@1.9.0(left=1,right=2)", al.Version},
		{"integer.add@1.0.0(left=\"1\",right=2)", al.Invalid},
	} {
		f, err := Parse([]byte("loom 1; formula bounded; timeout x within_ms 20 then " + tt.op + "; output result=$steps.x;"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = al.Compile(r.Snapshot(), f); !al.Is(err, tt.code) || called {
			t.Fatalf("wanted %s at compile, target called=%t, got %v", tt.code, called, err)
		}
	}
}
