package lab

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestSingleFormulaReplayClosedEvidence(t *testing.T) {
	reg := new(al.Registry)
	calls := 0
	allowed := al.Spec{Name: "test.review", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}
	if err := reg.Register(al.Func{Descriptor: allowed, Apply: func(_ context.Context, in al.Inputs) (any, error) {
		calls++
		switch n := in["n"].(int64); n {
		case -1:
			return nil, &al.Error{Code: al.Invalid, Message: "do-not-print"}
		case -2:
			return nil, al.Reject(al.Limit)
		case -3:
			return nil, al.Reject(al.Denied)
		case -4:
			return nil, al.Reject(al.Failed)
		case -5:
			return nil, al.Reject(al.Code("private-custom-code"))
		default:
			return n, nil
		}
	}}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(al.Func{Descriptor: al.Spec{Name: "test.read", Version: "1.0.0", Effect: al.Read, Capabilities: []string{"fixture.read"}, Inputs: al.Ports{"n": al.Int}, Output: al.Int},
		Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("effect handler called"); return nil, nil }}); err != nil {
		t.Fatal(err)
	}
	s := reg.Snapshot()
	c := DraftContract{Description: "Review synthetic input", Inputs: al.Ports{"n": al.Int}, Outputs: al.Ports{"out": al.Int}, Allow: []string{"test.review@1.0.0"}}
	const doc = "loom 1; formula fixture; input n: int64; let answer = test.review@1.0.0(n = $inputs.n); output out = $steps.answer;"
	const noEffect = `loom bundle 1;
def local.adapt@1.0.0 {
loom 1; formula adapter; input n: int64;
let x = test.review@1.0.0(n = $inputs.n); output out = $steps.x;
}
entry {
loom 1; formula intact_bundle; input n: int64;
let result = local.adapt@1.0.0(n = $inputs.n);
let value = test.review@1.0.0(n = $inputs.n) after result;
output out = $steps.value;
}`
	const extraEffect = `loom bundle 1;
def local.inactive@1.0.0 {
loom 1; formula inactive; input n: int64;
let x = test.read@1.0.0(n = $inputs.n); output out = $steps.x;
}
entry {
loom 1; formula fixture; input n: int64;
let answer = test.review@1.0.0(n = $inputs.n); output out = $steps.answer;
}`
	plan, e := textdsl.CompileWorkflowDocument([]byte(doc), al.Compiler{Atoms: s})
	if e != nil {
		t.Fatal(e)
	}
	const sample = `[
{"case_id":"private-a","input":{"n":9223372036854775807},"expected":{"out":9223372036854775807}},
{"case_id":"private-b","input":{"n":6},"expected":{"out":9}},
{"case_id":"private-c","input":{"n":-1},"expected":{"out":0}}
]`
	raw := []byte(sample)
	pin := chainDigest(raw)
	want := FormulaReplayReport{Schema: 1, PlanHash: plan.Hash(), CasesSHA256: pin, Correct: 1, Wrong: 1, Rejected: 1,
		Cases: []FormulaReplayCase{{CaseIndex: 0, Outcome: "correct"}, {CaseIndex: 1, Outcome: "wrong", WrongOutputs: []string{"out"}},
			{CaseIndex: 2, Outcome: "rejected", ErrorCode: al.Invalid}}}
	for _, document := range [][]byte{[]byte(doc), plan.Canonical()} {
		calls = 0
		got, e := ReplayFormula(t.Context(), s, c, document, raw, plan.Hash(), pin)
		if e != nil || calls != 3 || !reflect.DeepEqual(got, want) {
			t.Fatal("three exact one-sided outcomes expected", got, e, calls)
		}
		b, _ := json.Marshal(got)
		wire := string(b)
		if strings.Contains(wire, "private") || strings.Contains(wire, "do-not-print") || strings.Contains(wire, "9223372036854775807") {
			t.Fatal("sensitive value escaped diagnostic")
		}
	}
	bundle, e := textdsl.ParseBundle([]byte(noEffect))
	if e != nil {
		t.Fatal(e)
	}
	bp, e := bundle.Compile(al.Compiler{Atoms: s})
	if e != nil {
		t.Fatal(e)
	}
	portable, e := json.Marshal(bundle.JSONDocument(bp))
	if e != nil {
		t.Fatal(e)
	}
	one := []byte(`[{"case_id":"local-one","input":{"n":8},"expected":{"out":8}}]`)
	for _, full := range [][]byte{[]byte(noEffect), portable} {
		calls = 0
		r, e := ReplayFormula(t.Context(), s, c, full, one, bp.Hash(), chainDigest(one))
		if e != nil || calls != 2 || r.Correct != 1 {
			t.Fatal("same pure bundle identity not accepted", e)
		}
	}
	badTail := []byte(strings.Replace(sample, `"out":0`, `"out":"wrong-type"`, 1))
	for _, tc := range []struct {
		doc, raw    []byte
		plan, suite string
		code        al.Code
	}{
		{[]byte(doc), raw, strings.Repeat("0", 64), pin, al.Conflict},
		{[]byte(doc), raw, plan.Hash(), strings.Repeat("0", 64), al.Conflict},
		{[]byte(doc), badTail, plan.Hash(), chainDigest(badTail), al.Invalid},
		{[]byte(extraEffect), raw, plan.Hash(), pin, al.Denied},
	} {
		calls = 0
		result, e := ReplayFormula(t.Context(), s, c, tc.doc, tc.raw, tc.plan, tc.suite)
		if calls != 0 || !al.Is(e, tc.code) || !reflect.DeepEqual(result, FormulaReplayReport{}) {
			t.Fatal("invalid pin/suite/effect did work or published partial", tc.code, e)
		}
	}
	for _, tc := range []struct {
		bad  string
		code al.Code
	}{{"-2", al.Limit}, {"-3", al.Denied}, {"-4", al.Failed}, {"-5", al.Failed}} {
		changed := []byte(strings.Replace(sample, `"n":-1`, `"n":`+tc.bad, 1))
		r, e := ReplayFormula(t.Context(), s, c, []byte(doc), changed, plan.Hash(), chainDigest(changed))
		if !al.Is(e, tc.code) || !reflect.DeepEqual(r, FormulaReplayReport{}) {
			t.Fatal("fatal run published partial report", tc.code, e)
		}
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	calls = 0
	r, e := ReplayFormula(cancelled, s, c, []byte(doc), raw, plan.Hash(), pin)
	if calls != 0 || !al.Is(e, al.Canceled) || !reflect.DeepEqual(r, FormulaReplayReport{}) {
		t.Fatal("cancelled replay dispatched")
	}
}
