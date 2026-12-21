package lab

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

type model string

func (m model) Propose(context.Context, string, []al.Spec, json.RawMessage) ([]byte, error) {
	return []byte(m), nil
}

func TestReplay(t *testing.T) {
	now := time.Unix(1, 0)
	a := al.Spec{Name: "example.read", Effect: al.Read, Version: "1.0.0"}
	in := al.Inputs{"x": 1}
	s := Scenario{Schema: 1, State: "initial", Allowed: []string{a.Key()}, Observations: []Observation{{a.Name, a.Version, Key(in), "initial", now, []byte("true")}}}
	if _, e := s.Replay(a, in, now.Add(-1)); !errors.Is(e, ErrReplayMiss) {
		t.Fatal(e)
	}
	if _, e := s.Replay(a, nil, now); !errors.Is(e, ErrReplayMiss) {
		t.Fatal(e)
	}
	if v, e := s.Replay(a, in, now); e != nil || v != true {
		t.Fatal(e)
	}
	a.Effect = al.External
	if _, e := s.Replay(a, in, now); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	if (Metrics{Cases: 10, ProperReview: 10}).Eligible(0, 0) {
		t.Fatal("no coverage")
	}
}

func TestInfer(t *testing.T) {
	s := std.Registry().Snapshot()
	var traces []Trace
	for _, id := range []string{" A ", " B ", " C "} {
		traces = append(traces, Trace{al.Inputs{"id": id}, []TraceStep{{"clean", "text.trim@1.0.0", al.Inputs{"text": id}, map[string]string{"text": "inputs.id"}}}})
	}
	f, gaps := Infer(s, traces)
	if len(gaps) > 0 {
		t.Fatal(gaps)
	}
	p, e := al.Compile(s, f)
	if e != nil {
		t.Fatal(e)
	}
	out, e := p.Run(context.Background(), al.Inputs{"id": " D "})
	if e != nil || out["result"] != "D" {
		t.Fatal(out, e)
	}
	traces[2].Steps[0].From = nil
	if _, gaps = Infer(s, traces); len(gaps) == 0 {
		t.Fatal("inconsistent trace")
	}
	b, _ := json.Marshal(f)
	for _, m := range []model{model(b), model("bad")} {
		_, err := Propose(context.Background(), m, "trim", s, nil)
		if (m == "bad") != (err != nil) {
			t.Fatal(err)
		}
	}
}

func TestGrid(t *testing.T) {
	s := Catalog()
	var count int
	if e := (Grid{}).Candidates(func(f al.Formula) error { count++; return al.Validate(s, f) }); e != nil || count != 216 {
		t.Fatal(count, e)
	}
	o := Options{3, 2, 2, 1, 2}
	if o.Mutate(42) == o || o.Mutate(42) != o.Mutate(42) {
		t.Fatal()
	}
	var set []Scenario
	b, e := os.ReadFile("testdata/validation.json")
	if e != nil || json.Unmarshal(b, &set) != nil {
		t.Fatal(e)
	}
	old, _ := al.Compile(s, o.Formula(false))
	next, _ := al.Compile(s, o.Formula(true))
	if Evaluate(context.Background(), old, set).Wrong != 1 || !Evaluate(context.Background(), next, set).Eligible(1, 0.5) {
		t.Fatal("regression")
	}
}

func TestEvaluationNeverCallsLiveAdapters(t *testing.T) {
	var r al.Registry
	spec := al.Spec{Name: "example.snapshot", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Object, Effect: al.Read, Capabilities: []string{"example.read"}}
	if e := r.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("live call"); return nil, nil }}); e != nil {
		t.Fatal(e)
	}
	f := al.New("replay", al.Ports{})
	f.Outputs["result"] = f.Add("read", spec.Key(), al.Args{})
	p, e := (al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}}).Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Unix(200, 0)
	scenario := Scenario{Schema: 1, AsOf: now, Allowed: []string{spec.Key()}, Expected: al.Inputs{"decision": "ok"},
		Observations: []Observation{{Operation: spec.Name, Version: spec.Version, At: now, Key: Key(al.Inputs{}), Reply: []byte("{\"decision\":\"ok\"}")}}}
	evaluate := func() Metrics { return Evaluate(context.Background(), p, []Scenario{scenario}) }
	if m := evaluate(); m.Correct != 1 || m.Tools != 1 {
		t.Fatal(m)
	}
	scenario.AsOf = now.Add(-time.Second)
	if m := evaluate(); m.Missing != 1 || m.Eligible(0, 0) {
		t.Fatal(m)
	}
	scenario.Allowed = nil
	if m := evaluate(); m.Violations != 1 {
		t.Fatal(m)
	}
}
