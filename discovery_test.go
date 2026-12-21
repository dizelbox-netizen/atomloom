package atomloom_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDiscoveryAndValidationDoNotExecute(t *testing.T) {
	var r al.Registry
	a := echo()
	calls := 0
	a.Apply = func(context.Context, al.Inputs) (any, error) {
		calls++
		return int64(1), nil
	}
	if err := r.Register(a); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	f := formula()
	raw, _ := json.Marshal(f)
	if err := c.ValidateJSON(raw); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(f); err != nil {
		t.Fatal(err)
	}
	p, err := c.CompileJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	other, err := c.Compile(f)
	if err != nil || p.Hash() != other.Hash() || p.Name() != f.Name {
		t.Fatal(err)
	}
	delete(p.Inputs(), "x")
	if err = p.ValidateInputs(al.Inputs{"x": 2}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []al.Inputs{nil, {"x": "private value"}, {"other": 2}, {"x": 2, "extra": true}} {
		err = p.ValidateInputs(bad)
		_, runErr := p.Run(context.Background(), bad)
		if !al.Is(err, al.Invalid) || !al.Is(runErr, al.Invalid) || err.Error() != runErr.Error() {
			t.Fatal(err, runErr)
		}
	}
	if err := c.ValidateJSON([]byte(`{"schema":1,"schema":1}`)); !al.Is(err, al.Invalid) {
		t.Fatal(err)
	}
	f.Steps[0].With["n"] = al.Ref("inputs.missing")
	var detail *al.Error
	if !errors.As(c.Validate(f), &detail) || detail.Node != "end.with.n" {
		t.Fatal(detail)
	}
	if calls != 0 {
		t.Fatalf("validation executed %d handlers", calls)
	}
}

func TestCatalogIsolationAndNestedCapabilities(t *testing.T) {
	var r al.Registry
	a := echo()
	a.Descriptor.Effect = al.Read
	a.Descriptor.Capabilities = []string{"data.read"}
	if err := r.Register(a); err != nil {
		t.Fatal(err)
	}
	f := al.New("parent", al.Ports{"x": al.Int})
	f.Outputs["value"] = f.Add("child", "demo.child@1.0.0", al.Args{"x": al.Ref("inputs.x")})
	c := al.Compiler{Atoms: r.Snapshot(), Formulas: map[string]al.Formula{"demo.child@1.0.0": formula()}}
	if !al.Is(c.Validate(f), al.Denied) {
		t.Fatal("default ceiling")
	}
	c.Allow = map[al.Effect]bool{al.Read: true}
	p, err := c.Compile(f)
	if err != nil || !slices.Equal(p.Capabilities(), []string{"data.read"}) {
		t.Fatal(err)
	}
	if got := c.Catalog(); !slices.Equal(got.Effects, []al.Effect{al.Pure, al.Read}) || len(got.Formulas) != 1 {
		t.Fatal(got)
	}
	baseline, _ := json.Marshal(c.Catalog())
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v := c.Catalog()
			delete(v.Atoms[0].Inputs, "n")
			for _, op := range v.Operators {
				clear(op.With)
				clear(op.Required)
				clear(op.Optional)
			}
			clear(al.Schema())
			if got, _ := json.Marshal(c.Catalog()); !bytes.Equal(got, baseline) || !json.Valid(al.Schema()) {
				t.Error("catalog was mutated")
			}
		}()
	}
	wg.Wait()
}

func TestOperatorCatalogMatchesSchema(t *testing.T) {
	type property struct {
		Enum []string `json:"enum"`
	}
	type alternative struct {
		Properties map[string]property `json:"properties"`
		Required   []string            `json:"required"`
	}
	var schema struct {
		Properties struct {
			Steps struct {
				Items struct {
					Properties struct{ Control struct{ OneOf []alternative } }
				}
			}
		}
	}
	if err := json.Unmarshal(al.Schema(), &schema); err != nil {
		t.Fatal(err)
	}
	byName := map[string]alternative{}
	for _, alt := range schema.Properties.Steps.Items.Properties.Control.OneOf {
		for _, name := range alt.Properties["op"].Enum {
			byName[name] = alt
		}
	}
	if len(byName) != len(al.Operators()) || len(byName) == 0 {
		t.Fatal("schema drift")
	}
	for _, op := range al.Operators() {
		alt, ok := byName[op.Name]
		required := append([]string{"op"}, op.Required...)
		fields := append(slices.Clone(required), op.Optional...)
		slices.Sort(fields)
		slices.Sort(required)
		slices.Sort(alt.Required)
		if !ok || op.Summary == "" || !slices.Equal(fields, slices.Sorted(maps.Keys(alt.Properties))) || !slices.Equal(alt.Required, required) {
			t.Errorf("schema drift for %s", op.Name)
		}
	}
}

func TestValidateBranchDiagnostics(t *testing.T) {
	var r al.Registry
	if err := r.Register(echo()); err != nil {
		t.Fatal(err)
	}
	f := formula()
	f.Steps[0].Control = &al.Control{Op: "if", Cases: map[string]string{"else": "test.missing@1.0.0"}}
	f.Steps[0].With["when"] = al.Value(true)
	var detail *al.Error
	err := (al.Compiler{Atoms: r.Snapshot()}).Validate(f)
	if !errors.As(err, &detail) || detail.Code != al.Version || detail.Node != "end.control.cases.else" {
		t.Fatal(err)
	}
}
