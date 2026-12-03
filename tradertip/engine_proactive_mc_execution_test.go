package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func mcExecutionFixture(t *testing.T, br broker.Broker) (*Engine, Action, proactive.MCGate) {
	t.Helper()
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), br, nil)
	cfg := proactive.DefaultCfg()
	cfg.Enabled = true
	cfg.MCSim = 128
	cfg.MaxTradesPerDay = 0
	e.cfg.Proactive, e.cfg.ProactiveCfg = proactive.NewIsolated(cfg), &cfg
	at := time.Now()
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100, StopDist: .05, ProactMul: .5}, at)
	report := proactiveMCReport(&cfg, mcRegressionBars(at, 120), a.Price, nil, a.StopDist, true, 0, proactive.MCObservation{Ticker: a.Ticker, AsOf: at, ObservedAt: at, IntervalMinutes: 5})
	if report.Status != "EVALUATED" {
		t.Fatal(report.Reason)
	}
	if err := e.recordProactiveMC(report); err != nil {
		t.Fatal(err)
	}
	id, err := e.bindProactiveMC(a, report, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.ProactMCID = id
	return e, a, report
}

func TestMCExecutionExactCandidateAndImmutableObservation(t *testing.T) {
	e, a, _ := mcExecutionFixture(t, &fakeBroker{})
	if err := e.checkProactiveMCEntry(a, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"price", "shares", "stop", "side", "ticker", "multiplier", "branch", "decision", "policy", "missing", "unknown"} {
		b := a
		switch kind {
		case "price":
			b.Price++
		case "shares":
			b.Shares++
		case "stop":
			b.StopDist += .01
		case "side":
			b.IsBuy = false
		case "ticker":
			b.Ticker = "OTHER"
		case "multiplier":
			b.ProactMul = .75
		case "branch":
			b.ProactBranch = "other"
		case "decision":
			b.EntryDecision = nil
		case "policy":
			b.PolicyID = "other"
		case "missing":
			b.ProactMCID = ""
		case "unknown":
			b.ProactMCID = strings.Repeat("a", 64)
		}
		if e.checkProactiveMCEntry(b, time.Now()) == nil {
			t.Error("changed candidate accepted", kind)
		}
	}
	if e.checkProactiveMCEntry(a, time.Now().Add(3*time.Minute)) == nil {
		t.Fatal("receipt silently renewed")
	}
	e.cfg.ProactiveCfg.MCScale = !e.cfg.ProactiveCfg.MCScale
	if e.checkProactiveMCEntry(a, time.Now()) == nil {
		t.Fatal("changed settings accepted")
	}
	e.cfg.ProactiveCfg = nil
	if e.checkProactiveMCEntry(a, time.Now()) == nil {
		t.Fatal("detached gate accepted stale candidate")
	}
}

func TestMCExecutionRecomputesReportAndRequiresStoredInput(t *testing.T) {
	e, a, report := mcExecutionFixture(t, &fakeBroker{})
	report.Result.PStop = .5
	if _, err := e.bindProactiveMC(a, report, time.Now()); err == nil {
		t.Fatal("supplied result trusted without recomputation")
	}
	report.Result.PStop = 0
	changedClock := report.Input.Observation
	changedClock.ObservedAt = changedClock.ObservedAt.Add(time.Millisecond)
	changedClock.AsOf = changedClock.ObservedAt
	shifted := proactive.EvaluateMC(*e.cfg.ProactiveCfg, proactive.PrepareMC(report.Input.Bars, changedClock), a.Price, report.StopFraction, report.TakeFraction, true, 0)
	if _, err := e.bindProactiveMC(a, shifted, changedClock.AsOf); err == nil {
		t.Fatal("different receipt clock relabelled original entry evidence")
	}
	path := filepath.Join(e.statePath+".mc-data", report.Input.DataID+".json")
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.bindProactiveMC(a, report, time.Now()); err == nil {
		t.Fatal("changed closed-data object bound")
	}
}

func TestMCExecutionPlacementLinksIntentPendingAndFill(t *testing.T) {
	br := &fakeBroker{}
	e, a, _ := mcExecutionFixture(t, br)
	if err := e.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	events := readSubmissionEvents(t, e.statePath)
	j, err := readOrderFillJournal(context.Background(), e.statePath+".fills.jsonl")
	if err != nil || len(events) != 2 || events[0].ProactMCID != a.ProactMCID || len(e.pending) != 1 || e.pending[0].ProactMCID != a.ProactMCID || j.Orders[e.pending[0].OrderID].ProactMCID != a.ProactMCID {
		t.Fatal("MC linkage lost", events, j, err)
	}
	if e.checkProactiveMCEntry(a, time.Now()) == nil {
		t.Fatal("used evaluation authorized another request")
	}
	if root := os.Getenv("TRADERTIP_MC_EXECUTION_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		for name, path := range map[string]string{"binding.jsonl": e.statePath + ".mc-candidates.jsonl", "submissions.jsonl": e.statePath + ".submissions.jsonl", "fills.jsonl": e.statePath + ".fills.jsonl", "checkpoint.json": e.statePath} {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		raw, err := json.MarshalIndent(a, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, "action.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMCExecutionLateNativeRevocationCannotPost(t *testing.T) {
	br := &revocationEngineBroker{snapshotBroker: validSnapshotBroker(), t: t}
	e, a, _ := mcExecutionFixture(t, br)
	br.path = e.statePath
	br.beforePost = func() { e.cfg.ProactiveCfg.MCMaxPStop = .5 }
	err := e.place(context.Background(), a, nil)
	if err == nil || br.entered != 1 || br.effects != 0 || e.entryAttempts != 1 || e.entryCountSnapshot() != 0 {
		t.Fatal("late MC revocation reached broker effect", err, br.entered, br.effects)
	}
	history, err := readSubmissionHistory(e.statePath + ".submissions.jsonl")
	if err != nil || len(history) != 1 || history[0].Completion == nil || history[0].Completion.BrokerOrderID != "" || history[0].Intent.ProactMCID != a.ProactMCID {
		t.Fatal("unsent request acquired broker evidence", history, err)
	}
}

func TestMCExecutionPriceLiftCannotReuseOldEvaluation(t *testing.T) {
	br := &fakeBroker{ask: 101, bid: 99}
	e, a, _ := mcExecutionFixture(t, br)
	e.cfg.LivePrice = true
	if err := e.place(context.Background(), a, nil); err == nil || br.buys != 0 {
		t.Fatal("repriced order reused prior MC", err, br.buys)
	}
}

func TestMCExecutionProposalRevisionAndRestartAreFailClosed(t *testing.T) {
	e, a, _ := mcExecutionFixture(t, &fakeBroker{})
	if err := e.proposeContext(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	revision := proposalRevision(e.pending[0])
	copy := *e.pending[0]
	copy.ProactMCID = strings.Repeat("a", 64)
	if revision == proposalRevision(&copy) {
		t.Fatal("MC change retained confirmation revision")
	}
	e.saveState()
	r := recoveryEngine(t, e.statePath, &fakeBroker{}, nil)
	r.cfg.Proactive = e.cfg.Proactive
	r.cfg.ProactiveCfg = e.cfg.ProactiveCfg
	r.RestoreState()
	if len(r.pending) != 1 || r.pending[0].ProactMCID != a.ProactMCID {
		t.Fatal("audit reference missing after restore")
	}
	if r.checkProactiveMCEntry(a, time.Now()) == nil {
		t.Fatal("checkpoint resurrected runtime capability")
	}
	e.RestoreState()
	if e.checkProactiveMCEntry(a, time.Now()) == nil {
		t.Fatal("in-process restore retained stale capability")
	}
}

func TestMCExecutionReductionDoesNotRequireNewEntryEvaluation(t *testing.T) {
	e, a, _ := mcExecutionFixture(t, &fakeBroker{})
	if err := e.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	e.cfg.ProactiveCfg.MCSim = -1
	if err := e.place(context.Background(), Action{Ticker: a.Ticker, Shares: 1, Price: 100}, nil); err != nil {
		t.Fatal("MC entry refusal blocked reduction", err)
	}
}

type mcExecutionSource struct{ workflowTestSource }

func (s mcExecutionSource) Candles(ctx context.Context, ticker string, interval int, from, to time.Time) ([]moex.Candle, error) {
	current, err := s.workflowTestSource.Candles(ctx, ticker, interval, from, to)
	if err != nil {
		return nil, err
	}
	previous := time.Now().In(time.FixedZone("MSK", 10800)).AddDate(0, 0, -1)
	previous = time.Date(previous.Year(), previous.Month(), previous.Day(), 10, 0, 0, 0, previous.Location())
	var rows []moex.Candle
	for i := 0; i < 30; i++ {
		rows = append(rows, moex.Candle{Begin: previous.Add(time.Duration(i*interval) * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 1000})
	}
	return append(rows, current...), nil
}

func TestMCExecutionActualCycleProducesBoundProposal(t *testing.T) {
	br := &workflowTestBroker{cash: 10000}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), br, nil)
	cfg := proactive.DefaultCfg()
	cfg.Enabled = true
	cfg.MCSim = 128
	cfg.Forbidden = nil
	cfg.SoftMode = true
	cfg.SoftSizeMul = 1
	e.cfg.Proactive, e.cfg.ProactiveCfg = proactive.NewIsolated(cfg), &cfg
	e.SetManual(true)
	e.cfg.MaxShare = .1 // explicit fixture order budget; independent risk caps still apply
	e.Cycle(context.Background(), mcExecutionSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	orders := e.PendingOrders()
	if len(orders) != 1 || orders[0].ProactMCID == "" {
		t.Fatalf("cycle did not produce a bound candidate: orders=%+v stats=%+v cycle=%+v refusals=%+v", orders, e.cfg.Proactive.Stats(), e.cycleObservation, e.Rejections())
	}
	if err := e.Confirm(context.Background(), orders[0].ID, orders[0].Revision); err != nil {
		t.Fatal("bound cycle proposal could not execute in fixture", err)
	}
	if br.requests != 1 || br.quantity <= 0 {
		t.Fatal("cycle/confirmation did not reach valid fixture execution")
	}
}

func TestMCExecutionPartialFillsKeepAuditAcrossRestart(t *testing.T) {
	br := &partialThenFullBroker{}
	e, a, report := mcExecutionFixture(t, br)
	a.Shares = 10
	id, err := e.bindProactiveMC(a, report, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.ProactMCID = id
	if err = e.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, e.statePath, br, nil)
	r.cfg.Proactive = e.cfg.Proactive
	r.cfg.ProactiveCfg = e.cfg.ProactiveCfg
	r.RestoreState()
	if len(r.pending) != 1 || r.pending[0].ProactMCID != id || r.pending[0].Filled != 5 {
		t.Fatal("partial checkpoint lost original MC reference")
	}
	// Accepted fills remain accounting events when new entries are refused.
	r.cfg.ProactiveCfg.MCSim = -1
	r.refreshWorking(context.Background())
	r.refreshWorking(context.Background())
	j, err := readOrderFillJournal(context.Background(), r.statePath+".fills.jsonl")
	if err != nil || j.Orders["partial-full"].ProactMCID != id || j.Orders["partial-full"].RecordedDeltas != 2 || r.ledger[a.Ticker].qty != 10 {
		t.Fatal("partial executions changed MC linkage or quantity", j, err)
	}
	raw, err := os.ReadFile(r.statePath + ".fills.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatal("unexpected fill count")
	}
	var second fillJournalRecord
	if err = json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatal(err)
	}
	second.Order.ProactMCID = strings.Repeat("a", 64)
	changed, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(t.TempDir(), "changed.jsonl")
	if err = os.WriteFile(bad, []byte(lines[0]+"\n"+string(changed)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readOrderFillJournal(context.Background(), bad); err == nil || !strings.Contains(err.Error(), "inconsistent MC fill reference") {
		t.Fatal("partial MC substitution was not detected", err)
	}
	if root := os.Getenv("TRADERTIP_MC_EXECUTION_EXPORT"); root != "" {
		if err = os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		for name, path := range map[string]string{"partial-binding.jsonl": r.statePath + ".mc-candidates.jsonl", "partial-fills.jsonl": r.statePath + ".fills.jsonl", "partial-checkpoint.json": r.statePath} {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestMCExecutionActualBrowserWorkflow(t *testing.T) {
	node, script, output := os.Getenv("MC_EXECUTION_BROWSER_NODE"), os.Getenv("MC_EXECUTION_BROWSER_SCRIPT"), os.Getenv("MC_EXECUTION_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated Chrome driver required")
	}
	root := t.TempDir()
	br := &workflowTestBroker{cash: 10000}
	journal := broker.NewJournal("")
	cfg := proactive.DefaultCfg()
	cfg.Enabled, cfg.MCSim, cfg.Forbidden, cfg.SoftMode, cfg.SoftSizeMul = true, 128, nil, true, 1
	eng := newExecutionTestEngine(EngineConfig{Manual: true, MaxShare: .1, Proactive: proactive.NewIsolated(cfg), ProactiveCfg: &cfg}, br, journal, nil, execution.CostModel{}, false)
	eng.SetStatePath(filepath.Join(root, "engine.json"))
	store, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	eng.SetTrades(store)
	source := mcExecutionSource{}
	indicator := mandatoryChoiceIndicator{strategy.Buy}
	stocks := []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}
	eng.Cycle(context.Background(), source, indicator, stocks, 1, 2, 0, 0)
	if len(eng.PendingOrders()) != 1 {
		t.Fatal("fixture must create one actual engine proposal")
	}
	if eng.PendingOrders()[0].ProactMCID == "" {
		t.Fatal("browser fixture did not use MC-bound proposal")
	}
	expected := eng.PendingOrders()[0].Shares
	quotes, _ := fetchAllQuotes(context.Background(), source, indicator, stocks, 1, 2, 0, 0, 0, 0, 0, 0, false, 0, false)
	pf := &Portfolio{Deposit: 10000, path: filepath.Join(root, "portfolio.json")}
	d := &dashboard{eng: eng, br: br, jn: journal, pf: pf, tr: store, allTr: store, account: "fixture", ctx: context.Background(), tuneDataDir: filepath.Join(root, "tune"),
		stocks: stocks, quotes: quotes, client: source, histClient: source, ind: indicator, interval: 1, history: 2, histCache: map[string]histEntry{}}
	h := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/__fixture/orders/age" {
			eng.mu.Lock()
			for _, p := range eng.pending {
				if p.Status == statusFilled {
					p.Created, p.Updated = time.Now().Add(-3*time.Minute), time.Now().Add(-2*time.Minute)
				}
			}
			eng.mu.Unlock()
			journal.Add(broker.Entry{Time: time.Now(), Ticker: "SYNTHETIC", Status: statusError,
				Message: `<img src=x onerror="window.orderJournalInjection=1"> synthetic refusal`})
			eng.noteReject("SYNTHETIC", "BUY", `<img src=x onerror="window.orderRejectInjection=1"> synthetic entry blocked`)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPost && (r.URL.Path == "/__fixture/cycle/offline" || r.URL.Path == "/__fixture/cycle/hold") {
			br.mu.Lock()
			br.unavailable = r.URL.Path == "/__fixture/cycle/offline"
			br.mu.Unlock()
			eng.Cycle(r.Context(), source, mandatoryChoiceIndicator{strategy.Hold}, stocks, 1, 2, 0, 0)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPost && (r.URL.Path == "/__fixture/account/offline" || r.URL.Path == "/__fixture/account/online") {
			br.mu.Lock()
			br.unavailable = r.URL.Path == "/__fixture/account/offline"
			br.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !(r.Method == http.MethodPost && r.URL.Path == "/api/orders/confirm") {
			http.Error(w, "fixture allows only order confirmation", http.StatusMethodNotAllowed)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, output, strconv.Itoa(expected))
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := command.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("main dashboard browser:", err)
	}
	br.mu.Lock()
	requests, quantity := br.requests, br.quantity
	br.mu.Unlock()
	if requests != 1 || quantity != expected {
		t.Fatalf("wrong actual fixture execution: requests=%d quantity=%d", requests, quantity)
	}
	if eng.requiresReconciliation() {
		t.Fatal("clean fixture execution left unresolved accounting")
	}
}
