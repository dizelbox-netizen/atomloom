package textdsl_test

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestFilterPureBundle(t *testing.T) {
	const entry = "loom 1; formula select_rows; input rows: records; filter kept then local.keep@1.0.0(items = $inputs.rows, minimum = 5); output result = $steps.kept;"
	body := `loom bundle 1;
def local.keep@1.0.0 {
 loom 1;
 formula keep;
 input item: object;
 input minimum: int64;
 let n = object.get_int64@1.0.0(object = $inputs.item, field = "n");
 let ok = logic.greater@1.0.0(a = $steps.n,b = $inputs.minimum);
 output keep = $steps.ok;
}
entry { ` + entry + ` }`
	b, e := textdsl.ParseBundle([]byte(body))
	if e != nil {
		t.Fatal(e)
	}
	p, e := b.Compile(al.Compiler{Atoms: std.Registry().Snapshot()})
	if e != nil {
		t.Fatal(e)
	}
	good := al.Inputs{"n": int64(math.MaxInt64), "tag": "keep unchanged"}
	low := al.Inputs{"n": int64(5)}
	rows := []any{good, low, good}
	run := func(rs []any, limit al.Limits) (al.Inputs, error) {
		return p.Execute(context.Background(), al.Inputs{"rows": rs}, limit)
	}
	got, e := run(rows, al.Limits{})
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"result": []any{good, good}}) {
		t.Fatal(got, e)
	}
	got, e = run([]any{}, al.Limits{})
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"result": []any{}}) {
		t.Fatal(got, e)
	}
	if got, e = run([]any{good, al.Inputs{}}, al.Limits{}); got != nil || !al.Is(e, al.Invalid) {
		t.Fatal(got, e)
	}
	if got, e = run(rows, al.Limits{Steps: 2}); got != nil || !al.Is(e, al.Limit) {
		t.Fatal(got, e)
	}
	tooMany := make([]any, al.MaxFilterItems+1)
	for i := range tooMany {
		tooMany[i] = low
	}
	if got, e = run(tooMany, al.Limits{}); got != nil || !al.Is(e, al.Limit) {
		t.Fatal(got, e)
	}
	if _, e = textdsl.Parse([]byte(strings.Replace(entry, "filter kept then", "filter kept workers 2 then", 1))); e == nil {
		t.Fatal("unexpected accepted option")
	}
	f, e := textdsl.Parse([]byte(entry))
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(f)
	if e != nil {
		t.Fatal(e)
	}
	text, e := textdsl.RenderDocumentJSON(raw)
	if e != nil {
		t.Fatal(e)
	}
	round, e := textdsl.Parse(text)
	if e != nil || !reflect.DeepEqual(round, f) {
		t.Fatal(round, e)
	}
}

func TestFilterNativePreflightAndCancel(t *testing.T) {
	var r al.Registry
	var calls []int64
	var cancel context.CancelFunc
	h := func(ctx context.Context, in al.Inputs) (any, error) {
		n := in["item"].(al.Inputs)["n"].(int64)
		calls = append(calls, n)
		if n == 2 {
			cancel()
		}
		return true, nil
	}
	desc := al.Spec{Name: "fixture.keep", Version: "1.0.0", Inputs: al.Ports{"item": al.Object}, Output: al.Bool, Effect: al.Pure}
	if e := r.Register(al.Func{Descriptor: desc, Apply: h}); e != nil {
		t.Fatal(e)
	}
	desc.Name, desc.Effect, desc.Capabilities = "fixture.read", al.Read, []string{"fixture.read"}
	if e := r.Register(al.Func{Descriptor: desc, Apply: h}); e != nil {
		t.Fatal(e)
	}
	compile := func(key string) (*al.Plan, error) {
		f, e := textdsl.Parse([]byte("loom 1; formula native; input rows: records; filter kept then " + key + "@1.0.0(items = $inputs.rows); output result = $steps.kept;"))
		if e != nil {
			return nil, e
		}
		return al.Compile(r.Snapshot(), f)
	}
	if _, e := compile("fixture.read"); !al.Is(e, al.Denied) || len(calls) != 0 {
		t.Fatal(e, calls)
	}
	p, e := compile("fixture.keep")
	if e != nil {
		t.Fatal(e)
	}
	ctx, c := context.WithCancel(context.Background())
	cancel = c
	defer cancel()
	rows := []any{al.Inputs{"n": int64(1)}, al.Inputs{"n": int64(2)}, al.Inputs{"n": int64(3)}}
	if got, e := p.Execute(ctx, al.Inputs{"rows": rows}, al.Limits{}); got != nil || !al.Is(e, al.Canceled) || !reflect.DeepEqual(calls, []int64{1, 2}) {
		t.Fatal(got, e, calls)
	}
}
