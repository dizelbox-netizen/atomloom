package main

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
)

func TestDecisionObservationPreservesStateAndCallbacks(t *testing.T) {
	a := decisionTestArguments()
	a.Quotes[0] = mkQuote("SBER", 102, 0, 0, strategy.Hold)
	a.Quotes[0].RVOL = 2
	a.Quotes[0].DropPct = -.01
	a.Positions["SBER"] = 40
	a.Average["SBER"] = 100
	a.Config.ProactivePeak = map[string]float64{"SBER": 103}
	a.Config.ProactiveScaled = map[string]bool{}
	r := &decisionTestRules{}
	events := 0
	lotCalls := 0
	acts, e, err := observeDecision(a, decisionTestCode, func(string) int { lotCalls++; return 10 }, decisionDependencies{Rules: r, ScaleEvent: func(proactive.S2Event) { events++ }}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// S2 and the quote boundary use the same lot observation for this decision.
	if r.calls != 2 || events != 1 || lotCalls != 1 || len(acts) != 1 || acts[0].Shares != 20 || !a.Config.ProactiveScaled["SBER"] {
		t.Fatalf("observation changed original evaluation: rules=%d events=%d lots=%d acts=%v", r.calls, events, lotCalls, acts)
	}
	raw := decisionTestEncode(t, e, false)
	if _, err = replayDecisionEnvelope(raw, decisionTestCode); err != nil {
		t.Fatal(err)
	}
	acts[0].Shares = 999
	a.Config.ProactivePeak["SBER"] = 999
	after := decisionTestEncode(t, e, false)
	if !bytes.Equal(raw, after) {
		t.Fatal("risk sizing mutated the decision witness")
	}
}

func TestDecisionObservationForwardsRejectionsExactlyOnce(t *testing.T) {
	a := decisionTestArguments()
	rejections, candidates := 0, 0
	a.Config.NoteReject = func(string, string, string) { rejections++ }
	p := &decisionTestProactive{allow: false}
	acts, e, err := observeDecision(a, decisionTestCode, func(string) int { return 10 }, decisionDependencies{Proactive: p, Candidate: func(*Quote, string, string, time.Time) { candidates++ }}, nil, nil)
	if err != nil || len(acts) != 0 || rejections != 1 || candidates != 1 || p.calls != 1 {
		t.Fatalf("unexpected observer behavior: %v, %d/%d/%d", err, rejections, candidates, p.calls)
	}
	if _, err = replayDecisionEnvelope(decisionTestEncode(t, e, false), decisionTestCode); err != nil {
		t.Fatal(err)
	}
	if p.calls != 1 || rejections != 1 || candidates != 1 {
		t.Fatal("replay repeated original side effects")
	}
}

func TestDecisionObservationFailureDoesNotChangeActions(t *testing.T) {
	for _, which := range []string{"missing_metadata", "unavailable_metadata_but_positive_lot", "lot_mismatch", "code"} {
		t.Run(which, func(t *testing.T) {
			a := decisionTestArguments()
			id := decisionTestCode
			lot := func(string) int { return 10 }
			switch which {
			case "missing_metadata":
				a.Instruments = nil
			case "unavailable_metadata_but_positive_lot":
				a.Instruments["SBER"] = decisionInstrument{}
			case "lot_mismatch":
				lot = func(string) int { return 1 }
			case "code":
				id = "bad"
			}
			p := &decisionTestTune{}
			acts, e, err := observeDecision(a, id, lot, decisionDependencies{}, p, nil)
			if err == nil || e != nil || p.calls != 1 || len(acts) != 1 || !acts[0].IsBuy || acts[0].Shares != 20 {
				t.Fatalf("capture failure changed decision: %v %+v calls=%d", err, acts, p.calls)
			}
		})
	}
	tape := &decisionTape{}
	calls := 0
	x := observeDecisionCall(tape, "bad", 0, func() float64 { calls++; return math.NaN() })
	y := observeDecisionCall(tape, "after_failure", 0, func() float64 { calls++; return 42 })
	if !math.IsNaN(x) || y != 42 || calls != 2 || tape.err == nil {
		t.Fatal("recorder substituted provider values after failure")
	}
}

func TestDecisionObservationMatchesIsolatedEnvelope(t *testing.T) {
	for _, name := range []string{"buy", "sell", "gate", "tune"} {
		t.Run(name, func(t *testing.T) {
			a := decisionTestArguments()
			switch name {
			case "sell":
				a.Positions["SBER"] = 20
				a.Quotes[0].Signal = strategy.Sell
			case "gate":
				a.Config.PeakPct = .03
				a.Quotes[0].DropPct = 5
				a.Gates["SBER"] = &gateCounts{peak: 2, last: a.At.Add(-time.Minute)}
			}
			input, err := decisionInputSnapshot(a)
			if err != nil {
				t.Fatal(err)
			}
			b, err := input.restore()
			if err != nil {
				t.Fatal(err)
			}
			p := &decisionTestTune{forbidden: name == "tune"}
			want := decisionTestCapture(t, b, decisionDependencies{}, p)
			p.calls = 0
			_, got, err := observeDecision(a, decisionTestCode, func(string) int { return 10 }, decisionDependencies{}, p, nil)
			if err != nil {
				t.Fatal(err)
			}
			x, _ := json.Marshal(want)
			y, _ := json.Marshal(got)
			if !bytes.Equal(x, y) {
				t.Fatal("pass-through observation differs from isolated evaluator")
			}
		})
	}
}

type pointerDecisionProactive struct {
	decisionTestProactive
	b *proactive.Branch
}

func (p *pointerDecisionProactive) BranchByID(string, string) *proactive.Branch { return p.b }
func (p *pointerDecisionProactive) Filter(string, string, time.Time, float64, int, float64) (bool, string, *proactive.Branch, float64) {
	return true, "", p.b, 1
}
func TestDecisionObservationPreservesProviderPointers(t *testing.T) {
	p := &pointerDecisionProactive{b: &proactive.Branch{ID: "pointer"}}
	tape := &decisionTape{}
	o := &observedDecisionProactive{source: p, tape: tape}
	_, _, b, _ := o.Filter("SBER", "2026-10-09", decisionTestArguments().At, 100, 1, 0)
	if b != p.b || o.BranchByID("SBER", "pointer") != p.b {
		t.Fatal("original dependency pointer replaced")
	}
	p.b.ID = "changed_after_return"
	var response decisionFilterResponse
	if err := json.Unmarshal(tape.calls[0].Response, &response); err != nil {
		t.Fatal(err)
	}
	if response.Branch.Branch.ID != "pointer" {
		t.Fatal("response was not detached immediately")
	}
	if reflect.ValueOf(productionDecisionDependencies(EngineConfig{}).Candidate).IsNil() {
		t.Fatal("production diagnostics lost")
	}
}
