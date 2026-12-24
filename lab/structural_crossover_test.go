package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const crossoverReceiverText = `loom 1;
formula receiver;
input x: int64;
let cross_1 = fixture.add@1.0.0(left=$inputs.x,right=1);
let obsolete = fixture.add@1.0.0(left=$inputs.x,right=2);
let target = fixture.add@1.0.0(left=$steps.cross_1,right=$steps.obsolete);
let main = fixture.mul@1.0.0(left=$steps.target,right=3);
let keep = fixture.add@1.0.0(left=$steps.cross_1,right=7);
output result=$steps.main;
output independent=$steps.keep;
`
const crossoverDonorText = `loom 1;
formula donor;
input u: int64;
input v: int64;
let a = fixture.add@1.0.0(left=$inputs.u,right=-2);
let b = fixture.add@1.0.0(left=$inputs.v,right=4);
let root = fixture.mul@1.0.0(left=$steps.a,right=$steps.b);
let unrelated = fixture.add@1.0.0(left=$inputs.v,right=10);
output result=$steps.root;
output ignored=$steps.unrelated;
`

func TestStructuralCrossoverGraphAndOracle(t *testing.T) {
	reg := new(al.Registry)
	var calls atomic.Int64
	for _, name := range []string{"fixture.add", "fixture.mul"} {
		e := reg.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"left": al.Int, "right": al.Int}, Output: al.Int, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			a, b := in["left"].(int64), in["right"].(int64)
			if name == "fixture.mul" {
				return a * b, nil
			}
			return a + b, nil
		}})
		if e != nil {
			t.Fatal(e)
		}
	}
	s := reg.Snapshot()
	load := func(text string) *al.Plan {
		t.Helper()
		f, e := textdsl.Parse([]byte(text))
		if e != nil {
			t.Fatal(e)
		}
		p, e := al.Compile(s, f)
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	r, d := load(crossoverReceiverText), load(crossoverDonorText)
	allow := []string{"fixture.add@1.0.0", "fixture.mul@1.0.0"}
	req := CrossoverRequest{Schema: 1, ReceiverPlan: r.Hash(), DonorPlan: d.Hash(), ReceiverContract: DraftContract{"receiver", r.Inputs(), r.Explain().Outputs, allow}, DonorContract: DraftContract{"donor", d.Inputs(), d.Explain().Outputs, allow}, Target: "target", DonorOutput: "result", Bindings: map[string]string{"u": "steps.cross_1", "v": "inputs.x"}}
	marshal := func(v any) []byte {
		t.Helper()
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	prep := func(rb, db []byte, q CrossoverRequest) (CrossoverReport, error) {
		raw := marshal(q)
		return PrepareStructuralCrossover(t.Context(), s, rb, chainDigest(rb), db, chainDigest(db), raw, chainDigest(raw))
	}
	report, e := prep([]byte(crossoverReceiverText), []byte(crossoverDonorText), req)
	if e != nil || report.Status != "unscored_crossover" || calls.Load() != 0 {
		t.Fatal(report, e, calls.Load())
	}
	if !reflect.DeepEqual(report.Imported, map[string]string{"a": "cross_2", "b": "cross_3", "root": "target"}) || !reflect.DeepEqual(report.Retained, []string{"cross_1", "keep", "main"}) || !reflect.DeepEqual(report.Removed, []string{"obsolete", "target"}) || !reflect.DeepEqual(report.ExcludedDonor, []string{"unrelated"}) {
		t.Fatal(report)
	}
	want := load(`loom 1;
formula receiver;
input x:int64;
let cross_1=fixture.add@1.0.0(left=$inputs.x,right=1);
let cross_2=fixture.add@1.0.0(left=$steps.cross_1,right=-2);
let cross_3=fixture.add@1.0.0(left=$inputs.x,right=4);
let target=fixture.mul@1.0.0(left=$steps.cross_2,right=$steps.cross_3);
let main=fixture.mul@1.0.0(left=$steps.target,right=3);
let keep=fixture.add@1.0.0(left=$steps.cross_1,right=7);
output result=$steps.main;
output independent=$steps.keep;
`)
	if report.FormulaJSON != string(want.Canonical()) || report.PlanSHA256 != want.Hash() || report.FormulaSHA256 != chainDigest(want.Canonical()) {
		t.Fatal("unexpected graph", report)
	}
	again, e := prep(r.Canonical(), d.Canonical(), req)
	if e != nil || again.FormulaJSON != report.FormulaJSON || again.PlanSHA256 != report.PlanSHA256 || calls.Load() != 0 {
		t.Fatal(again, e, calls.Load())
	}
	// Mapping swapped affects an asymmetric expression; no kind-based guess.
	swap := req
	swap.Bindings = map[string]string{"u": "inputs.x", "v": "steps.cross_1"}
	swapped, e := prep(r.Canonical(), d.Canonical(), swap)
	if e != nil || swapped.PlanSHA256 == report.PlanSHA256 || calls.Load() != 0 {
		t.Fatal(swapped, e, calls.Load())
	}
	reject := func(q CrossoverRequest, code al.Code) {
		t.Helper()
		before := calls.Load()
		got, e := prep(r.Canonical(), d.Canonical(), q)
		if al.CodeOf(e) != code || !reflect.DeepEqual(got, CrossoverReport{}) || calls.Load() != before {
			t.Fatal(code, e, got, calls.Load())
		}
	}
	for _, ref := range []string{"steps.target", "steps.main", "steps.missing", "inputs.missing"} {
		bad := req
		bad.Bindings = maps.Clone(req.Bindings)
		bad.Bindings["u"] = ref
		reject(bad, al.Invalid)
	}
	bad := req
	bad.Bindings = map[string]string{"u": "inputs.x"}
	reject(bad, al.Invalid)
	bad = req
	bad.Bindings = maps.Clone(req.Bindings)
	bad.Bindings["extra"] = "inputs.x"
	reject(bad, al.Invalid)
	bad = req
	bad.ReceiverPlan = strings.Repeat("0", 64)
	reject(bad, al.Conflict)
	bad = req
	bad.DonorPlan = strings.Repeat("0", 64)
	reject(bad, al.Conflict)
	bad = req
	bad.DonorContract.Allow = allow[:1]
	reject(bad, al.Invalid)
	bad = req
	bad.DonorOutput = "missing"
	reject(bad, al.Invalid)
	bad = req
	bad.Target = "missing"
	reject(bad, al.Invalid)
	raw := marshal(req)
	for _, pins := range [][3]string{{strings.Repeat("0", 64), chainDigest(d.Canonical()), chainDigest(raw)}, {chainDigest(r.Canonical()), strings.Repeat("0", 64), chainDigest(raw)}, {chainDigest(r.Canonical()), chainDigest(d.Canonical()), strings.Repeat("0", 64)}} {
		got, e := PrepareStructuralCrossover(t.Context(), s, r.Canonical(), pins[0], d.Canonical(), pins[1], raw, pins[2])
		if !al.Is(e, al.Conflict) || !reflect.DeepEqual(got, CrossoverReport{}) || calls.Load() != 0 {
			t.Fatal(got, e, calls.Load())
		}
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := PrepareStructuralCrossover(canceled, s, r.Canonical(), chainDigest(r.Canonical()), d.Canonical(), chainDigest(d.Canonical()), raw, chainDigest(raw)); !al.Is(e, al.Canceled) || !reflect.DeepEqual(got, CrossoverReport{}) {
		t.Fatal(got, e)
	}
	// No-op graft retains all original edges and bytes, and is refused.
	noop := load(`loom 1; formula same; input u:int64; input v:int64; let root=fixture.add@1.0.0(left=$inputs.u,right=$inputs.v); output result=$steps.root;`)
	noq := req
	noq.DonorPlan = noop.Hash()
	noq.DonorContract.Inputs = noop.Inputs()
	noq.DonorContract.Outputs = noop.Explain().Outputs
	noq.Bindings = map[string]string{"u": "steps.cross_1", "v": "steps.obsolete"}
	if got, e := prep(r.Canonical(), noop.Canonical(), noq); !al.Is(e, al.Conflict) || !reflect.DeepEqual(got, CrossoverReport{}) || calls.Load() != 0 {
		t.Fatal(got, e)
	}
	// A source can be pure yet contain a useless branch. Admission refuses it
	// rather than silently dropping a potentially failing pure operation.
	unused := load(strings.Replace(crossoverDonorText, "output ignored=$steps.unrelated;", "", 1))
	uq := req
	uq.DonorPlan = unused.Hash()
	uq.DonorContract.Outputs = unused.Explain().Outputs
	if got, e := prep(r.Canonical(), unused.Canonical(), uq); !al.Is(e, al.Invalid) || !reflect.DeepEqual(got, CrossoverReport{}) {
		t.Fatal(got, e)
	}
	// A receiver's input kind cannot be substituted by an unrelated kind.
	mixed := load(strings.Replace(crossoverReceiverText, "input x: int64;", "input x: int64; input label: string;", 1))
	mq := req
	mq.ReceiverPlan = mixed.Hash()
	mq.ReceiverContract.Inputs = mixed.Inputs()
	mq.Bindings = maps.Clone(req.Bindings)
	mq.Bindings["v"] = "inputs.label"
	if got, e := prep(mixed.Canonical(), d.Canonical(), mq); !al.Is(e, al.Invalid) || !reflect.DeepEqual(got, CrossoverReport{}) {
		t.Fatal(got, e)
	}
	// Deliberate explicit dependency, valid plan but forbidden profile.
	f, e := al.Parse(r.Canonical())
	if e != nil {
		t.Fatal(e)
	}
	f.Steps[3].Depends = []string{"keep"}
	p, e := al.Compile(s, f)
	if e != nil {
		t.Fatal(e)
	}
	dq := req
	dq.ReceiverPlan = p.Hash()
	if got, e := prep(p.Canonical(), d.Canonical(), dq); !al.Is(e, al.Denied) || !reflect.DeepEqual(got, CrossoverReport{}) {
		t.Fatal(got, e)
	}
	// Raw duplicate/unknown request fields are outright refused.
	for _, invalid := range [][]byte{[]byte(strings.Replace(string(raw), `"schema":1`, `"schema":1,"schema":1`, 1)), []byte(strings.Replace(string(raw), `"schema":1`, `"schema":1,"holdout":null`, 1))} {
		if _, e := ParseCrossoverRequest(invalid); !al.Is(e, al.Invalid) {
			t.Fatal(e)
		}
	}
	if _, e := ParseCrossoverRequest(make([]byte, MaxCrossoverRequestBytes+1)); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
	if calls.Load() != 0 {
		t.Fatal("compile-only dispatched handlers", calls.Load())
	}
	// Explicit execution only AFTER preparation: independent integer oracle.
	for _, x := range []int64{-10, -4, -2, 0, 1, 4, 10} {
		got, e := want.Run(t.Context(), al.Inputs{"x": x})
		if e != nil || !reflect.DeepEqual(got, al.Inputs{"result": (x - 1) * (x + 4) * 3, "independent": x + 8}) {
			t.Fatal(x, got, e)
		}
	}
}

func TestStructuralCrossoverStrictBoundsAndLiteral(t *testing.T) {
	reg := new(al.Registry)
	var calls atomic.Int64
	// The pure descriptor itself is trusted; the spy detects any accidental
	// execution during parsing, graph inspection, compilation or rejection.
	add := func(name string, kind al.Kind, effect al.Effect, caps []string) error {
		return reg.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"value": kind}, Output: kind, Effect: effect, Capabilities: caps}, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls.Add(1); return in["value"], nil }})
	}
	for _, err := range []error{add("fixture.int", al.Int, al.Pure, nil), add("fixture.object", al.Object, al.Pure, nil), add("fixture.read", al.Int, al.Read, []string{"fixture.permission"})} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if e := add("fixture.bad_pure", al.Int, al.Pure, []string{"fixture.permission"}); !al.Is(e, al.Denied) {
		t.Fatal("core admitted capability-bearing pure", e)
	}
	s := reg.Snapshot()
	compile := func(f al.Formula) *al.Plan {
		t.Helper()
		p, e := (al.Compiler{Atoms: s, Allow: map[al.Effect]bool{al.Read: true}}).Compile(f)
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	contract := func(p *al.Plan, allow []string) DraftContract {
		return DraftContract{Description: "synthetic", Inputs: p.Inputs(), Outputs: p.Explain().Outputs, Allow: allow}
	}
	prepare := func(r, d *al.Plan, allow []string, bind map[string]string) (CrossoverReport, error) {
		t.Helper()
		q := CrossoverRequest{Schema: 1, ReceiverPlan: r.Hash(), DonorPlan: d.Hash(), ReceiverContract: contract(r, allow), DonorContract: contract(d, allow), Target: "target", DonorOutput: "result", Bindings: bind}
		raw, e := json.Marshal(q)
		if e != nil {
			t.Fatal(e)
		}
		return PrepareStructuralCrossover(t.Context(), s, r.Canonical(), chainDigest(r.Canonical()), d.Canonical(), chainDigest(d.Canonical()), raw, chainDigest(raw))
	}
	refuse := func(r, d *al.Plan, allow []string, bind map[string]string, code al.Code) {
		t.Helper()
		got, e := prepare(r, d, allow, bind)
		if !al.Is(e, code) || !reflect.DeepEqual(got, CrossoverReport{}) || calls.Load() != 0 {
			t.Fatal(code, got, e, calls.Load())
		}
	}
	chain := func(n int, first string) *al.Plan {
		t.Helper()
		f := al.New("chain", al.Ports{})
		v := f.Add("target", first, al.Args{"value": al.Value(int64(11))})
		for i := 1; i < n; i++ {
			v = f.Add(fmt.Sprintf("node_%d", i), "fixture.int@1.0.0", al.Args{"value": v})
		}
		f.Outputs["result"] = v
		return compile(f)
	}
	allow := []string{"fixture.int@1.0.0"}
	donor := chain(2, "fixture.int@1.0.0")
	refuse(chain(33, "fixture.int@1.0.0"), donor, allow, map[string]string{}, al.Limit)
	refuse(chain(1, "fixture.int@1.0.0"), chain(33, "fixture.int@1.0.0"), allow, map[string]string{}, al.Limit)
	refuse(chain(32, "fixture.int@1.0.0"), donor, allow, map[string]string{}, al.Limit)
	capChild, e := prepare(chain(31, "fixture.int@1.0.0"), donor, allow, map[string]string{})
	if e != nil {
		t.Fatal(e)
	}
	parsed, e := al.Parse([]byte(capChild.FormulaJSON))
	if e != nil || len(parsed.Steps) != 32 {
		t.Fatal(e, len(parsed.Steps))
	}
	// Neither a nonpure actual target nor an unused effect in the common
	// allowlist can enter the compile-only admission profile.
	withEffect := []string{"fixture.int@1.0.0", "fixture.read@1.0.0"}
	refuse(chain(1, "fixture.read@1.0.0"), donor, withEffect, map[string]string{}, al.Denied)
	refuse(chain(1, "fixture.int@1.0.0"), donor, withEffect, map[string]string{}, al.Denied)
	refuse(chain(1, "fixture.int@1.0.0"), donor, []string{"fixture.int@1.0.0", "fixture.bad_pure@1.0.0"}, map[string]string{}, al.Denied)
	// The donor's apparent reference is literal JSON, not a graph edge.
	// No-input donor closure and empty explicit mapping are valid.
	receiver := al.New("object_receiver", al.Ports{})
	receiver.Outputs["result"] = receiver.Add("target", "fixture.object@1.0.0", al.Args{"value": al.Value(al.Inputs{"old": true})})
	literal := al.Inputs{"ref": "steps.does_not_exist", "nested": al.Inputs{"ref": "inputs.fake"}}
	objectDonor := al.New("object_donor", al.Ports{})
	objectDonor.Outputs["result"] = objectDonor.Add("root", "fixture.object@1.0.0", al.Args{"value": al.Value(literal)})
	objectAllow := []string{"fixture.object@1.0.0"}
	rr, dd := compile(receiver), compile(objectDonor)
	report, e := prepare(rr, dd, objectAllow, map[string]string{})
	if e != nil || calls.Load() != 0 {
		t.Fatal(report, e, calls.Load())
	}
	expect := al.New("object_receiver", al.Ports{})
	expect.Outputs["result"] = expect.Add("target", "fixture.object@1.0.0", al.Args{"value": al.Value(literal)})
	if report.FormulaJSON != string(compile(expect).Canonical()) || !reflect.DeepEqual(report.Bindings, map[string]string{}) {
		t.Fatal(report)
	}
	// An independent sibling later in authored step order is not a
	// descendant, so a forward reference becomes a legal graph dependency.
	sibling := al.New("sibling_receiver", al.Ports{"x": al.Int})
	sibling.Outputs["result"] = sibling.Add("target", "fixture.int@1.0.0", al.Args{"value": al.Ref("inputs.x")})
	sibling.Outputs["independent"] = sibling.Add("later", "fixture.int@1.0.0", al.Args{"value": al.Value(int64(7))})
	bound := al.New("bound_donor", al.Ports{"u": al.Int})
	bound.Outputs["result"] = bound.Add("root", "fixture.int@1.0.0", al.Args{"value": al.Ref("inputs.u")})
	report, e = prepare(compile(sibling), compile(bound), allow, map[string]string{"u": "steps.later"})
	if e != nil || calls.Load() != 0 {
		t.Fatal(report, e, calls.Load())
	}
	want := al.New("sibling_receiver", al.Ports{"x": al.Int})
	want.Outputs["result"] = want.Add("target", "fixture.int@1.0.0", al.Args{"value": al.Ref("steps.later")})
	want.Outputs["independent"] = want.Add("later", "fixture.int@1.0.0", al.Args{"value": al.Value(int64(7))})
	if report.FormulaJSON != string(compile(want).Canonical()) || !reflect.DeepEqual(report.Retained, []string{"later"}) {
		t.Fatal(report)
	}
}
