package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func proactiveExitActionFixture(t *testing.T, at time.Time) Action {
	t.Helper()
	acts := proactiveRuntimeActions(proactiveRuntimeController(t, at), at)
	if len(acts) != 1 || acts[0].ProactExit == nil {
		t.Fatal("missing original exit capture", acts)
	}
	a := acts[0]
	a.Shares = 10
	a.Price = 100
	return a
}

func TestProactiveExitChangedCurrentPlanCannotReplaceOriginal(t *testing.T) {
	e, at := proactiveExitOpenFixture(t, "")
	pin := proactive.CopyEntryExit(e.ledger["SBER"].proactExit)
	if pin == nil {
		t.Fatal("opening fill lost capsule")
	}
	cfg := proactive.DefaultCfg()
	cfg.FlatMins = 10000
	c := proactive.NewIsolated(cfg)
	aggs := map[string]proactive.DayAgg{at.AddDate(0, 0, -1).Format("2006-01-02"): {High: 100, Low: 90, VWAP: 95, ATR: 100, MedianVol: 10000, Close: 95}}
	c.Feed("SBER", at.Format("2006-01-02"), at, 100, 1000, aggs)
	if changed := c.BranchByID("SBER", pin.BranchID); changed == nil || changed.Exit.FlatMins == pin.Plan.FlatMins {
		t.Fatal("fixture did not replace same branch ID")
	}
	e.cfg.Proactive = c
	requirePinnedFlatExit(t, proactiveExitActions(e, at.Add(time.Hour), at))
	if *e.ledger["SBER"].proactExit != *pin {
		t.Fatal("controller change rewrote position plan")
	}
}

func TestProactiveExitDeferredPartialDuplicateAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	at := time.Now().In(risk.MSK)
	a := proactiveExitActionFixture(t, at)
	b := &proactiveDeferredBroker{}
	e := recoveryEngine(t, path, b, nil)
	if err := e.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	if e.ledger["SBER"] != nil || e.cfg.ProactExits["SBER"] != nil {
		t.Fatal("unfilled order labelled position")
	}
	events := readSubmissionEvents(t, path)
	if len(events) != 2 || events[0].ProactExit == nil || *events[0].ProactExit != *a.ProactExit {
		t.Fatal("intent omitted original exit")
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if len(r.pending) != 1 || r.pending[0].ProactExit == nil || *r.pending[0].ProactExit != *a.ProactExit {
		t.Fatal("pending restore lost capsule")
	}
	b.state.Status = statusPartial
	b.state.FilledShares = 5
	b.state.Price = 100
	r.refreshWorking(context.Background())
	if p := r.ledger["SBER"]; p == nil || p.proactExit == nil || *p.proactExit != *a.ProactExit {
		t.Fatal("first deferred fill lost capsule")
	}
	s := recoveryEngine(t, path, b, nil)
	s.RestoreState()
	b.state.Status = statusFilled
	b.state.FilledShares = 10
	s.refreshWorking(context.Background())
	s.refreshWorking(context.Background())
	if p := s.ledger["SBER"]; p.qty != 10 || p.proactExit == nil || *p.proactExit != *a.ProactExit {
		t.Fatal("partial fill/restart changed capsule")
	}
	j, err := readOrderFillJournal(context.Background(), path+".fills.jsonl")
	if err != nil || j.Orders["deferred"].RecordedDeltas != 2 || j.Orders["deferred"].ProactExit == nil || *j.Orders["deferred"].ProactExit != *a.ProactExit {
		t.Fatal("execution journal lost capsule", err)
	}
	if root := os.Getenv("TRADERTIP_PROACTIVE_EXIT_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		raw, err := json.MarshalIndent(map[string]any{"action": a, "intent": events[0], "pending": r.pending[0], "positionCapsule": s.ledger["SBER"].proactExit, "fills": j.Orders["deferred"]}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "lifecycle.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		checkpoint, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "checkpoint.json"), checkpoint, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProactiveExitProposalCopiesAndRevisionIncludeFullCapsule(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	a := proactiveExitActionFixture(t, time.Now().In(risk.MSK))
	if err := e.proposeContext(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	original := proactive.CopyEntryExit(e.pending[0].ProactExit)
	revision := proposalRevision(e.pending[0])
	a.ProactExit.Plan.FlatMins++
	for _, list := range [][]*PendingOrder{e.Orders(), e.PendingOrders()} {
		list[0].ProactExit.Plan.FlatMins++
	}
	if *e.pending[0].ProactExit != *original {
		t.Fatal("caller changed pending capsule")
	}
	e.pending[0].ProactExit.Plan.FlatMins++
	if proposalRevision(e.pending[0]) == revision {
		t.Fatal("changed exit rules reused client confirmation")
	}
}

func TestProactiveExitInvalidOrMissingNewEntryCannotReachBroker(t *testing.T) {
	for _, kind := range []string{"changed", "missing", "future", "ticker", "side"} {
		e := proactiveBudgetFixture(t, "")
		b := &fakeBroker{}
		e.br = b
		a := proactiveExitActionFixture(t, time.Now().In(risk.MSK))
		switch kind {
		case "changed":
			a.ProactExit.Plan.FlatMins++
		case "missing":
			a.ProactExit = nil
		case "future":
			a.ProactExit.CapturedAt = time.Now().Add(time.Hour)
		case "ticker":
			a.Ticker = "OTHER"
		case "side":
			a.IsBuy = false
		}
		if err := e.place(context.Background(), a, nil); err == nil || b.buys != 0 || b.sells != 0 {
			t.Fatal("invalid capsule reached broker", kind, err)
		}
	}
}

func TestProactiveExitLegacyNeverUsesCurrentBranchButKeepsProtectiveExit(t *testing.T) {
	at := time.Now().In(risk.MSK)
	c := proactiveRuntimeController(t, at)
	cfg := EngineConfig{Proactive: c, ProactBranches: map[string]string{"SBER": "SBER|breakoutHigh|prevHigh|100"}, PanicStopPct: .01}
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cfg = cfg
	if acts := proactiveExitActions(e, at.Add(time.Hour), at); len(acts) != 0 {
		t.Fatal("legacy position acquired a fabricated original plan", acts)
	}
	q := mkQuote("SBER", 98, 0, 0, strategy.Hold)
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 5}, 10000, 10000, constLot(""), nil, at, map[string]float64{"SBER": 100}, nil, 0, nil, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 5 {
		t.Fatal("legacy plan absence blocked independent reduction", acts)
	}
}

func TestProactiveExitOwnedConfigAndNativeReplayPreserveCapsule(t *testing.T) {
	at := proactiveRuntimeAt()
	action := proactiveExitActionFixture(t, at)
	args := decisionTestArguments()
	args.At = at.Add(time.Hour)
	args.Config.Proactive = proactiveRuntimeController(t, at)
	args.Config.ProactBranches = map[string]string{"SBER": action.ProactBranch}
	args.Config.ProactExits = map[string]*proactive.EntryExit{"SBER": action.ProactExit}
	args.Quotes[0].Price = 99.8
	args.Quotes[0].Signal = strategy.Hold
	args.Quotes[0].PosSince = at
	args.Positions["SBER"] = 5
	args.Average["SBER"] = 100
	args.Instruments["SBER"] = decisionInstrument{Lot: 1, Tick: .01, KnownAt: at.Add(-time.Hour), Source: "synthetic-test-only"}
	owned := ownEngineConfig(args.Config)
	owned.ProactExits["SBER"].Plan.FlatMins++
	if args.Config.ProactExits["SBER"].Validate() != nil {
		t.Fatal("config clone aliases original")
	}
	code := os.Getenv("TRADERTIP_PROACTIVE_RUNTIME_CODE_ID")
	if code == "" {
		code = decisionTestCode
	}
	_, env, err := observeDecision(args, code, func(string) int { return 1 }, productionDecisionDependencies(args.Config), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	result, err := replayDecisionEnvelope(raw, code)
	if err != nil || result == nil {
		t.Fatal("native decision replay lost capsule", err)
	}
	if len(env.Output.Actions) != 1 || env.Output.Actions[0].Shares != 5 {
		t.Fatal("pinned exit not used", env.Output.Actions)
	}
	decoded, err := env.Input.restore()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded.Config.ProactExits, args.Config.ProactExits) {
		t.Fatal("witness omitted original plan")
	}
	if root := os.Getenv("TRADERTIP_PROACTIVE_EXIT_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "native-decision.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProactiveExitAdditionalFillCannotRelabelPositionAndCloseClearsIt(t *testing.T) {
	e, at := proactiveExitOpenFixture(t, "")
	original := proactive.CopyEntryExit(e.ledger["SBER"].proactExit)
	b := original.Branch()
	b.Exit.FlatMins += 100
	changed, err := proactive.SealEntryExit(b, at)
	if err != nil {
		t.Fatal(err)
	}
	o := &orderFillEvidence{OrderID: "different-order", Ticker: "SBER", Buy: true, RequestedShares: 5, CumulativeShares: 5, CumulativeNotional: 500, CumulativeCommission: .1, ProactBranch: changed.BranchID, ProactMul: .5, ProactExit: changed}
	e.fillMu.Lock()
	e.applyFillRecordedSerial("SBER", true, 5, 100, .1, "additional", "", nil, at.Add(time.Second), false, "broker", o)
	e.fillMu.Unlock()
	if *e.ledger["SBER"].proactExit != *original || *e.cfg.ProactExits["SBER"] != *original {
		t.Fatal("another order replaced original exit rules")
	}
	e.applyFill("SBER", false, 10, 100, .1, "reduce", "", nil, at.Add(2*time.Second), true)
	if e.ledger["SBER"].proactExit != nil || e.cfg.ProactExits["SBER"] != nil {
		t.Fatal("closed position retained obsolete plan")
	}
}

func TestProactiveExitCheckpointConflictBlocksNewRisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	_, _ = proactiveExitOpenFixture(t, path)
	st, err := LoadEngineState(path)
	if err != nil {
		t.Fatal(err)
	}
	st.ProactBranches = map[string]string{"SBER": "another-branch"}
	if err := SaveEngineState(path, *st); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if err := r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1, Price: 100}); err == nil {
		t.Fatal("conflicting branch checkpoint granted new risk")
	}
	if r.ledger["SBER"].proactExit == nil || r.ledger["SBER"].proactExit.BranchID == "another-branch" {
		t.Fatal("legacy map replaced sealed original plan")
	}
	if err := r.checkAccountingOrder(Action{Ticker: "SBER", Shares: 5}); err != nil {
		t.Fatal("entry hold blocked independent reduction", err)
	}
}

func TestProactiveExitIndependentRuleVectors(t *testing.T) {
	at := proactiveRuntimeAt()
	c := proactiveRuntimeController(t, at)
	var rows []map[string]any
	for _, long := range []bool{true, false} {
		id := "SBER|breakoutHigh|prevHigh|100"
		if !long {
			id = "SBER|breakoutLow|prevLow|90"
		}
		p, err := proactive.SealEntryExit(c.BranchByID("SBER", id), at)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range []struct {
			price  float64
			bars   int
			volume float64
		}{{99.8, 20, 100}, {100.2, 20, 100}, {103, 20, 100}, {97, 20, 100}, {99.8, 0, 10000}, {100.2, 0, 10000}} {
			bad, reason := c.ExitCheck(p.Branch(), v.price, 100, long, v.bars, 5, v.volume)
			rows = append(rows, map[string]any{"capsule": p, "price": v.price, "average": 100, "long": long, "bars": v.bars, "step": 5, "volume": v.volume, "exit": bad, "reason": reason})
		}
	}
	if root := os.Getenv("TRADERTIP_PROACTIVE_EXIT_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		raw, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "rules.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProactiveExitTimeframeChangeCannotAlterOriginalTimer(t *testing.T) {
	e, at := proactiveExitOpenFixture(t, "")
	pin := e.cfg.ProactExits["SBER"]
	if pin == nil || pin.StepMinutes != 5 {
		t.Fatal("original timeframe not captured")
	}
	e.cfg.StepMins = 60
	// The captured 5-minute timer must still exit after the original FlatMins;
	// using the new 60-minute bar would postpone it until a whole hour elapsed.
	atExit := at.Add(time.Duration(pin.Plan.FlatMins) * time.Minute)
	requirePinnedFlatExit(t, proactiveExitActions(e, atExit, at))
}
