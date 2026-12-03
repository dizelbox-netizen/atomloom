package main

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func TestProactiveBudgetHandCalculatedFillSequences(t *testing.T) {
	type fill struct {
		buy              bool
		qty              int
		price, fee, want float64
	}
	for _, tc := range []struct {
		name    string
		fills   []fill
		wantQty int
	}{
		{"long", []fill{{true, 10, 100, 1, -1}, {false, 5, 110, .55, 48.45}, {false, 5, 80, .4, -51.95}}, 0},
		{"short", []fill{{false, 10, 100, 1, -1}, {true, 5, 90, .45, 48.55}, {true, 5, 120, .6, -52.05}}, 0},
		{"weighted additions", []fill{{true, 10, 100, 1, -1}, {true, 10, 120, 1.2, -2.2}, {false, 15, 130, 1.95, 295.85}, {false, 5, 140, .7, 445.15}}, 0},
		{"long to short reversal", []fill{{true, 10, 100, 1, -1}, {false, 15, 110, 1.65, 97.35}, {true, 5, 100, .5, 146.85}}, 0},
		{"short to long reversal", []fill{{false, 10, 100, 1, -1}, {true, 15, 90, 1.35, 97.65}, {false, 5, 100, .5, 147.15}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := proactiveBudgetFixture(t, "")
			store, err := trades.NewStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			e.SetTrades(store)
			at := time.Now()
			original := e.fixtureEntryDecision("SBER", tc.fills[0].buy, tc.fills[0].price, "fixture", nil, at)
			var observed []map[string]any
			for i, f := range tc.fills {
				if tc.name == "weighted additions" && i == 1 {
					proactiveBudgetFill(e, f.buy, f.qty, f.price, f.fee, at.Add(time.Duration(i)*time.Second), original)
				} else {
					proactiveBudgetFill(e, f.buy, f.qty, f.price, f.fee, at.Add(time.Duration(i)*time.Second))
				}
				if got := e.cfg.Proactive.Stats().DayPnL; math.Abs(got-f.want) > 1e-8 {
					list, _ := store.All()
					for _, tr := range list {
						t.Logf("outcome exclusion: %s; %+v", trades.LearningOutcomeExclusion(tr, at.Add(time.Duration(i)*time.Second)), tr)
					}
					t.Fatalf("fill %d: budget %v want %v", i, got, f.want)
				}
				lp := e.ledger["SBER"]
				observed = append(observed, map[string]any{"buy": f.buy, "shares": f.qty, "price": f.price, "fee": f.fee, "budget": e.cfg.Proactive.BudgetState(), "qty": lp.qty, "avg": lp.avg, "realized": lp.realized, "commission": lp.commission})
			}
			if e.ledger["SBER"].qty != tc.wantQty {
				t.Fatal("position mismatch")
			}
			if root := os.Getenv("TRADERTIP_PROACTIVE_BUDGET_EXPORT"); root != "" {
				if err := os.MkdirAll(root, 0700); err != nil {
					t.Fatal(err)
				}
				closed, err := store.All()
				if err != nil {
					t.Fatal(err)
				}
				raw, err := json.MarshalIndent(map[string]any{"schema": "proactive-budget-vector-v1", "name": tc.name, "observed": observed, "closed": closed}, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, strings.ReplaceAll(tc.name, " ", "-")+".json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestProactiveBudgetUnconfirmedProfitCannotFundPartialRisk(t *testing.T) {
	for _, source := range []string{"estimated", "unknown"} {
		e := proactiveBudgetFixture(t, "")
		at := time.Now()
		e.fillMu.Lock()
		e.applyFillSerial("SBER", true, 10, 100, 1, "fixture", "", nil, at, false, source)
		e.fillMu.Unlock()
		proactiveBudgetFill(e, false, 5, 110, .55, at.Add(time.Second))
		if got := e.cfg.Proactive.Stats().DayPnL; math.Abs(got+1.55) > 1e-8 {
			t.Fatalf("%s profit funded risk: %v", source, got)
		}
		proactiveBudgetFill(e, false, 5, 80, .4, at.Add(2*time.Second))
		if got := e.cfg.Proactive.Stats().DayPnL; math.Abs(got+101.95) > 1e-8 {
			t.Fatalf("%s loss/fee disappeared: %v", source, got)
		}
	}
}

func TestProactiveBudgetSubmissionBlocksEntriesButAllowsReduction(t *testing.T) {
	e := proactiveBudgetFixture(t, "")
	at := time.Now()
	proactiveBudgetFill(e, true, 10, 100, 1, at)
	proactiveBudgetFill(e, false, 5, 90, .45, at.Add(time.Second))
	b := &fakeBroker{}
	e.br = b
	if err := e.place(context.Background(), Action{Ticker: "OTHER", IsBuy: true, Shares: 1, Price: 100}, nil); err == nil || b.buys != 0 {
		t.Fatal("exhausted budget reached broker", err, b.buys)
	}
	if err := e.place(context.Background(), Action{Ticker: "SBER", Shares: 5, Price: 90, Reason: "reduce"}, nil); err != nil {
		t.Fatal("budget blocked reduction", err)
	}
	if e.ledger["SBER"].qty != 0 {
		t.Fatal("reduction not applied")
	}
}

func TestProactiveBudgetMissingLegacyCheckpointHoldsOnlyEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.ledger["SBER"] = &ledgerPos{qty: 5, opened: 5, avg: 100}
	e.saveState()
	r := proactiveBudgetFixture(t, path)
	r.RestoreState()
	if s := r.cfg.Proactive.BudgetState(); !s.Unknown {
		t.Fatal("legacy budget invented", s)
	}
	if err := r.place(context.Background(), Action{Ticker: "OTHER", IsBuy: true, Shares: 1, Price: 100}, nil); err == nil {
		t.Fatal("unknown history allowed new risk")
	}
	if err := r.place(context.Background(), Action{Ticker: "SBER", Shares: 5, Price: 100, Reason: "reduce"}, nil); err != nil {
		t.Fatal("legacy hold blocked reduction", err)
	}
	r.RestoreState()
	if ok, _ := r.cfg.Proactive.EntryBudgetAllowed(); ok {
		t.Fatal("checkpoint cleared unknown hold")
	}
}

func TestProactiveBudgetPartialBrokerFillDuplicateAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &partialThenFullBroker{}
	e := proactiveBudgetFixture(t, path)
	e.br = b
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, ProactMul: .5}, nil); err != nil {
		t.Fatal(err)
	}
	first := e.cfg.Proactive.BudgetState()
	r := proactiveBudgetFixture(t, path)
	r.br = b
	r.RestoreState()
	if got := r.cfg.Proactive.BudgetState(); got != first {
		t.Fatal("partial checkpoint mismatch", got, first)
	}
	r.refreshWorking(context.Background())
	before := r.cfg.Proactive.BudgetState()
	r.refreshWorking(context.Background())
	if got := r.cfg.Proactive.BudgetState(); got != before || got.Entries != 1 {
		t.Fatal("duplicate changed budget", got, before)
	}
}

func TestProactiveBudgetCycleCannotEraseNewSessionFill(t *testing.T) {
	e := proactiveBudgetFixture(t, "")
	at := time.Now()
	day := at.In(risk.MSK).Format("2006-01-02")
	proactiveBudgetFill(e, true, 10, 100, 1, at)
	e.proactDay = ""
	e.proactiveCycle(nil, nil, 5, at)
	if s := e.cfg.Proactive.BudgetState(); s.Date != day || s.PnL != -1 {
		t.Fatal("cycle erased opening fill", s)
	}
}

func TestProactiveBudgetDashboardReportsRestoredBudget(t *testing.T) {
	e := proactiveBudgetFixture(t, "")
	day := time.Now().In(risk.MSK).Format("2006-01-02")
	s := proactive.BudgetState{Version: 1, Date: day, Entries: 1, PnL: -51.45}
	if err := e.cfg.Proactive.RestoreBudget(&s, day); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{eng: e, tuneDataDir: t.TempDir()}
	w := httptest.NewRecorder()
	d.apiProactiveStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/proactive/state", nil))
	var got proactiveStateResp
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || got.Live.Budget == nil || *got.Live.Budget != s || got.Live.BudgetReason == "" {
		t.Fatalf("dashboard hid persisted risk hold: %s", w.Body.String())
	}
}

func TestProactiveBudgetNativeGuardRechecksAfterWait(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "state.json")
		b := &revocationEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path}
		e := dailyRiskBudgetEngine(t, path, b)
		day := time.Now().In(risk.MSK).Format("2006-01-02")
		b.beforePost = func() {
			if unknown {
				if err := e.cfg.Proactive.RestoreBudget(nil, day); err != nil {
					t.Fatal(err)
				}
			} else {
				e.cfg.Proactive.ObserveCash(day, -50)
			}
		}
		a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now())
		if err := e.place(context.Background(), a, nil); err == nil || b.entered != 1 || b.effects != 0 {
			t.Fatal("late proactive budget refusal reached broker effect", err, b.entered, b.effects)
		}
		if e.entryCountSnapshot() != 0 || e.cfg.Proactive.BudgetState().Entries != 0 {
			t.Fatal("unsent request spent admission quota")
		}
	}
}

func TestProactiveBudgetActualBrowser(t *testing.T) {
	node, script, output := os.Getenv("PB1_BROWSER_NODE"), os.Getenv("PB1_BROWSER_SCRIPT"), os.Getenv("PB1_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated browser driver required")
	}
	for _, mode := range []string{"known", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			e := proactiveBudgetFixture(t, path)
			at := time.Now()
			riskConfig := e.rk.Config()
			riskConfig.MaxDailyLoss = .005
			e.rk = risk.New(riskConfig)
			if _, err := e.updateRiskCheckpoint(10000, at); err != nil {
				t.Fatal(err)
			}
			proactiveBudgetFill(e, true, 10, 100, 1, at)
			proactiveBudgetFill(e, false, 5, 90, .45, at.Add(time.Second))
			r := proactiveBudgetFixture(t, path)
			r.rk = risk.New(riskConfig)
			r.RestoreState()
			if mode == "unknown" {
				if err := r.cfg.Proactive.RestoreBudget(nil, at.In(risk.MSK).Format("2006-01-02")); err != nil {
					t.Fatal(err)
				}
			}
			br := &workflowTestBroker{cash: 10000}
			r.br = br
			d := newDashboard(nil, workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, &Portfolio{Deposit: 10000}, br, r.jn, r, "fixture", 5, 1, 2, 0, 0, 0, false, false, 0, 0, "")
			d.ctx = context.Background()
			d.tuneDataDir = t.TempDir()
			h := d.handler()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != http.MethodGet {
					http.Error(w, "read-only fixture", 405)
					return
				}
				h.ServeHTTP(w, req)
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, node, script, server.URL, filepath.Join(output, mode), mode)
			cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
			raw, err := cmd.CombinedOutput()
			t.Log(string(raw))
			if err != nil {
				t.Fatal("proactive budget browser", err)
			}
			br.mu.Lock()
			requests := br.requests
			br.mu.Unlock()
			if requests != 0 {
				t.Fatal("browser submitted an order")
			}
		})
	}
}
