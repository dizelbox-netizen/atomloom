package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

// Synthetic fixtures verify arithmetic and replay only, never profitability.
var decisionTestCode = strings.Repeat("a", 64)

func decisionTestArguments() decisionArguments {
	at := time.Date(2026, 10, 9, 9, 0, 0, 123, time.UTC)
	return decisionArguments{At: at, Config: EngineConfig{MaxShare: .2}, Quotes: []Quote{mkQuote("SBER", 100, 0, 0, strategy.Buy)},
		Positions: map[string]int{}, Average: map[string]float64{}, LastTrade: map[string]time.Time{}, Scaled: map[string]bool{}, Peak: map[string]float64{}, Gates: map[string]*gateCounts{},
		Free: 10000, Equity: 10000, Hurdle: 1.003, Instruments: map[string]decisionInstrument{"SBER": {Lot: 10, Tick: .01, KnownAt: at.Add(-time.Hour), Source: "synthetic-test-only"}}}
}
func decisionTestCapture(t *testing.T, a decisionArguments, deps decisionDependencies, p tune.ParamProvider) *decisionEnvelope {
	t.Helper()
	e, err := captureDecisionEnvelope(a, decisionTestCode, deps, p)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = replayDecisionEnvelope(raw, decisionTestCode); err != nil {
			t.Fatal(err)
		}
	}
	return e
}
func decisionTestEncode(t *testing.T, e *decisionEnvelope, rehash bool) []byte {
	t.Helper()
	var err error
	if rehash {
		e.Digest, err = decisionEnvelopeDigest(e)
		if err != nil {
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestDecisionEnvelopeManualBuyHoldSell(t *testing.T) {
	for _, side := range []string{"BUY", "HOLD", "SELL"} {
		t.Run(side, func(t *testing.T) {
			a := decisionTestArguments()
			switch side {
			case "HOLD":
				a.Free = 0
			case "SELL":
				a.Quotes[0].Signal = strategy.Sell
				a.Positions["SBER"] = 30
			}
			e := decisionTestCapture(t, a, decisionDependencies{}, nil)
			if side == "HOLD" {
				if len(e.Output.Actions) != 0 {
					t.Fatal(e.Output.Actions)
				}
				return
			}
			if len(e.Output.Actions) != 1 {
				t.Fatal(e.Output.Actions)
			}
			act := e.Output.Actions[0]
			// BUY: 10,000 * .20 / 100 = 20 shares = two lots.
			if side == "BUY" && (!act.IsBuy || act.Shares != 20) {
				t.Fatal(act)
			}
			if side == "SELL" && (act.IsBuy || act.Shares != 30) {
				t.Fatal(act)
			}
		})
	}
}

func TestDecisionEnvelopeCompleteFieldsAndDetachedState(t *testing.T) {
	a := decisionTestArguments()
	a.Config.Cooldown = 3 * time.Minute
	a.Config.BlockedTickers = map[string]bool{"OTHER": true}
	a.Config.ProactivePeak = map[string]float64{"SBER": 101}
	a.Config.ProactiveScaled = map[string]bool{}
	a.Quotes[0].traceSignal = strategySignal("BUY")
	a.Quotes[0].traceScore = .3
	a.Quotes[0].traceModel = -.7
	a.Quotes[0].traceEdge = .2
	a.Quotes[0].traceBlocked = true
	a.Quotes[0].StratsMap = map[string]float64{"signal": .4}
	a.Quotes[0].PosSince = a.At.Add(-time.Hour)
	a.Gates["SBER"] = &gateCounts{peak: 2, knife: 1, wall: 3, last: a.At.Add(-time.Minute), stopVeto: true}
	a.Gates["NULL"] = nil
	w, err := decisionInputSnapshot(a)
	if err != nil {
		t.Fatal(err)
	}
	b, err := w.restore()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("complete input roundtrip changed values")
	}
	b.Config.BlockedTickers["OTHER"] = false
	b.Config.ProactivePeak["SBER"] = 999
	b.Quotes[0].StratsMap["signal"] = 99
	b.Gates["SBER"].peak = 99
	if !a.Config.BlockedTickers["OTHER"] || a.Config.ProactivePeak["SBER"] != 101 || a.Quotes[0].StratsMap["signal"] != .4 || a.Gates["SBER"].peak != 2 {
		t.Fatal("caller mutated")
	}
	if _, err = captureDecisionEnvelope(a, decisionTestCode, decisionDependencies{}, nil); err != nil {
		t.Fatal(err)
	}
	now, err := decisionInputSnapshot(a)
	if err != nil {
		t.Fatal(err)
	}
	x, _ := json.Marshal(w)
	y, _ := json.Marshal(now)
	if !bytes.Equal(x, y) {
		t.Fatal("capture consumed original inputs")
	}
	// Nil maps are semantically distinct from writable empty maps.
	a.Gates = nil
	a.Config.ProactiveScaled = nil
	a.Scaled = nil
	a.Quotes = nil
	w, err = decisionInputSnapshot(a)
	if err != nil {
		t.Fatal(err)
	}
	b, err = w.restore()
	if err != nil {
		t.Fatal(err)
	}
	if b.Gates != nil || b.Config.ProactiveScaled != nil || b.Scaled != nil || b.Quotes != nil {
		t.Fatal("nil changed to empty")
	}
}

func TestDecisionEnvelopeGateTimeAndTransition(t *testing.T) {
	for _, old := range []bool{false, true} {
		t.Run(map[bool]string{false: "recent", true: "expired"}[old], func(t *testing.T) {
			a := decisionTestArguments()
			a.Config.PeakPct = .03
			a.Quotes[0].DropPct = 5
			last := a.At.Add(-time.Minute)
			want := 3
			if old {
				last = a.At.Add(-20 * time.Minute)
				want = 1
			}
			a.Gates["SBER"] = &gateCounts{peak: 2, last: last, stopVeto: true}
			e := decisionTestCapture(t, a, decisionDependencies{}, nil)
			g := e.Output.State.Gates["SBER"]
			if len(e.Output.Actions) != 0 || g.Peak != want || !g.Last.Equal(a.At) || g.StopVeto == old {
				t.Fatalf("bad transition: %+v", g)
			}
			if e.Input.State.Gates["SBER"].Peak != 2 || !e.Input.State.Gates["SBER"].Last.Equal(last) || a.Gates["SBER"].peak != 2 {
				t.Fatal("lost pre-decision state")
			}
		})
	}
}

type decisionTestTune struct {
	calls     int
	forbidden bool
}

func (p *decisionTestTune) Active(tune.EntryCtx) tune.Thresholds {
	p.calls++
	return tune.Thresholds{Forbidden: p.forbidden, TurnMult: 1}
}
func (*decisionTestTune) Observe(tune.EntryCtx, tune.Outcome, time.Time) { panic("training forbidden") }
func (*decisionTestTune) Report(time.Time, float64, float64)             { panic("report forbidden") }
func (*decisionTestTune) Version() string                                { panic("version not observed") }
func (*decisionTestTune) Close()                                         { panic("close forbidden") }

func TestDecisionEnvelopeTuneResponseAndDiagnosticIsolation(t *testing.T) {
	a := decisionTestArguments()
	a.Config.NoteReject = func(string, string, string) { t.Fatal("external rejection sink called") }
	p := &decisionTestTune{forbidden: true}
	deps := decisionDependencies{Candidate: func(*Quote, string, string, time.Time) { t.Fatal("external journal called") }, Debug: func(string, ...any) { t.Fatal("external logger called") }}
	e := decisionTestCapture(t, a, deps, p)
	if p.calls != 1 || len(e.Calls) != 1 || len(e.Output.Actions) != 0 || len(e.Output.Candidates) != 1 {
		t.Fatalf("unexpected tune/diagnostics: calls=%d candidates=%d actions=%d", p.calls, len(e.Output.Candidates), len(e.Output.Actions))
	}
	p.forbidden = false
	if _, err := replayDecisionEnvelope(decisionTestEncode(t, e, false), decisionTestCode); err != nil || p.calls != 1 {
		t.Fatalf("replay called live provider: %v", err)
	}
}

type decisionTestProactive struct {
	allow, exit bool
	calls       int
}

func (p *decisionTestProactive) Filter(string, string, time.Time, float64, int, float64) (bool, string, *proactive.Branch, float64) {
	p.calls++
	return p.allow, "synthetic plan", p.branch(), 1
}
func (p *decisionTestProactive) branch() *proactive.Branch {
	return (&proactive.BranchSnapshot{Branch: proactive.Branch{ID: "branch1", Ticker: "SBER", Kind: "breakoutHigh", Dir: 1, Active: true}, ATR: 2.5, MedianVolume: 1234}).Restore()
}
func (p *decisionTestProactive) BranchByID(string, string) *proactive.Branch {
	p.calls++
	return p.branch()
}
func (p *decisionTestProactive) ExitCheck(b *proactive.Branch, _ float64, _ float64, _ bool, _ int, _ int, _ float64) (bool, string) {
	p.calls++
	s := proactive.SnapshotBranch(b)
	if s.ATR != 2.5 || s.MedianVolume != 1234 {
		panic("lost hidden branch context")
	}
	return p.exit, "synthetic exit"
}
func (p *decisionTestProactive) PlanATR(string) float64              { p.calls++; return 2.5 }
func (p *decisionTestProactive) ResistAbove(string, float64) float64 { p.calls++; return 101 }

type decisionTestRules struct{ calls int }

func (r *decisionTestRules) Enabled(string) bool     { r.calls++; return true }
func (r *decisionTestRules) ScalePct(string) float64 { r.calls++; return .5 }

func TestDecisionEnvelopeProactiveEntryAndExit(t *testing.T) {
	for _, mode := range []string{"allow", "veto", "exit"} {
		t.Run(mode, func(t *testing.T) {
			a := decisionTestArguments()
			p := &decisionTestProactive{allow: mode == "allow", exit: mode == "exit"}
			a.Config.NoteReject = func(string, string, string) { t.Fatal("external rejection sink called") }
			if mode == "exit" {
				a.Positions["SBER"] = 20
				a.Average["SBER"] = 100
				a.Quotes[0].Signal = strategy.Hold
				a.Config.ProactBranches = map[string]string{"SBER": "branch1"}
				pin, err := proactive.SealEntryExit(p.branch(), a.At)
				if err != nil {
					t.Fatal(err)
				}
				a.Config.ProactExits = map[string]*proactive.EntryExit{"SBER": pin}
			}
			e := decisionTestCapture(t, a, decisionDependencies{Proactive: p}, nil)
			want := 1
			if mode == "veto" {
				want = 0
			}
			if len(e.Output.Actions) != want {
				t.Fatal(e.Output.Actions)
			}
			if mode == "exit" && (len(e.Calls) != 1 || e.Output.Actions[0].IsBuy) {
				t.Fatal("exit transcript incomplete")
			}
			if mode != "exit" && p.calls != 1 {
				t.Fatal("provider called on replay")
			}
			if mode == "veto" && len(e.Output.Rejections) != 1 {
				t.Fatal("rejection diagnostic missing")
			}
		})
	}
}

func TestDecisionEnvelopeScaleStateAndJournalIsolation(t *testing.T) {
	a := decisionTestArguments()
	a.Quotes[0] = mkQuote("SBER", 102, 0, 0, strategy.Hold)
	a.Quotes[0].RVOL = 2
	a.Quotes[0].DropPct = -.01
	a.Positions["SBER"] = 40
	a.Average["SBER"] = 100
	a.Config.ProactivePeak = map[string]float64{"SBER": 103}
	a.Config.ProactiveScaled = map[string]bool{}
	r := &decisionTestRules{}
	e := decisionTestCapture(t, a, decisionDependencies{Rules: r, ScaleEvent: func(proactive.S2Event) { t.Fatal("external S2 journal called") }}, nil)
	if r.calls != 2 || len(e.Output.Actions) != 1 || e.Output.Actions[0].IsBuy || e.Output.Actions[0].Shares != 20 || len(e.Output.ScaleEvents) != 1 {
		t.Fatalf("bad scale-out: %+v", e.Output)
	}
	var scaled map[string]bool
	if err := json.Unmarshal(e.Output.Config["ProactiveScaled"], &scaled); err != nil {
		t.Fatal(err)
	}
	if !scaled["SBER"] || a.Config.ProactiveScaled["SBER"] {
		t.Fatal("bad before/after scale state")
	}
}

func TestDecisionEnvelopeRejectsMissingEvidence(t *testing.T) {
	for _, name := range []string{"instrument", "future_instrument", "zero_lot", "zero_tick", "time", "repeat_quote", "nan", "code"} {
		t.Run(name, func(t *testing.T) {
			a := decisionTestArguments()
			id := decisionTestCode
			v := a.Instruments["SBER"]
			switch name {
			case "instrument":
				delete(a.Instruments, "SBER")
			case "future_instrument":
				v.KnownAt = a.At.Add(time.Second)
				a.Instruments["SBER"] = v
			case "zero_lot":
				v.Lot = 0
				a.Instruments["SBER"] = v
			case "zero_tick":
				v.Tick = 0
				a.Instruments["SBER"] = v
			case "time":
				a.At = time.Time{}
			case "repeat_quote":
				a.Quotes = append(a.Quotes, a.Quotes[0])
			case "nan":
				a.Quotes[0].Price = math.NaN()
			case "code":
				id = "unknown"
			}
			if e, err := captureDecisionEnvelope(a, id, decisionDependencies{}, nil); err == nil || e != nil {
				t.Fatal("accepted incomplete input")
			}
		})
	}
}

func TestDecisionEnvelopeRejectsAlteredOrIncompleteTranscript(t *testing.T) {
	for _, name := range []string{"version", "schema", "code", "missing_config", "missing_quote", "extra_config", "extra_quote", "external_object", "output", "digest", "missing_call", "extra_call", "wrong_method", "wrong_request", "missing_threshold", "null_response"} {
		t.Run(name, func(t *testing.T) {
			e := decisionTestCapture(t, decisionTestArguments(), decisionDependencies{}, &decisionTestTune{forbidden: true})
			rehash := true
			switch name {
			case "version":
				e.Version = "v0"
			case "schema":
				e.SchemaID = decisionTestCode
			case "code":
				e.CodeID = strings.Repeat("b", 64)
			case "missing_config":
				delete(e.Input.Config, "Cooldown")
			case "missing_quote":
				delete(e.Input.Quotes[0].Fields, "PosSince")
			case "extra_config":
				e.Input.Config["unexpected"] = json.RawMessage("0")
			case "extra_quote":
				e.Input.Quotes[0].Fields["unexpected"] = json.RawMessage("0")
			case "external_object":
				e.Input.Config["Proactive"] = json.RawMessage("{}")
			case "output":
				e.Output.Actions = []Action{{Ticker: "SBER", IsBuy: true, Shares: 100}}
			case "digest":
				e.Digest = decisionTestCode
				rehash = false
			case "missing_call":
				e.Calls = nil
			case "extra_call":
				e.Calls = append(e.Calls, e.Calls[0])
			case "wrong_method":
				e.Calls[0].Method = "rules.Enabled"
			case "wrong_request":
				e.Calls[0].Request = json.RawMessage(`{"Ticker":"OTHER"}`)
			case "missing_threshold":
				e.Calls[0].Response = json.RawMessage(`{"Forbidden":true}`)
			case "null_response":
				e.Calls[0].Response = json.RawMessage("null")
			}
			if out, err := replayDecisionEnvelope(decisionTestEncode(t, e, rehash), decisionTestCode); err == nil || out != nil {
				t.Fatal("accepted modified witness")
			}
		})
	}
}

func TestDecisionEnvelopeStrictJSON(t *testing.T) {
	e := decisionTestCapture(t, decisionTestArguments(), decisionDependencies{}, nil)
	raw := decisionTestEncode(t, e, false)
	for _, bad := range [][]byte{append(raw, []byte(" {}")...), bytes.Replace(raw, []byte(`"Version":`), []byte(`"Version":"duplicate","Version":`), 1), bytes.Replace(raw, []byte(`"At":`), []byte(`"unknown":`), 1), []byte("null"), bytes.Repeat([]byte(" "), decisionEnvelopeMaxBytes+1)} {
		if _, err := replayDecisionEnvelope(bad, decisionTestCode); err == nil {
			t.Fatal("accepted malformed witness")
		}
	}
}

func TestDecisionDependencyTapeAllMethodsAndOrder(t *testing.T) {
	p := &decisionTestProactive{allow: true, exit: true}
	r := &decisionTestRules{}
	u := &decisionTestTune{}
	record := &decisionTape{recording: true, live: decisionDependencies{Proactive: p, Rules: r}, provider: u}
	run := func(tape *decisionTape) {
		pr := &decisionProactiveTape{tape}
		rr := &decisionRulesTape{tape}
		tu := &decisionTuneTape{tape}
		pr.Filter("SBER", "2026-10-09", decisionTestArguments().At, 100, 1, .8)
		b := pr.BranchByID("SBER", "branch1")
		pr.ExitCheck(b, 102, 100, true, 5, 1, 80)
		pr.PlanATR("SBER")
		pr.ResistAbove("SBER", 100)
		rr.Enabled("S2")
		rr.ScalePct("S2")
		tu.Active(tune.EntryCtx{Ticker: "SBER"})
	}
	run(record)
	if record.err != nil || len(record.calls) != 8 {
		t.Fatal(record.err)
	}
	replay := &decisionTape{calls: record.calls}
	run(replay)
	if replay.err != nil || replay.next != 8 || p.calls != 5 || r.calls != 2 || u.calls != 1 {
		t.Fatal("dependency replay failed", replay.err)
	}
	reordered := append([]decisionCall(nil), record.calls...)
	reordered[0], reordered[1] = reordered[1], reordered[0]
	replay = &decisionTape{calls: reordered}
	run(replay)
	if replay.err == nil {
		t.Fatal("reordering accepted")
	}
	for _, method := range []string{"Observe", "Report", "Version", "Close"} {
		tape := &decisionTape{}
		provider := &decisionTuneTape{tape}
		switch method {
		case "Observe":
			provider.Observe(tune.EntryCtx{}, tune.Outcome{}, time.Time{})
		case "Report":
			provider.Report(time.Time{}, 0, 0)
		case "Version":
			provider.Version()
		case "Close":
			provider.Close()
		}
		if tape.err == nil {
			t.Fatal("unexpected training call accepted")
		}
	}
}

func TestDecisionEnvelopeTypedNilServices(t *testing.T) {
	var proactiveNil *decisionTestProactive
	var tuneNil *decisionTestTune
	var rulesNil *decisionTestRules
	e := decisionTestCapture(t, decisionTestArguments(), decisionDependencies{Proactive: proactiveNil, Rules: rulesNil}, tuneNil)
	if e.Services.Proactive || e.Services.Rules || e.Services.Tune || len(e.Output.Actions) != 1 {
		t.Fatal("typed nil treated as service")
	}
}

func TestDecisionEnvelopeRejectsAliasedMutableInputs(t *testing.T) {
	a := decisionTestArguments()
	a.Config.ProactivePeak = a.Peak
	if _, err := decisionInputSnapshot(a); err == nil {
		t.Fatal("shared mutable map lost silently")
	}
	a = decisionTestArguments()
	g := &gateCounts{peak: 1}
	a.Gates["A"] = g
	a.Gates["B"] = g
	if _, err := decisionInputSnapshot(a); err == nil {
		t.Fatal("shared gate pointer lost silently")
	}
}

// Export is opt-in, test-binary-only. The source identity is supplied by the
// research manifest builder. Nothing attaches to Cycle or a broker.
func TestDecisionEnvelopeFixtureExport(t *testing.T) {
	dir := os.Getenv("TRADERTIP_DECISION_FIXTURE_OUT")
	if dir == "" {
		t.Skip("fixture export not requested")
	}
	id := os.Getenv("TRADERTIP_DECISION_CODE_ID")
	if !decisionValidHash(id) {
		t.Fatal("explicit source manifest SHA256 required")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"buy", "hold", "sell", "tune_veto", "proactive_exit"} {
		a := decisionTestArguments()
		deps := decisionDependencies{}
		var provider tune.ParamProvider
		switch name {
		case "hold":
			a.Free = 0
		case "sell":
			a.Quotes[0].Signal = strategy.Sell
			a.Positions["SBER"] = 30
		case "tune_veto":
			provider = &decisionTestTune{forbidden: true}
		case "proactive_exit":
			a.Positions["SBER"] = 20
			a.Average["SBER"] = 100
			a.Config.ProactBranches = map[string]string{"SBER": "branch1"}
			pin, err := proactive.SealEntryExit((&decisionTestProactive{}).branch(), a.At)
			if err != nil {
				t.Fatal(err)
			}
			a.Config.ProactExits = map[string]*proactive.EntryExit{"SBER": pin}
			deps.Proactive = &decisionTestProactive{exit: true}
		}
		e, err := captureDecisionEnvelope(a, id, deps, provider)
		if err != nil {
			t.Fatal(err)
		}
		raw := decisionTestEncode(t, e, false)
		if _, err = replayDecisionEnvelope(raw, id); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, name+".json"), append(raw, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
		t.Logf("synthetic fixture %s: actions=%d calls=%d digest=%s", name, len(e.Output.Actions), len(e.Calls), e.Digest)
	}
}

func TestDecisionEnvelopeFixtureReplay(t *testing.T) {
	dir := os.Getenv("TRADERTIP_DECISION_FIXTURE_IN")
	if dir == "" {
		t.Skip("fixture replay not requested")
	}
	id := os.Getenv("TRADERTIP_DECISION_CODE_ID")
	if !decisionValidHash(id) {
		t.Fatal("explicit source manifest SHA256 required")
	}
	for _, name := range []string{"buy", "hold", "sell", "tune_veto", "proactive_exit"} {
		raw, err := os.ReadFile(filepath.Join(dir, name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		out, err := replayDecisionEnvelope(raw, id)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := 1
		if name == "hold" || name == "tune_veto" {
			want = 0
		}
		if len(out.Actions) != want {
			t.Fatalf("%s: unexpected actions", name)
		}
		t.Logf("independent replay %s: PASS", name)
	}
}
