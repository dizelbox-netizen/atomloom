package atomloom

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestExecutePreviewValuesBoundedSingleRun(t *testing.T) {
	r := new(Registry)
	calls := 0
	add := func(name string, k Kind, value any, err error) {
		t.Helper()
		if e := r.Register(Func{Descriptor: Spec{Name: name, Version: "1.0.0", Inputs: Ports{}, Output: k, Effect: Pure}, Apply: func(context.Context, Inputs) (any, error) { calls++; return value, err }}); e != nil {
			t.Fatal(e)
		}
	}
	add("fixture.exact", Int, int64(math.MinInt64), nil)
	add("fixture.text", String, strings.Repeat("q", 4088), nil)
	add("fixture.big", String, strings.Repeat("q", 4096), nil)
	add("fixture.payload", Null, nil, nil)
	add("fixture.fail", Int, nil, Reject(Failed))
	f := New("inspect", Ports{})
	f.Outputs["exact"] = f.Add("leading", "fixture.exact@1.0.0", Args{})
	f.Add("large", "fixture.big@1.0.0", Args{}, "leading")
	prev := "large"
	for i := 0; i < 9; i++ {
		id := fmt.Sprintf("value%d", i)
		f.Add(id, "fixture.text@1.0.0", Args{}, prev)
		prev = id
	}
	f.Add("last", "fixture.payload@1.0.0", Args{}, prev)
	p, e := Compile(r.Snapshot(), f)
	if e != nil {
		t.Fatal(e)
	}
	out, rows, e := p.ExecutePreviewValues(context.Background(), Inputs{}, Limits{})
	if e != nil || calls != 12 || out["exact"] != int64(math.MinInt64) || len(rows) != 12 ||
		rows[0].JSON != "-9223372036854775808" || rows[1].Status != "too_large" || rows[1].JSON != "" ||
		rows[10].Status != "budget_exhausted" || rows[11].JSON != "null" {
		t.Fatal(out, len(rows), calls, e)
	}
	f.Add("failure", "fixture.fail@1.0.0", Args{}, "last")
	p, e = Compile(r.Snapshot(), f)
	if e != nil {
		t.Fatal(e)
	}
	out, rows, e = p.ExecutePreviewValues(context.Background(), Inputs{}, Limits{})
	if CodeOf(e) != Failed || out != nil || rows != nil {
		t.Fatal(out, rows, e)
	}
	n := calls
	_, _, e = p.ExecutePreviewValues(context.Background(), Inputs{}, Limits{Checkpoint: &Checkpoint{}})
	if CodeOf(e) != Denied || calls != n {
		t.Fatal(e, calls)
	}
	sub := New("callee", Ports{})
	sub.Outputs["x"] = sub.Add("one", "fixture.exact@1.0.0", Args{})
	parent := New("outer", Ports{})
	parent.Outputs["x"] = parent.Add("nested", "fixture.callee@1.0.0", Args{})
	p, e = (Compiler{Atoms: r.Snapshot(), Formulas: map[string]Formula{"fixture.callee@1.0.0": sub}}).Compile(parent)
	if e != nil {
		t.Fatal(e)
	}
	_, _, e = p.ExecutePreviewValues(context.Background(), Inputs{}, Limits{})
	if CodeOf(e) != Denied || calls != n {
		t.Fatal(e, calls)
	}
}
