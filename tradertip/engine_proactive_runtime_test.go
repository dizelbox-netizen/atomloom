package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
)

func proactiveRuntimeDecisionFixture(t *testing.T, kind string) ([]byte, []byte, []byte, decisionArguments, string) {
	t.Helper()
	at := proactiveRuntimeAt()
	c := proactiveRuntimeController(t, at)
	if kind == "no-plan" || kind == "window" || kind == "budget" {
		c = proactive.NewIsolated(proactive.DefaultCfg())
	}
	if kind == "window" {
		at = at.Add(-55 * time.Minute)
	}
	if kind == "budget" {
		c.SetBudget(.01, 10000)
		c.OnRealized(-100)
	}
	if kind == "stale-plan" {
		at = at.AddDate(0, 0, 1)
	}
	if kind == "invalid-feed" {
		c.Feed("SBER", at.Format("2006-01-02"), at.Add(time.Second), -1, 1500, nil)
		at = at.Add(time.Second)
	}
	args := decisionTestArguments()
	args.At = at
	args.Config.Proactive = c
	args.Config.StepMins = 5
	if kind == "no-plan" || kind == "window" || kind == "budget" || kind == "stale-plan" || kind == "invalid-feed" {
		args.Config.ProactivePlanSoftMul = .5
	}
	if kind == "exit-long" || kind == "exit-short" {
		args.Quotes[0].Signal = strategy.Hold
		args.Quotes[0].PosSince = at.Add(-time.Hour)
		args.Config.ProactBranches = map[string]string{"SBER": "SBER|breakoutHigh|prevHigh|100"}
		args.Positions["SBER"] = 10
		args.Average["SBER"] = 100
		args.Quotes[0].Price = 99.8
		if kind == "exit-short" {
			args.Positions["SBER"] = -10
			args.Quotes[0].Price = 100.2
			args.Config.ProactBranches["SBER"] = "SBER|breakoutLow|prevLow|90"
		}
	}
	if kind == "exit-long" || kind == "exit-short" {
		pin, err := proactive.SealEntryExit(c.BranchByID("SBER", args.Config.ProactBranches["SBER"]), at)
		if err != nil {
			t.Fatal(err)
		}
		args.Config.ProactExits = map[string]*proactive.EntryExit{"SBER": pin}
	}
	args.Instruments["SBER"] = decisionInstrument{Lot: 10, Tick: .01, KnownAt: at.Add(-time.Hour), Source: "synthetic-test-only"}
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cfg = args.Config
	source, err := e.captureCandidateProfileAt(at)
	if err != nil {
		t.Fatal(err)
	}
	code := os.Getenv("TRADERTIP_PROACTIVE_RUNTIME_CODE_ID")
	if code == "" {
		code = decisionTestCode
	}
	_, envelope, err := observeDecision(args, code, func(string) int { return 10 }, productionDecisionDependencies(args.Config), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if kind == "window" || kind == "budget" || kind == "stale-plan" || kind == "invalid-feed" {
		if len(envelope.Output.Actions) != 0 {
			t.Fatal("hard refusal proposed a trade", kind, envelope.Output.Actions)
		}
	} else if len(envelope.Output.Actions) != 1 {
		t.Fatal("control should produce one action", kind, envelope.Output.Actions)
	}
	after, err := c.TrySnapshotRuntime()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	return source.Artifact(), after.Artifact(), raw, args, code
}
func TestProactiveRuntimeActualDecisionChain(t *testing.T) {
	for _, kind := range []string{"branch", "no-plan", "window", "budget", "stale-plan", "invalid-feed", "exit-long", "exit-short"} {
		t.Run(kind, func(t *testing.T) {
			p, a, d, _, code := proactiveRuntimeDecisionFixture(t, kind)
			var result proactiveRuntimeBinding
			for repeat := 0; repeat < 2; repeat++ {
				var e error
				result, e = verifyProactiveRuntimeBinding(p, a, d, code)
				if e != nil {
					t.Fatal(e)
				}
			}
			if !result.ReadOnly || !result.ComponentOnly || result.CallsVerified == 0 || result.FullProfileReady || result.IndependentlyAttested || result.ValidatedOOS || result.ExecutionAuthorized || result.LiveApproved {
				t.Fatal(result)
			}
			if folder := os.Getenv("TRADERTIP_PROACTIVE_RUNTIME_EXPORT"); folder != "" {
				if e := os.MkdirAll(folder, 0700); e != nil {
					t.Fatal(e)
				}
				answer, _ := json.Marshal(result)
				for suffix, raw := range map[string][]byte{"profile.json": p, "after.json": a, "decision.json": d, "result.json": answer} {
					if e := os.WriteFile(filepath.Join(folder, kind+"-"+suffix), raw, 0600); e != nil {
						t.Fatal(e)
					}
				}
			}
		})
	}
}
func TestProactiveRuntimeBindingRejectsConsistentForeignDependency(t *testing.T) {
	p, a, _, args, code := proactiveRuntimeDecisionFixture(t, "branch")
	args.Config.Proactive = proactive.NewIsolated(proactive.DefaultCfg())
	args.Config.ProactivePlanSoftMul = .5
	_, envelope, e := observeDecision(args, code, func(string) int { return 10 }, productionDecisionDependencies(args.Config), nil, nil)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(envelope)
	if _, e := replayDecisionEnvelope(raw, code); e != nil {
		t.Fatal("inconsistent negative fixture", e)
	}
	if _, e := verifyProactiveRuntimeBinding(p, a, raw, code); e == nil {
		t.Fatal("foreign dependency responses accepted")
	}
}
func TestProactiveRuntimeBindingRejectsWrongPostStateAndCode(t *testing.T) {
	p, a, d, _, code := proactiveRuntimeDecisionFixture(t, "branch")
	changed := bytes.Replace(a, []byte(`"dayTrades":0`), []byte(`"dayTrades":1`), 1)
	if _, e := verifyProactiveRuntimeBinding(p, changed, d, code); e == nil {
		t.Fatal("foreign post-state accepted")
	}
	if _, e := verifyProactiveRuntimeBinding(p, a, d, strings.Repeat("c", 64)); e == nil {
		t.Fatal("foreign code accepted")
	}
}
func TestProactiveRuntimeCLIRejectsTradingFlags(t *testing.T) {
	for _, args := range [][]string{{}, {"--trade"}, {"--live"}} {
		var out, stderr bytes.Buffer
		if e := runProactiveRuntimeCheck(args, &out, &stderr); e == nil || out.Len() != 0 {
			t.Fatal("invalid CLI accepted")
		}
	}
}

func TestProactiveRuntimeATRAndResistanceAreRecomputed(t *testing.T) {
	c := proactiveRuntimeController(t, proactiveRuntimeAt())
	state, e := c.TrySnapshotRuntime()
	if e != nil {
		t.Fatal(e)
	}
	tape := &decisionTape{}
	observed := &observedDecisionProactive{source: c, tape: tape}
	if observed.PlanATR("SBER") != 1 || observed.ResistAbove("SBER", 94) != 95 {
		t.Fatal("manual level/ATR control")
	}
	restored, e := state.Restore()
	if e != nil {
		t.Fatal(e)
	}
	reader := &decisionTape{calls: tape.calls}
	checked := &verifiedRuntimeProactive{native: restored, recorded: &decisionProactiveTape{reader}, tape: reader}
	if checked.PlanATR("SBER") != 1 || checked.ResistAbove("SBER", 94) != 95 || reader.err != nil || reader.next != 2 {
		t.Fatal(reader.err)
	}
	other := proactive.NewIsolated(proactive.DefaultCfg())
	reader = &decisionTape{calls: tape.calls}
	checked = &verifiedRuntimeProactive{native: other, recorded: &decisionProactiveTape{reader}, tape: reader}
	_ = checked.PlanATR("SBER")
	if reader.err == nil {
		t.Fatal("recorded ATR accepted from foreign empty controller")
	}
}
