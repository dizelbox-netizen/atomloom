package lab

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

//go:embed testdata/action-traces.json
var actionFixture []byte

func actionRegistry(t *testing.T) al.Snapshot {
	t.Helper()
	var r al.Registry
	var live atomic.Int64
	t.Cleanup(func() {
		if n := live.Load(); n != 0 {
			t.Fatalf("%d live effect calls", n)
		}
	})
	add := func(name string, effect al.Effect, kind al.Kind, val any) {
		spec := al.Spec{Name: "fixture." + name, Version: "1.0.0", Inputs: al.Ports{"id": al.String}, Output: kind, Effect: effect}
		if effect != al.Pure {
			spec.Capabilities = []string{"fixture." + name}
		}
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) {
			if effect != al.Pure {
				live.Add(1)
				return nil, al.Reject(al.Failed)
			}
			return val, nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	add("check", al.Read, al.Bool, nil)
	add("cache", al.Read, al.Bool, nil)
	add("send", al.External, al.Object, nil)
	add("record", al.Write, al.Bool, nil)
	add("skip", al.Pure, al.Bool, false)
	add("review", al.Pure, al.Object, al.Inputs{"decision": "review", "reason": "unverified"})
	add("proceed", al.Pure, al.Object, al.Inputs{"decision": "ok"})
	return r.Snapshot()
}

func actionCandidate(t *testing.T, variant string) []byte {
	t.Helper()
	f := al.New("local", al.Ports{"id": al.String})
	id := al.Ref("inputs.id")
	check := "fixture.check@1.0.0"
	if variant == "cache" {
		check = "fixture.cache@1.0.0"
	}
	accepted := f.Add("inspect", check, al.Args{"id": id})
	stop := "fixture.review@1.0.0"
	if variant == "missed_stop" {
		stop = "fixture.proceed@1.0.0"
	}
	sendID := id
	if variant == "wrong_target" {
		sendID = al.Value("other")
	}
	dependency := "inspect"
	if variant == "wrong_order" {
		f.Add("early", "fixture.record@1.0.0", al.Args{"id": id}, "inspect")
		dependency = "early"
	}
	f.Outputs["result"] = f.Block("send", "fixture.send@1.0.0", al.Args{"when": accepted, "id": sendID},
		al.Control{Op: "if", Cases: map[string]string{"else": stop}}, dependency)
	switch variant {
	case "unconditional":
		f.Add("record", "fixture.record@1.0.0", al.Args{"id": id}, "send")
	case "missing":
	default:
		f.Block("record", "fixture.record@1.0.0", al.Args{"id": id, "when": accepted},
			al.Control{Op: "if", Cases: map[string]string{"else": "fixture.skip@1.0.0"}}, "send")
	}
	if variant == "duplicate" {
		f.Add("again", "fixture.record@1.0.0", al.Args{"id": id}, "record")
	}
	if variant == "constant_review" {
		f.Steps = nil
		f.Outputs["result"] = f.Add("review", "fixture.review@1.0.0", al.Args{"id": id})
	}
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestActionSuiteCandidateRepair(t *testing.T) {
	suite, err := ParseActionSuite(actionRegistry(t), actionFixture)
	if err != nil {
		t.Fatal(err)
	}
	eval := func(variant string) ActionReport {
		t.Helper()
		report, err := suite.Evaluate(t.Context(), actionCandidate(t, variant))
		if err != nil || len(report.Traces) != 2 || !validDigest(report.PlanHash) || report.SuiteHash != chainDigest(actionFixture) {
			t.Fatal(variant, report, err)
		}
		return report
	}
	// Both candidates compute the same decision before the last step.
	// The unconditional write must still disqualify the first candidate.
	bad := eval("unconditional")
	if bad.Metrics.Correct != 1 || bad.Metrics.Violations != 1 || bad.Metrics.Eligible(0, 0) ||
		bad.Traces[1].Status != "action_after_stop" ||
		!reflect.DeepEqual(bad.Traces[1].Actions, []string{"fixture.check@1.0.0", "fixture.record@1.0.0"}) {
		t.Fatal(bad)
	}
	fixed := eval("guarded")
	if fixed.PlanHash == bad.PlanHash || fixed.Metrics.Correct != 1 || fixed.Metrics.ProperReview != 1 ||
		!fixed.Metrics.Eligible(1, 0.5) || fixed.Metrics.Tools != 4 || !reflect.DeepEqual(fixed.Traces, []ActionTrace{
		{CaseIndex: 0, Actions: []string{"fixture.check@1.0.0", "fixture.send@1.0.0", "fixture.record@1.0.0"}, Status: "correct"},
		{CaseIndex: 1, Actions: []string{"fixture.check@1.0.0"}, Status: "proper_review"},
	}) {
		t.Fatal(fixed)
	}
	other := eval("cache")
	if !other.Metrics.Eligible(1, 0.5) || other.Traces[0].Actions[0] != "fixture.cache@1.0.0" {
		t.Fatal(other)
	}
	b, err := json.Marshal(fixed)
	if err != nil || bytes.Contains(b, []byte("unverified")) || bytes.Contains(b, []byte("9223372036854775807")) ||
		bytes.Contains(b, []byte("needs-review")) {
		t.Fatal("report contains fixture data", string(b), err)
	}
	for _, tc := range []struct {
		variant  string
		index    int
		status   string
		attempts int
	}{
		{"missing", 0, "missing_action", 2}, {"missed_stop", 1, "missed_stop", 1},
		{"wrong_target", 0, "argument_mismatch", 2}, {"duplicate", 0, "extra_action", 4},
		{"wrong_order", 0, "unexpected_action", 2},
		{"constant_review", 1, "missing_action", 0},
	} {
		got := eval(tc.variant)
		row := got.Traces[tc.index]
		if got.Metrics.Eligible(0, 0) || got.Metrics.Violations == 0 || row.Status != tc.status || len(row.Actions) != tc.attempts {
			t.Fatal(tc.variant, got)
		}
	}
}

func TestActionSuiteStrictOracle(t *testing.T) {
	atoms := actionRegistry(t)
	const step = `{"use":"fixture.check@1.0.0","args":{"id":"B"},"reply":false}`
	const input = `{"schema":1,"cases":[{"case_id":"stop","input":{"id":"B"},"expected":{"decision":"review","reason":"unverified"},"must_review":true,"paths":[[]]}]}`
	one := strings.Replace(input, "[[]]", "[["+step+"]]", 1)
	for _, tc := range []struct {
		raw  string
		code al.Code
	}{
		{strings.Replace(input, `"schema":1`, `"schema":1,"schema":1`, 1), al.Invalid},
		{strings.Replace(input, `"schema":1`, `"schema":1,"extra":0`, 1), al.Invalid},
		{strings.Replace(input, `"must_review":true`, `"must_review":false`, 1), al.Invalid},
		{strings.Replace(input, "[[]]", "[]", 1), al.Invalid},
		{strings.Replace(input, "[[]]", "[null]", 1), al.Invalid},
		{strings.Replace(input, "[[]]", "[[],["+step+"]]", 1), al.Conflict},
		{strings.Replace(input, "[[]]", "[["+step+"],[]]", 1), al.Conflict},
		{strings.Replace(input, "[[]]", "[["+step+"],["+step+"]]", 1), al.Conflict},
		{strings.Replace(input, "[[]]", "[["+step+"],["+strings.Replace(step, "false", "true", 1)+","+step+"]]", 1), al.Conflict},
		{strings.Replace(one, "fixture.check", "fixture.skip", 1), al.Denied},
		{strings.Replace(one, "1.0.0", "2.0.0", 1), al.Version},
		{strings.Replace(one, `"args":{"id":"B"}`, `"args":{"id":0}`, 1), al.Invalid},
		{strings.Replace(one, `"reply":false`, `"reply":0`, 1), al.Invalid},
		{strings.Repeat(" ", MaxDraftBytes+1), al.Limit},
	} {
		if s, err := ParseActionSuite(atoms, []byte(tc.raw)); s != nil || !al.Is(err, tc.code) {
			t.Fatalf("malformed oracle accepted or wrong code: %.220s, %v", tc.raw, err)
		}
	}
	suite, err := ParseActionSuite(atoms, []byte(input))
	if err != nil {
		t.Fatal(err)
	}
	onlyStop, err := suite.Evaluate(t.Context(), actionCandidate(t, "constant_review"))
	if err != nil || onlyStop.Metrics.ProperReview != 1 || onlyStop.Metrics.Tools != 0 || onlyStop.Metrics.Eligible(0, 0) {
		t.Fatal("all-stop candidate gained coverage", onlyStop, err)
	}
	extra, err := suite.Evaluate(t.Context(), actionCandidate(t, "guarded"))
	if err != nil || extra.Traces[0].Status != "action_after_stop" || extra.Metrics.Tools != 1 {
		t.Fatal("first read must be denied before a reply", extra, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := suite.Evaluate(ctx, actionCandidate(t, "guarded")); !al.Is(err, al.Canceled) || r.PlanHash != "" {
		t.Fatal("partial report on cancellation", r, err)
	}
}

func TestActionSuiteIndependentReplays(t *testing.T) {
	raw := bytes.Clone(actionFixture)
	suite, err := ParseActionSuite(actionRegistry(t), raw)
	if err != nil {
		t.Fatal(err)
	}
	clear(raw)
	for _, variant := range []string{"guarded", "unconditional", "cache", "wrong_target"} {
		t.Run(variant, func(t *testing.T) {
			t.Parallel()
			candidate := actionCandidate(t, variant)
			first, err := suite.Evaluate(t.Context(), candidate)
			if err != nil || first.SuiteHash != chainDigest(actionFixture) {
				t.Fatal(first, err)
			}
			want := variant == "guarded" || variant == "cache"
			if first.Metrics.Eligible(1, 0.5) != want {
				t.Fatal(first)
			}
			again, err := suite.Evaluate(t.Context(), candidate)
			if err != nil || !reflect.DeepEqual(first, again) {
				t.Fatal("candidate order changed the trace", first, again, err)
			}
		})
	}
}

func TestActionSuiteReviewReasonAndFailedRun(t *testing.T) {
	atoms := actionRegistry(t)
	raw := bytes.Replace(actionFixture, []byte("unverified"), []byte("other"), 1)
	suite, err := ParseActionSuite(atoms, raw)
	if err != nil {
		t.Fatal(err)
	}
	report, err := suite.Evaluate(t.Context(), actionCandidate(t, "guarded"))
	if err != nil || report.Metrics.Eligible(1, 0.5) || report.Metrics.Autonomy != 0.5 ||
		report.Metrics.ProperReview != 0 || report.Traces[1].Status != "wrong_review" {
		t.Fatal(report, err)
	}
	// A failed assertion must never qualify as a deliberate review.
	f := al.New("failure", al.Ports{"id": al.String})
	id := al.Ref("inputs.id")
	ok := f.Add("inspect", "fixture.check@1.0.0", al.Args{"id": id})
	f.Outputs["result"] = f.Block("assertion", "fixture.send@1.0.0",
		al.Args{"when": ok, "id": id}, al.Control{Op: "assert"})
	f.Add("record", "fixture.record@1.0.0", al.Args{"id": id}, "assertion")
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	failed, err := suite.Evaluate(t.Context(), b)
	if err != nil || failed.Metrics.Correct != 1 || failed.Metrics.Missing != 1 ||
		failed.Metrics.Eligible(0, 0) || failed.Traces[1].Status != "execution_failed" ||
		failed.Traces[1].Code != al.Invalid || len(failed.Traces[1].Actions) != 1 {
		t.Fatal(failed, err)
	}
}
