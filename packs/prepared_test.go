package packs_test

import (
	"context"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
)

func TestPreparePinnedInstallExactManualParity(t *testing.T) {
	var registry al.Registry
	calls := 0
	if err := registry.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.exact", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			return in["n"], nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	const rootKey, targetKey = "root.read@1.0.0", "dependent.read@1.0.0"
	foundation := al.New("foundation", al.Ports{"n": al.Int})
	foundation.Outputs["value"] = foundation.Add("exact", "fixture.exact@1.0.0", al.Args{"n": al.Ref("inputs.n")})
	dependent := al.New("dependent", al.Ports{"n": al.Int})
	dependent.Outputs["result"] = dependent.Add("read", rootKey, al.Args{"n": al.Ref("inputs.n")})
	first := pinnedSource(bundle(t, "root@1.0.0", map[string]al.Formula{rootKey: foundation}))
	second := pinnedSource(bundle(t, "dependent@1.0.0", map[string]al.Formula{targetKey: dependent}))
	reversed := []packs.PinnedSource{second, first}

	snapshot := registry.Snapshot()
	report, prepared, err := packs.PreparePinnedInstall(snapshot, reversed)
	if err != nil || !report.Ready || prepared == nil || calls != 0 {
		t.Fatalf("prepare did not isolate compilation: %+v %v calls=%d", report, err, calls)
	}
	inspection, err := packs.PlanPinnedInstall(snapshot, reversed)
	if err != nil || !reflect.DeepEqual(report, inspection) || !slices.Equal(report.Order, []string{"root@1.0.0", "dependent@1.0.0"}) {
		t.Fatalf("prepared report did not match inspection: %+v %+v %v", report, inspection, err)
	}
	manual := packs.New(snapshot)
	if err := manual.InstallPinned(second.Bytes, second.SHA256); !al.Is(err, al.Version) {
		t.Fatalf("manual mode unexpectedly reordered dependencies: %v", err)
	}
	for _, source := range []packs.PinnedSource{first, second} {
		if err := manual.InstallPinned(source.Bytes, source.SHA256); err != nil {
			t.Fatal(err)
		}
	}
	got, found := prepared.Lookup(targetKey)
	want, present := manual.Lookup(targetKey)
	if !found || !present || got.Hash() != want.Hash() {
		t.Fatal("prepared operation changed original ordered-install plan identity")
	}
	for _, key := range []string{"fixture.exact@1.0.0", "dependent.read", "dependent.read@2.0.0"} {
		if _, ok := prepared.Lookup(key); ok {
			t.Fatalf("prepared handle unexpectedly returned %q", key)
		}
	}

	// The prepared handle owns its compiled graph, not the supplied byte slice.
	clear(first.Bytes)
	clear(second.Bytes)
	for _, n := range []int64{math.MinInt64, math.MaxInt64} {
		out, err := got.Run(context.Background(), al.Inputs{"n": n})
		if err != nil || !reflect.DeepEqual(out, al.Inputs{"result": al.Inputs{"value": n}}) {
			t.Fatalf("detached execution did not preserve an integer boundary: %+v %v", out, err)
		}
	}
	if calls != 2 {
		t.Fatalf("unexpected operation invocations: %d", calls)
	}
}

func TestPreparePinnedInstallNeverYieldsPartialLibrary(t *testing.T) {
	var registry al.Registry
	if err := registry.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.read", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Int, Effect: al.Read, Capabilities: []string{"fixture.read"}},
		Apply: func(context.Context, al.Inputs) (any, error) {
			t.Fatal("planning cannot invoke forbidden handler")
			return nil, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	makeSource := func(id string, f al.Formula) packs.PinnedSource {
		return pinnedSource(bundle(t, id+"@1.0.0", map[string]al.Formula{id + ".op@1.0.0": f}))
	}
	good := makeSource("good", constant(42))
	missing := makeSource("missing", callAll("unknown.op@1.0.0"))
	a := makeSource("a", callAll("b.op@1.0.0"))
	b := makeSource("b", callAll("a.op@1.0.0"))
	conditional := al.New("conditional", al.Ports{})
	conditional.Outputs["out"] = conditional.Block("selected", "good.op@1.0.0", al.Args{"when": al.Value(true)}, al.Control{Op: "if", Cases: map[string]string{"else": "fixture.read@1.0.0"}})
	forbidden := makeSource("forbidden", conditional)
	wrong := good
	wrong.SHA256 = strings.Repeat("f", 64)
	for _, test := range []struct {
		name      string
		sources   []packs.PinnedSource
		want      al.Code
		hardError bool
	}{
		{"missing", []packs.PinnedSource{good, missing}, al.Version, false},
		{"cycle", []packs.PinnedSource{good, a, b}, al.Conflict, false},
		{"unselected effect", []packs.PinnedSource{good, forbidden}, al.Denied, false},
		{"duplicate", []packs.PinnedSource{good, good}, al.Conflict, true},
		{"wrong pin", []packs.PinnedSource{wrong}, al.Conflict, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			report, prepared, err := packs.PreparePinnedInstall(registry.Snapshot(), test.sources)
			if prepared != nil || report.Ready || len(report.Order) != 0 {
				t.Fatalf("partially prepared inventory: %+v %v", report, err)
			}
			if test.hardError {
				if !al.Is(err, test.want) {
					t.Fatalf("incorrect hard rejection: %v", err)
				}
			} else if err != nil || len(report.Issues) == 0 || report.Issues[0].Code != test.want {
				t.Fatalf("incorrect structured rejection: %+v %v", report, err)
			}
		})
	}
}
