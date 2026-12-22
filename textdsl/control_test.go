package textdsl

import (
	"context"
	"fmt"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestTextControlCompileAndRun(t *testing.T) {
	const program = `loom 1;
 formula branches;
 input enabled: bool;
 input choice: string;
 if first when $inputs.enabled then text.trim@1.0.0 else test.raw@1.0.0(text="  hi  ");
 switch second when $inputs.choice default test.raw@1.0.0 case clean = text.trim@1.0.0(text=$steps.first);
 assert third when true then test.raw@1.0.0(text=$steps.second);
 output result=$steps.third;`
	f, e := Parse([]byte(program))
	if e != nil {
		t.Fatal(e)
	}
	r := std.Registry()
	e = r.Register(al.Func{Descriptor: al.Spec{Name: "test.raw", Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.String, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) { return in["text"], nil }})
	if e != nil {
		t.Fatal(e)
	}
	p, e := (al.Compiler{Atoms: r.Snapshot()}).Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		enabled      bool
		choice, want string
	}{{true, "none", "hi"}, {false, "none", "  hi  "}, {false, "clean", "hi"}} {
		got, e := p.Run(context.Background(), al.Inputs{"enabled": tc.enabled, "choice": tc.choice})
		if e != nil || got["result"] != tc.want {
			t.Fatal(got, e)
		}
	}
}
func TestTextControlErrors(t *testing.T) {
	for _, src := range []string{
		"switch x when \"hi\" default text.trim@1.0.0(text=\"x\");",
		"switch x when \"hi\" default text.trim@1.0.0 case main = text.trim@1.0.0(text=\"x\");",
		"switch x when \"hi\" default text.trim@1.0.0 case a = text.trim@1.0.0 case a = text.trim@1.0.0(text=\"x\");",
		"if x when true then text.trim@1.0.0 else text.trim@1.0.0(text=\"x\", when=true);",
		"assert x when true then text.trim@1.0.0(text=\"x\",);",
		"assert x when truethen text.trim@1.0.0(text=\"x\");",
	} {
		_, e := Parse([]byte("loom 1; formula f;\n" + src + " output y=1;"))
		if !al.Is(e, al.Invalid) || !strings.Contains(e.Error(), "line 2") {
			t.Fatal(src, e)
		}
	}
}

func TestCaseLimitAndComment(t *testing.T) {
	const base = "loom 1; formula f; switch x when \"case then default\"# separator\ndefault text.trim@1.0.0 "
	var b strings.Builder
	b.WriteString(base)
	for j := 0; j < 128; j++ {
		fmt.Fprintf(&b, "case c%d = text.trim@1.0.0 ", j)
	}
	const tail = "(text=\"x\"); output x=$steps.x;"
	if _, e := Parse([]byte(b.String() + tail)); e != nil {
		t.Fatal(e)
	}
	if _, e := Parse([]byte(b.String() + "case extra = text.trim@1.0.0 " + tail)); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}

func TestTextConcurrentControls(t *testing.T) {
	const source = `loom 1;
formula concurrency;
input rows: records;
input left: int64;
input right: int64;
map checked workers 2# workers
  batch 10 rate 100000 collect then sample.check@1.0.0(items = $inputs.rows);
parallel pair workers 2 first integer.add@1.0.0
  case product = integer.multiply@1.0.0(left = $inputs.left, right = $inputs.right);
output checked = $steps.checked;
output pair = $steps.pair;`
	f, err := Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	m, par := f.Steps[0], f.Steps[1]
	if m.Control.Workers != 2 || m.Control.Batch != 10 || m.Control.Rate != 100000 || !m.Control.Collect ||
		par.Control.Workers != 2 || par.Control.Cases["product"] != "integer.multiply@1.0.0" ||
		par.Use != "integer.add@1.0.0" {
		t.Fatal(m, par)
	}
	r := std.Registry()
	err = r.Register(al.Func{
		Descriptor: al.Spec{Name: "sample.check", Version: "1.0.0", Inputs: al.Ports{"item": al.Object}, Output: al.Bool, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			if in["item"].(al.Inputs)["id"] == "invalid" {
				return nil, al.Reject(al.Invalid)
			}
			return true, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := al.Compile(r.Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Run(context.Background(), al.Inputs{"rows": []any{al.Inputs{"id": "valid"}, al.Inputs{"id": "invalid"}}, "left": int64(3), "right": int64(4)})
	if err != nil {
		t.Fatal(err)
	}
	checked := got["checked"].([]any)
	pair := got["pair"].(al.Inputs)
	if len(checked) != 2 || checked[0].(al.Inputs)["value"] != true || checked[1].(al.Inputs)["error"] != string(al.Invalid) ||
		pair["main"] != int64(7) || pair["product"] != int64(12) {
		t.Fatal(got)
	}
}

func TestTextConcurrentControlErrors(t *testing.T) {
	const m = "map x workers 2 batch 10 then number.check@1.0.0"
	const p = "parallel x workers 2 first integer.add@1.0.0"
	for _, tt := range []struct {
		source string
		code   al.Code
	}{
		{strings.Replace(m, "workers 2", "workers 0", 1) + "(items=[]);", al.Limit},
		{strings.Replace(m, "workers 2", "workers 129", 1) + "(items=[]);", al.Limit},
		{strings.Replace(m, "workers 2", "workers -1", 1) + "(items=[]);", al.Invalid},
		{strings.Replace(m, "workers 2", "workers 02", 1) + "(items=[]);", al.Invalid},
		{strings.Replace(m, "2 batch", "2batch", 1) + "(items=[]);", al.Invalid},
		{strings.Replace(m, "batch 10", "batch 0", 1) + "(items=[]);", al.Limit},
		{strings.Replace(m, "batch 10", "batch 10001", 1) + "(items=[]);", al.Limit},
		{strings.Replace(m, "then", "rate 0 then", 1) + "(items=[]);", al.Limit},
		{strings.Replace(m, "then", "rate 100001 then", 1) + "(items=[]);", al.Limit},
		{strings.Replace(m, "then", "collect rate 1 then", 1) + "(items=[]);", al.Invalid},
		{strings.Replace(m, "then", "collect collect then", 1) + "(items=[]);", al.Invalid},
		{strings.Replace(m, "@1.0.0", "", 1) + "(items=[]);", al.Version},
		{m + "();", al.Invalid},
		{m + "(items=[],items=[]);", al.Invalid},
		{m + "(items=[],item={});", al.Invalid},
		{p + "();", al.Invalid},
		{p + " case main = integer.add@1.0.0();", al.Invalid},
		{p + " case a = integer.add@1.0.0 case a = integer.add@1.0.0();", al.Invalid},
		{p + " case a = integer.add();", al.Version},
	} {
		_, e := Parse([]byte("loom 1; formula f;\n" + tt.source + " output y=1;"))
		if !al.Is(e, tt.code) || !strings.Contains(e.Error(), "line 2, column ") {
			t.Fatalf("%q: want %s and coordinates, got %v", tt.source, tt.code, e)
		}
	}
	var b strings.Builder
	b.WriteString("loom 1; formula f; " + p + " ")
	for i := 0; i < 128; i++ {
		fmt.Fprintf(&b, "case b%d = integer.add@1.0.0 ", i)
	}
	const tail = "(left=1,right=2); output y=$steps.x;"
	if _, e := Parse([]byte(b.String() + tail)); e != nil {
		t.Fatal(e)
	}
	if _, e := Parse([]byte(b.String() + "case extra = integer.add@1.0.0 " + tail)); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}
