package lab

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestIntGridSlotsCompileOnlyExact(t *testing.T) {
	r := new(al.Registry)
	calls := 0
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "test.bin", Version: "1.0.0", Inputs: al.Ports{"left": al.Int, "right": al.Int}, Output: al.Int, Effect: al.Pure}, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return int64(0), nil }}); e != nil {
		t.Fatal(e)
	}
	s := r.Snapshot()
	f := al.New("test", al.Ports{"x": al.Int})
	a := f.Add("literals", "test.bin@1.0.0", al.Args{"left": al.Value(int64(math.MinInt64)), "right": al.Value(int64(math.MaxInt64))})
	f.Outputs["result"] = f.Add("reference", "test.bin@1.0.0", al.Args{"left": a, "right": al.Ref("inputs.x")})
	base, e := json.Marshal(f)
	if e != nil {
		t.Fatal(e)
	}
	p, e := al.Compile(s, f)
	if e != nil {
		t.Fatal(e)
	}
	contract, e := json.Marshal(DraftContract{Description: "synthetic", Inputs: f.Inputs, Outputs: al.Ports{"result": al.Int}, Allow: []string{"test.bin@1.0.0"}})
	if e != nil {
		t.Fatal(e)
	}
	rep, e := InspectIntGridSlots(t.Context(), s, base, chainDigest(base), p.Hash(), contract, chainDigest(contract))
	want := []IntGridSlot{{"literals", "left", "test.bin@1.0.0", "-9223372036854775808"}, {"literals", "right", "test.bin@1.0.0", "9223372036854775807"}}
	if e != nil || calls != 0 || !reflect.DeepEqual(rep.Slots, want) {
		t.Fatal(rep, e, calls)
	}
	if x, e := InspectIntGridSlots(t.Context(), s, base, chainDigest(base), strings.Repeat("0", 64), contract, chainDigest(contract)); al.CodeOf(e) != al.Conflict || len(x.Slots) != 0 || calls != 0 {
		t.Fatal(x, e, calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if x, e := InspectIntGridSlots(ctx, s, base, chainDigest(base), p.Hash(), contract, chainDigest(contract)); al.CodeOf(e) != al.Canceled || len(x.Slots) != 0 || calls != 0 {
		t.Fatal(x, e, calls)
	}
}
