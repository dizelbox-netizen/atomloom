package atomloom_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func formula() al.Formula {
	f := al.New("example", al.Ports{"x": al.Int})
	f.Outputs["answer"] = f.Add("end", echo().Spec().Key(), al.Args{"n": al.Ref("steps.start")})
	f.Add("other", echo().Spec().Key(), al.Args{"n": al.Value(0)})
	f.Add("start", echo().Spec().Key(), al.Args{"n": al.Ref("inputs.x")})
	return f
}

func TestCompile(t *testing.T) {
	var r al.Registry
	r.Register(echo())
	s := r.Snapshot()
	f := formula()
	p, e := al.Compile(s, f)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(f)
	doc, e := al.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	q, e := al.Compile(s, doc)
	if e != nil || q.Hash() != p.Hash() {
		t.Fatal(e)
	}
	f.Steps[0].With["n"] = al.Ref("steps.none")
	p.Explain().Nodes[0].Atom.Inputs["n"] = al.String
	if e = al.Validate(s, f); e == nil {
		t.Fatal("unknown")
	}
	if _, e = p.Run(context.Background(), al.Inputs{"x": "wrong"}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	var w sync.WaitGroup
	for i := range 32 {
		w.Add(1)
		go func() {
			defer w.Done()
			v, e := p.Run(context.Background(), al.Inputs{"x": i})
			if e != nil || v["answer"] != int64(i) {
				t.Error(e, v)
			}
		}()
	}
	w.Wait()
	f = formula()
	f.Steps[2].Depends = []string{"other"}
	f.Steps[1].Depends = []string{"end"}
	if e = al.Validate(s, f); e == nil || !strings.Contains(e.Error(), "start") {
		t.Fatal(e)
	}
	f = formula()
	f.Outputs["bad"] = al.Ref("steps.none")
	if al.Validate(s, f) == nil {
		t.Fatal("output")
	}
	f = formula()
	f.Steps[1].With["n"] = al.Value(false)
	if al.Validate(s, f) == nil {
		t.Fatal("type")
	}
	for _, doc := range []string{string(raw) + "{}", strings.Replace(string(raw), `"name"`, `"name":"bad","name"`, 1), strings.Replace(string(raw), `"name"`, `"Name"`, 1), strings.Replace(string(raw), `"ref"`, `"value":false,"ref"`, 1)} {
		if _, e := al.Parse([]byte(doc)); e == nil {
			t.Fatal(doc)
		}
	}
}

func FuzzParse(f *testing.F) {
	b, _ := json.Marshal(formula())
	f.Add(b)
	f.Add([]byte("{}"))
	f.Add([]byte("null"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if x, e := al.Parse(b); e == nil {
			y, e := json.Marshal(x)
			if e != nil {
				t.Fatal(e)
			}
			if len(y) <= 1<<20 {
				if _, e = al.Parse(y); e != nil {
					t.Fatal(e)
				}
			}
		}
	})
}

func TestStandalone(t *testing.T) {
	var r al.Registry
	r.Register(echo())
	c := al.Compiler{Atoms: r.Snapshot()}
	v, e := c.Invoke(context.Background(), echo().Spec().Key(), al.Inputs{"n": 4}, al.Limits{})
	if e != nil || v != int64(4) {
		t.Fatal(v, e)
	}
	f := formula()
	f.Steps[0].Use = "unavailable@1.0.0"
	if gaps := c.Gaps(f, nil); len(gaps) != 1 || gaps[0].Reason != al.Version {
		t.Fatal(gaps)
	}
}

func TestResume(t *testing.T) {
	var r al.Registry
	r.Register(echo())
	p, _ := al.Compile(r.Snapshot(), formula())
	cp := &al.Checkpoint{}
	ctx, stop := context.WithCancel(context.Background())
	in := al.Inputs{"x": 9}
	_, e := p.Execute(ctx, in, al.Limits{Checkpoint: cp, OnStep: func(string, int, int) { stop() }})
	if !al.Is(e, al.Canceled) || len(cp.Results) != 1 {
		t.Fatal(e)
	}
	if _, e = p.Execute(context.Background(), al.Inputs{"x": 10}, al.Limits{Checkpoint: cp}); !al.Is(e, al.Conflict) {
		t.Fatal("input drift")
	}
	v, e := p.Execute(context.Background(), in, al.Limits{Checkpoint: cp})
	if e != nil || v["answer"] != int64(9) || cp.Steps != 3 {
		t.Fatal(e, v, cp)
	}
}
