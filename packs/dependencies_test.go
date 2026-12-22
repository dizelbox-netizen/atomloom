package packs_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/std"
)

func pinnedSource(raw []byte) packs.PinnedSource {
	return packs.PinnedSource{Bytes: raw, SHA256: fmt.Sprintf("%x", sha256.Sum256(raw))}
}

func callAll(keys ...string) al.Formula {
	f := al.New("requirements", al.Ports{})
	for i, key := range keys {
		id := fmt.Sprintf("step%d", i)
		f.Outputs[id] = f.Add(id, key, al.Args{})
	}
	return f
}

func TestPlanPinnedInstallDiamond(t *testing.T) {
	var calls atomic.Int32
	r := std.Registry()
	if e := r.Register(al.Func{
		Descriptor: al.Spec{Name: "native.fixture", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Int, Effect: al.Pure},
		Apply:      func(context.Context, al.Inputs) (any, error) { calls.Add(1); return int64(7), nil },
	}); e != nil {
		t.Fatal(e)
	}
	s := r.Snapshot()
	a := pinnedSource(bundle(t, "foundations@1.0.0", map[string]al.Formula{"foundations.out@1.0.0": callAll("native.fixture@1.0.0")}))
	b := pinnedSource(bundle(t, "b-layer@1.0.0", map[string]al.Formula{"b-layer.out@1.0.0": callAll("foundations.out@1.0.0")}))
	c := pinnedSource(bundle(t, "c-layer@1.0.0", map[string]al.Formula{"c-layer.out@1.0.0": callAll("foundations.out@1.0.0")}))
	d := pinnedSource(bundle(t, "a-final@1.0.0", map[string]al.Formula{"a-final.out@1.0.0": callAll("b-layer.out@1.0.0", "c-layer.out@1.0.0")}))
	source := []packs.PinnedSource{d, c, b, a}
	rep, e := packs.PlanPinnedInstall(s, source)
	if e != nil || !rep.Ready || len(rep.Issues) != 0 || calls.Load() != 0 {
		t.Fatalf("plan %+v error=%v calls=%d", rep, e, calls.Load())
	}
	wantOrder := []string{"foundations@1.0.0", "b-layer@1.0.0", "c-layer@1.0.0", "a-final@1.0.0"}
	if !reflect.DeepEqual(rep.Order, wantOrder) {
		t.Fatalf("order %v", rep.Order)
	}
	wantDeps := []packs.PackDependencies{
		{Pack: "a-final@1.0.0", ManifestSHA256: d.SHA256, Requires: []string{"b-layer@1.0.0", "c-layer@1.0.0"}},
		{Pack: "b-layer@1.0.0", ManifestSHA256: b.SHA256, Requires: []string{"foundations@1.0.0"}},
		{Pack: "c-layer@1.0.0", ManifestSHA256: c.SHA256, Requires: []string{"foundations@1.0.0"}},
		{Pack: "foundations@1.0.0", ManifestSHA256: a.SHA256, Requires: []string{}},
	}
	if !reflect.DeepEqual(rep.Dependencies, wantDeps) {
		t.Fatalf("requires %#v", rep.Dependencies)
	}
	slices.Reverse(source)
	again, e := packs.PlanPinnedInstall(s, source)
	if e != nil || !reflect.DeepEqual(rep, again) {
		t.Fatalf("non-deterministic %+v %v", again, e)
	}
	lib := packs.New(s)
	byID := map[string]packs.PinnedSource{wantOrder[0]: a, wantOrder[1]: b, wantOrder[2]: c, wantOrder[3]: d}
	for _, key := range rep.Order {
		src := byID[key]
		if e := lib.InstallPinned(src.Bytes, src.SHA256); e != nil {
			t.Fatal(e)
		}
	}
	p, ok := lib.Lookup("a-final.out@1.0.0")
	if !ok {
		t.Fatal("plan did not install")
	}
	got, e := p.Run(context.Background(), al.Inputs{})
	if e != nil || len(got) != 2 || calls.Load() != 2 {
		t.Fatalf("planned order did not run: %+v %v", got, e)
	}
}

func TestPlanPinnedInstallFailureMatrix(t *testing.T) {
	r := std.Registry()
	if e := r.Register(al.Func{
		Descriptor: al.Spec{Name: "native.denied", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Int, Effect: al.Read, Capabilities: []string{"local.read"}},
		Apply: func(context.Context, al.Inputs) (any, error) {
			t.Fatal("compatibility planner invoked read")
			return nil, nil
		},
	}); e != nil {
		t.Fatal(e)
	}
	s := r.Snapshot()
	pack := func(id, key string, f al.Formula) packs.PinnedSource {
		return pinnedSource(bundle(t, id, map[string]al.Formula{key: f}))
	}
	a := pack("base@1.0.0", "base.out@1.0.0", constant(2))
	b := pack("exact@1.0.0", "exact.out@1.0.0", callAll("base.out@2.0.0"))
	f := al.New("branches", al.Ports{})
	f.Outputs["out"] = f.Block("step", "base.out@1.0.0", al.Args{"when": al.Value(true)}, al.Control{Op: "if", Cases: map[string]string{"else": "native.denied@1.0.0"}})
	branches := pack("branch@1.0.0", "branch.out@1.0.0", f)
	report, e := packs.PlanPinnedInstall(s, []packs.PinnedSource{branches, b, a})
	want := []packs.DependencyIssue{
		{Pack: "branch@1.0.0", Operation: "branch.out@1.0.0", Required: "native.denied@1.0.0", Stage: "resolve", Code: al.Denied},
		{Pack: "exact@1.0.0", Operation: "exact.out@1.0.0", Required: "base.out@2.0.0", Stage: "resolve", Code: al.Version},
	}
	if e != nil || report.Ready || len(report.Order) != 0 || !reflect.DeepEqual(report.Issues, want) {
		t.Fatalf("static errors %+v %v", report, e)
	}
	left := pack("left@1.0.0", "left.out@1.0.0", callAll("right.out@1.0.0"))
	right := pack("right@1.0.0", "right.out@1.0.0", callAll("left.out@1.0.0"))
	blocked := pack("blocked@1.0.0", "blocked.out@1.0.0", callAll("left.out@1.0.0"))
	report, e = packs.PlanPinnedInstall(s, []packs.PinnedSource{left, right, blocked})
	want = []packs.DependencyIssue{
		{Pack: "blocked@1.0.0", Stage: "blocked_by_cycle", Code: al.Conflict},
		{Pack: "left@1.0.0", Stage: "dependency_cycle", Code: al.Conflict},
		{Pack: "right@1.0.0", Stage: "dependency_cycle", Code: al.Conflict},
	}
	if e != nil || report.Ready || !reflect.DeepEqual(report.Issues, want) {
		t.Fatalf("cycle %+v %v", report, e)
	}
	bad := pack("bad@1.0.0", "bad.out@1.0.0", callAll("text.trim@1.0.0"))
	report, e = packs.PlanPinnedInstall(s, []packs.PinnedSource{bad})
	if e != nil || report.Ready || len(report.Issues) != 1 || report.Issues[0].Stage != "compile" || report.Issues[0].Code != al.Invalid {
		t.Fatalf("bad signature %+v %v", report, e)
	}
	tampered := packs.PinnedSource{Bytes: append(slices.Clone(a.Bytes), ' '), SHA256: a.SHA256}
	collidingVersion := pack("base@2.0.0", "base.out@1.0.0", constant(4))
	nativeCollision := pack("text@2.0.0", "text.trim@1.0.0", constant(4))
	limit := make([]packs.PinnedSource, 33)
	for _, v := range []struct {
		input []packs.PinnedSource
		code  al.Code
	}{
		{[]packs.PinnedSource{tampered}, al.Conflict},
		{[]packs.PinnedSource{a, a}, al.Conflict},
		{[]packs.PinnedSource{a, collidingVersion}, al.Conflict},
		{[]packs.PinnedSource{nativeCollision}, al.Conflict},
		{[]packs.PinnedSource{{Bytes: a.Bytes, SHA256: strings.ToUpper(a.SHA256)}}, al.Invalid},
		{limit, al.Limit},
	} {
		if rep, e := packs.PlanPinnedInstall(s, v.input); !al.Is(e, v.code) || rep.Ready {
			t.Fatalf("wanted %s got %+v %v", v.code, rep, e)
		}
	}
}
