package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func TestAdaptiveUsesSelectedAccountAndRestoresTwoPercent(t *testing.T) {
	root := t.TempDir()
	openStore := func(dir string) *trades.Store {
		t.Helper()
		store, err := trades.NewStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	selected := openStore(filepath.Join(root, "selected"))
	other := openStore(filepath.Join(root, "other"))
	all := openStore(root)
	now := time.Now().In(risk.MSK)
	add := func(store *trades.Store, id string, pnl float64, closeAt time.Time) trades.Trade {
		t.Helper()
		trade := admittedLearningTrade(id, pnl, closeAt)
		if err := store.Add(trade); err != nil {
			t.Fatal(err)
		}
		return trade
	}
	// Two prior losses belong to the selected account, on yesterday's risk day.
	add(selected, "selected-prior-1", -2, now.AddDate(0, 0, -1).Add(-time.Second))
	add(selected, "selected-prior-2", -3, now.AddDate(0, 0, -1))
	add(other, "foreign-loss-1", -5, now)
	add(other, "foreign-loss-2", -6, now)
	if trades, err := all.All(); err != nil || len(trades) != 4 {
		t.Fatalf("combined history does not cover both accounts: %d %v", len(trades), err)
	}
	path := filepath.Join(t.TempDir(), "engine.json")
	open := func() *Engine {
		e := recoveryEngine(t, path, &fakeBroker{}, selected)
		e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
		return e
	}
	e := open()
	if state := e.adaptiveSource().status(); state.Admission.Accepted != 2 || state.LossStreak != 0 || state.Scale != 1 {
		t.Fatalf("startup used another account or yesterday's streak: %+v", state)
	}
	for _, id := range []string{"selected-loss-1", "selected-loss-2"} {
		tr := add(selected, id, -5, time.Now())
		e.accountAdaptiveOutcome(tr)
		e.accountAdaptiveOutcome(tr)
	}
	e.saveState()
	add(other, "foreign-win", 20, time.Now())
	r := open()
	r.RestoreState()
	if state := r.adaptiveSource().status(); state.Admission.Accepted != 4 || state.Losses != 4 || state.LossStreak != 2 || state.Scale != .02 {
		t.Fatalf("restart lost the selected account's two-percent mode: %+v", state)
	}
	if got, _ := r.adaptiveSizeObserved(500, false); got != 10 {
		t.Fatalf("adaptive size = %d, want 10 shares", got)
	}
	d := &dashboard{eng: r}
	readAdaptive := func() adaptiveResp {
		t.Helper()
		w := httptest.NewRecorder()
		d.apiAdaptiveHandler(w, httptest.NewRequest(http.MethodGet, "/api/adaptive", nil))
		var response adaptiveResp
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != http.StatusOK {
			t.Fatalf("invalid adaptive response: %d %v", w.Code, err)
		}
		return response
	}
	nextDay := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, risk.MSK)
	response := readAdaptive()
	if response.Scale != .02 || response.LossStreak != 2 || response.NextCalendarResetAt == nil ||
		!response.NextCalendarResetAt.Equal(nextDay) {
		t.Fatalf("dashboard adaptive status disagrees with the engine: %+v", response)
	}
	r.accountAdaptiveOutcome(add(selected, "selected-win", 10, time.Now()))
	if got, _ := r.adaptiveSizeObserved(500, false); got != 500 {
		t.Fatalf("a confirmed profitable close did not restore normal size: %d", got)
	}
	if response := readAdaptive(); response.Scale != 1 || response.NextCalendarResetAt != nil {
		t.Fatalf("dashboard still shows a calendar reset after the profitable close: %+v", response)
	}
	for _, id := range []string{"selected-late-loss-1", "selected-late-loss-2"} {
		r.accountAdaptiveOutcome(add(selected, id, -5, time.Now()))
	}
	if !r.maintainClosedMarket(context.Background(), nil, nil, nextDay) {
		t.Fatal("date rollover started a trading cycle")
	}
	if state := r.adaptiveSource().status(); state.Scale != 1 || state.LossStreak != 0 || state.Losses != 6 || state.Wins != 1 {
		t.Fatalf("date rollover must reset the streak and retain confirmed closures: %+v", state)
	}
	if response := readAdaptive(); response.Scale != 1 || response.NextCalendarResetAt != nil {
		t.Fatalf("dashboard still shows a reset after the date advanced: %+v", response)
	}
}

type adaptiveRestingBroker struct {
	*portfolioRestingBroker
	onPositions func()
}

type adaptiveCycleCloseBroker struct {
	portfolioRestingBroker
}

func (*adaptiveCycleCloseBroker) MarketOrderSupported() bool { return true }

func (b *adaptiveCycleCloseBroker) Buy(ticker string, shares int, limit float64) (*broker.Order, error) {
	if ticker != "A" {
		return b.portfolioRestingBroker.Buy(ticker, shares, limit)
	}
	b.buys++
	fee := 2.0
	b.balance -= float64(shares)*limit + fee
	b.positions = []broker.Position{{Ticker: ticker, Qty: shares, AvgPrice: limit}}
	return &broker.Order{ID: "opened-a", Ticker: ticker, IsBuy: true, Shares: shares, FilledShares: shares,
		Price: limit, FilledPrice: limit, Commission: &fee, Status: broker.StatusFilled}, nil
}

func (b *adaptiveCycleCloseBroker) Sell(ticker string, shares int, limit float64) (*broker.Order, error) {
	b.sells++
	fee, fill := 2.0, 100.0
	b.balance += float64(shares)*fill - fee
	b.positions = nil
	return &broker.Order{ID: "closed-a", Ticker: ticker, Shares: shares, FilledShares: shares,
		Price: limit, FilledPrice: fill, Commission: &fee, Status: broker.StatusFilled}, nil
}

func TestAdaptiveWorkingEntryRecheckedInCycleThatClosesSecondLoss(t *testing.T) {
	for _, tc := range []struct {
		name      string
		shares    int
		cancelled int
	}{
		{name: "oversized commitment", shares: 3, cancelled: 1},
		{name: "affordable commitment", shares: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			store, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			if err := store.Add(admittedLearningTrade("first-confirmed-loss", -1, now)); err != nil {
				t.Fatal(err)
			}
			b := &adaptiveCycleCloseBroker{portfolioRestingBroker: portfolioRestingBroker{account: "fixture"}}
			b.balance = 1_010_000
			b.state = &broker.OrderState{Status: statusWorking}
			b.onCancel = func() {
				fee := 1.0
				b.state = &broker.OrderState{Status: statusCanceled, FilledShares: 1, Price: 100, Commission: &fee}
				b.positions = []broker.Position{{Ticker: "B", Qty: 1, AvgPrice: 100}}
				b.balance -= 100 + fee
			}
			open := func() *Engine {
				e := recoveryEngine(t, path, b, store)
				e.cfg.MaxShare = .005
				e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
				return e
			}
			e := open()
			ctx := context.Background()
			entry := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 110, StopDist: .02}, time.Now())
			if err := e.place(ctx, entry, nil); err != nil {
				t.Fatal(err)
			}
			if err := e.place(ctx, Action{Ticker: "B", IsBuy: true, Shares: tc.shares, Price: 100}, nil); err != nil {
				t.Fatal(err)
			}
			day := now.In(risk.MSK)
			at := time.Date(day.Year(), day.Month(), day.Day(), 11, 0, 0, 0, risk.MSK)
			if e.adaptiveSource().scale() != 1 {
				t.Fatal("a single confirmed loss reduced the order limit")
			}
			e.cycleWithDecisionClock(ctx, &exitContinuationSource{price: 100}, strategy.NewSet(strategy.SetConfig{}),
				[]Stock{{Ticker: "A"}}, 5, 2, 0, 0, func() time.Time { return at })
			rows, err := store.All()
			closed := slices.ContainsFunc(rows, func(tr trades.Trade) bool { return tr.PnL == -104 && tr.Commission == 4 })
			if err != nil || len(rows) != 2 || !closed || b.sells != 1 ||
				e.adaptiveSource().scale() != .02 || e.CycleObservation().State != "completed" {
				t.Fatalf("expected the cycle to account for the second loss after fees: trades=%+v, err=%v, cycle=%+v",
					rows, err, e.CycleObservation())
			}
			if b.contextualCancel != tc.cancelled || e.heldShares("B") != tc.cancelled {
				t.Fatalf("working entry was not reconciled on the same cycle: cancels=%d held=%d", b.contextualCancel, e.heldShares("B"))
			}
			restored := open()
			restored.RestoreState()
			if restored.adaptiveSource().scale() != .02 || restored.heldShares("B") != tc.cancelled ||
				restored.hasActiveWorkingEntries() != (tc.cancelled == 0) || b.contextualCancel != tc.cancelled {
				t.Fatal("restart disagreed with the settled closing and remaining commitments")
			}
		})
	}
}

func (b *adaptiveRestingBroker) Positions() ([]broker.Position, error) {
	if read := b.onPositions; read != nil {
		b.onPositions = nil
		read()
	}
	return b.portfolioRestingBroker.Positions()
}

func TestWorkingEntryRechecksCapitalLimitsAfterPartialFill(t *testing.T) {
	for _, tc := range []struct {
		name, reason              string
		orderLimit, positionLimit float64
		boundary, lowerEquity     float64
		legacy                    bool
	}{
		{"remaining order limit", "лимит суммы заявки", .005, .05, 980000, 970000, false},
		{"position includes the first fill", "лимит позиции", .05, .005, 1000000, 990000, false},
		{"legacy order without execution type", "лимит суммы заявки", .005, .05, 980000, 970000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &portfolioRestingBroker{account: "fixture"}
			b.balance = 1_000_000
			b.state = &broker.OrderState{Status: statusWorking}
			open := func() *Engine {
				e := recoveryEngine(t, path, b, nil)
				e.cfg.MaxShare = tc.orderLimit
				rc := e.rk.Config()
				rc.MaxPosShare, rc.MaxDailyLoss = tc.positionLimit, .1
				e.rk = risk.New(rc)
				return e
			}
			e := open()
			now := time.Now().In(risk.MSK)
			at := time.Date(now.Year(), now.Month(), now.Day(), 11, 0, 0, 0, risk.MSK)
			clock := func() time.Time { return at }
			ctx := context.Background()
			if _, err := e.updateRiskCheckpoint(1_000_000, now); err != nil {
				t.Fatal(err)
			}
			if err := e.place(ctx, Action{Ticker: "B", IsBuy: true, Shares: 50, Price: 100}, nil); err != nil {
				t.Fatal(err)
			}
			if tc.legacy {
				e.pending[0].ExecutionType = ""
			}
			addWorking(e, "exit", "C", false, 10, 110)
			e.pending[1].Protect = true
			firstFee, finalFee := .2, .4
			b.state = &broker.OrderState{Status: statusPartial, FilledShares: 1, Price: 100, Commission: &firstFee}
			b.positions = []broker.Position{{Ticker: "B", Qty: 1, AvgPrice: 100}}
			b.balance = tc.boundary - 100
			if snapshot, err := e.readCycleAccount(ctx, nil, clock, time.Time{}); err != nil || snapshot.Equity != tc.boundary ||
				b.contextualCancel != 0 || e.heldShares("B") != 1 || e.pending[0].Filled != 1 {
				t.Fatalf("the exact capital boundary did not retain the partial remainder: equity %.2f, cancels %d, %v", snapshot.Equity, b.contextualCancel, err)
			}
			b.balance = tc.lowerEquity - 100
			b.onCancel = func() {
				b.state = &broker.OrderState{Status: statusCanceled, FilledShares: 2, Price: 100, Commission: &finalFee}
				b.positions = []broker.Position{{Ticker: "B", Qty: 2, AvgPrice: 100}}
				b.balance -= 100 + finalFee - firstFee
			}
			snapshot, err := e.readCycleAccount(ctx, nil, clock, time.Time{})
			if err != nil || b.contextualCancel != 1 || math.Abs(snapshot.Equity-(tc.lowerEquity-.2)) > 1e-8 || e.RiskState().Halted {
				t.Fatalf("lower capital left the ordinary remainder working: equity %.2f, cancels %d, %v", snapshot.Equity, b.contextualCancel, err)
			}
			if !slices.ContainsFunc(e.jn.Snapshot(), func(event broker.Entry) bool {
				return event.OrderID == "resting-entry" && event.Status == statusCanceled && strings.Contains(event.Message, tc.reason)
			}) {
				t.Fatalf("cancellation journal did not distinguish %s", tc.reason)
			}
			restored := open()
			restored.RestoreState()
			if _, err := restored.readCycleAccount(ctx, nil, clock, time.Time{}); err != nil {
				t.Fatal(err)
			}
			position := restored.ledger["B"]
			if b.contextualCancel != 1 || b.buys != 1 || position == nil || position.qty != 2 || position.commission != finalFee ||
				len(restored.pending) != 1 || !restored.pending[0].Protect {
				t.Fatalf("restart changed the fills, commission or protection: position %+v, orders %+v", position, restored.pending)
			}
		})
	}
}

func TestAdaptiveWorkingEntryUsesRemainingCommitment(t *testing.T) {
	for _, tc := range []struct {
		name       string
		filled     int
		wantCancel bool
		lossOnRead bool
		trial      bool
	}{
		{name: "oversized after losses", wantCancel: true},
		{name: "second loss seen during account read", wantCancel: true, lossOnRead: true},
		{name: "one share remaining at the cap", filled: 4},
		{name: "one share exceeds combined trial cap", filled: 4, wantCancel: true, trial: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &adaptiveRestingBroker{portfolioRestingBroker: &portfolioRestingBroker{account: "fixture"}}
			b.balance = 1_000_000
			b.state = &broker.OrderState{Status: statusWorking}
			e := recoveryEngine(t, path, b, nil)
			e.cfg.MaxShare = .005
			e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
			day := time.Now().In(risk.MSK)
			at := time.Date(day.Year(), day.Month(), day.Day(), 11, 0, 0, 0, risk.MSK)
			ctx := context.Background()
			act := Action{Ticker: "B", IsBuy: true, Shares: 5, Price: 100}
			if tc.trial {
				e.cfg.AdvTrialSize = .25
				act.Trial = true
				// Start with a trial already accepted by the fixture broker.
				order, err := b.Buy(act.Ticker, act.Shares, act.Price)
				if err != nil {
					t.Fatal(err)
				}
				e.recordExecution(act, nil, statusWorking, order.ID, "", "limit")
			} else if err := e.place(ctx, act, nil); err != nil {
				t.Fatal(err)
			}
			addWorking(e, "exit", "C", false, 10, 110)
			e.pending[1].Protect = true
			fee := .20
			if tc.filled > 0 {
				b.state = &broker.OrderState{Status: statusPartial, FilledShares: tc.filled, Price: 100, Commission: &fee}
				b.positions = []broker.Position{{Ticker: "B", Qty: tc.filled, AvgPrice: 100}}
				// Keep the marked capital at the exact cap boundary in this case.
				b.balance -= float64(tc.filled) * 100
			}
			confirmed := max(tc.filled, 2)
			b.onCancel = func() {
				b.state = &broker.OrderState{Status: statusCanceled, FilledShares: confirmed, Price: 100, Commission: &fee}
				b.positions = []broker.Position{{Ticker: "B", Qty: confirmed, AvgPrice: 100}}
				b.balance -= float64(confirmed-tc.filled)*100 + fee
			}
			cycle := func(cancellationsBeforeQuote int) {
				source := portfolioRestingSource{check: func() {
					if b.contextualCancel != cancellationsBeforeQuote {
						t.Errorf("broker cancellations before quote collection: got %d, want %d", b.contextualCancel, cancellationsBeforeQuote)
					}
					if cancellationsBeforeQuote > 0 && e.heldShares("B") != confirmed {
						t.Error("partial fill not reconciled before quote collection")
					}
				}}
				e.cycleWithDecisionClock(ctx, source, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "B"}}, 5, 2, 0, 0, func() time.Time { return at })
				if observation := e.CycleObservation(); observation.State != "completed" {
					t.Fatal("cycle did not complete", observation)
				}
			}
			cycle(0)
			if b.contextualCancel != 0 || len(e.pending) != 2 {
				t.Fatal("entry did not survive at normal size", b.contextualCancel, e.pending)
			}
			e.accountAdaptiveOutcome(admittedLearningTrade("resting-loss-1", -5, day.Add(-time.Microsecond)))
			secondLoss := func() {
				e.accountAdaptiveOutcome(admittedLearningTrade("resting-loss-2", -5, day))
			}
			if tc.lossOnRead {
				b.onPositions = secondLoss
			} else {
				secondLoss()
			}
			wantCancels := 0
			if tc.wantCancel {
				wantCancels = 1
			}
			cycle(wantCancels)
			if scale := e.adaptiveSource().scale(); scale != .02 {
				t.Fatal("two confirmed losses did not reduce the entry budget", scale)
			}
			if !tc.wantCancel {
				if b.contextualCancel != 0 || e.pending[0].Filled != 4 || e.pending[0].Status != statusPartial {
					t.Fatal("an affordable partial remainder was cancelled", b.contextualCancel, e.pending)
				}
				return
			}
			if b.contextualCancel != 1 || b.buys != 1 || len(e.pending) != 1 || !e.pending[0].Protect {
				t.Fatal("oversized entry remained active or protection was lost", b.contextualCancel, b.buys, e.pending)
			}
			if state := e.RiskState(); math.Abs(state.DayPnL+fee/1_000_000) > 1e-12 {
				t.Fatal("the cycle did not use reconciled capital after cancellation", state)
			}
			if !slices.ContainsFunc(e.jn.Snapshot(), func(event broker.Entry) bool {
				return event.OrderID == "resting-entry" && event.Status == statusCanceled && strings.Contains(event.Message, "адаптивный лимит")
			}) {
				t.Fatal("cancellation reason missing from journal")
			}
			e = recoveryEngine(t, path, b, nil)
			e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
			e.RestoreState()
			cycle(1)
			p := e.ledger["B"]
			if p == nil || p.qty != confirmed || p.commission != fee || b.contextualCancel != 1 || b.buys != 1 || len(e.pending) != 1 || !e.pending[0].Protect {
				t.Fatal("restart or later cycle changed fills, fees or orders", p, b.contextualCancel, b.buys, e.pending)
			}
		})
	}
}

func TestAdaptiveWorkingEntryWaitsForAccountReconciliation(t *testing.T) {
	b := &portfolioRestingBroker{account: "fixture"}
	b.balance = 1_000_000
	b.state = &broker.OrderState{Status: statusWorking}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.cfg.MaxShare = .005
	e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
	ctx := context.Background()
	if err := e.place(ctx, Action{Ticker: "B", IsBuy: true, Shares: 5, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(risk.MSK)
	e.accountAdaptiveOutcome(admittedLearningTrade("reconcile-first-1", -5, now))
	e.accountAdaptiveOutcome(admittedLearningTrade("reconcile-first-2", -5, now))
	// The broker portfolio reports an execution that its order endpoint has
	// yet to observe. The engine cannot attribute it or use this capital.
	b.positions = []broker.Position{{Ticker: "B", Qty: 1, AvgPrice: 100}}
	b.balance -= 100
	at := time.Date(now.Year(), now.Month(), now.Day(), 11, 0, 0, 0, risk.MSK)
	source := portfolioRestingSource{check: func() { t.Error("quotes requested before account reconciliation") }}
	e.cycleWithDecisionClock(ctx, source, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "B"}}, 5, 2, 0, 0, func() time.Time { return at })
	observation := e.CycleObservation()
	if observation.State != "blocked" || observation.Stage != "account_precheck" || b.contextualCancel != 0 ||
		len(e.pending) != 1 || e.pending[0].Filled != 0 || e.pending[0].Status != statusWorking {
		t.Fatal("unconfirmed position was used to change the order", observation, b.contextualCancel, e.pending)
	}
}

func adaptiveLosses(n int) *adaptive {
	a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .5, BlockWR: .5, MinTrades: 10})
	for i := 0; i < n; i++ {
		a.account(admittedLearningTrade(fmt.Sprint(i), -10, time.Now().Add(-time.Minute)))
	}
	return a
}

func TestAdaptiveOwnerResetCommitsBeforeRelease(t *testing.T) {
	for _, unavailable := range []bool{false, true} {
		name := map[bool]string{true: "checkpoint unavailable", false: "checkpoint committed"}[unavailable]
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := validSnapshotBroker()
			e := recoveryEngine(t, path, b, nil)
			cfg := adaptiveConfig{Streak: 2, Scale: .02, BlockWR: .5, MinTrades: 2}
			a := NewAdaptive(cfg)
			at := time.Now()
			a.account(admittedLearningTrade("reset-first", -10, at))
			a.account(admittedLearningTrade("reset-second", -20, at))
			e.SetAdaptive(a)
			if !a.blocked("A") || a.scale() != .02 {
				t.Fatal("test requires two confirmed losses and a blocked ticker")
			}
			e.saveState()
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if unavailable {
				if err := os.Rename(path, path+".previous"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			}
			w := httptest.NewRecorder()
			d := &dashboard{eng: e}
			d.apiAdaptiveUnblockHandler(w, httptest.NewRequest(http.MethodPost, "/api/adaptive/unblock", strings.NewReader(`{"ticker":"A"}`)))
			wantStatus := http.StatusOK
			if unavailable {
				wantStatus = http.StatusServiceUnavailable
			}
			if w.Code != wantStatus || a.blocked("A") != unavailable || strings.Contains(w.Body.String(), path) || a.scale() != .02 {
				t.Fatalf("reset response or restriction changed outside commit: http=%d, blocked=%v, scale=%v, body=%s", w.Code, a.blocked("A"), a.scale(), w.Body.String())
			}
			raw, ref, err := a.sourceEvidence()
			if err != nil {
				t.Fatal(err)
			}
			if _, err = replayAdaptiveSourceInspect(raw, *ref, func(state *adaptive) error {
				if state.blockedLocked("A") != unavailable || state.scaleLocked() != .02 {
					return fmt.Errorf("journal replay changed an unrelated restriction")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if unavailable {
				original, err := os.ReadFile(path + ".previous")
				if err != nil || string(original) != string(before) {
					t.Fatal("failed reset changed the preceding checkpoint", err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(path+".previous", path); err != nil {
					t.Fatal(err)
				}
			}
			checkpoint, err := LoadEngineState(path)
			if err != nil || checkpoint == nil || checkpoint.Adaptive == nil {
				t.Fatal("adaptive checkpoint unavailable", err)
			}
			if _, reset := checkpoint.Adaptive.TickerResets["A"]; reset == unavailable {
				t.Fatal("reset not atomically reflected in the checkpoint", err)
			}
			restarted := recoveryEngine(t, path, b, nil)
			restored := NewAdaptive(cfg)
			restarted.SetAdaptive(restored)
			restarted.RestoreState()
			if restored.blocked("A") != unavailable || restored.status().Admission.Accepted != 2 || len(restored.stateJSON().TickerResets) != len(checkpoint.Adaptive.TickerResets) {
				t.Fatalf("restart changed the committed adaptive result: %+v", restored.status())
			}
		})
	}
}

func TestAdaptiveOwnerResetRefusesUnavailableJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, validSnapshotBroker(), nil)
	a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .02, BlockWR: .5, MinTrades: 1})
	a.account(admittedLearningTrade("reset-missing-journal", -10, time.Now()))
	e.SetAdaptive(a)
	e.saveState()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	journal := a.sourceEvents.path
	if err := os.Rename(journal, journal+".saved"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.UnblockTicker("A"); err != errAdaptiveResetUnavailable {
		t.Fatalf("missing source acknowledged a reset: %v", err)
	}
	state := a.stateJSON()
	if state.Tickers["A"].N != 1 || len(state.TickerResets) != 0 || !state.NeedsRebuild || !e.requiresReconciliation() {
		t.Fatalf("missing journal changed ticker statistics or lifted the accounting hold: %+v", state)
	}
	if after, err := os.ReadFile(path); err != nil || string(before) != string(after) {
		t.Fatal("failed source admission changed the previous checkpoint", err)
	}
}

func TestAdaptiveOwnerResetAccountsForPendingCloseOnce(t *testing.T) {
	dir := t.TempDir()
	store, err := trades.NewStore(filepath.Join(dir, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	first := admittedLearningTrade("reset-known-close", -10, now)
	if err := store.Add(first); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "engine.json")
	e := recoveryEngine(t, path, validSnapshotBroker(), store)
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02, BlockWR: .5, MinTrades: 1})
	e.SetAdaptive(a)
	e.closedOutbox = []trades.Trade{admittedLearningTrade("reset-pending-close", -10, now)}
	if _, err := e.UnblockTicker("A"); err != nil {
		t.Fatal(err)
	}
	checkpoint, err := LoadEngineState(path)
	if err != nil || checkpoint == nil || checkpoint.Adaptive == nil || len(checkpoint.ClosedOutbox) != 0 || len(checkpoint.Adaptive.History) != 2 {
		t.Fatalf("pending close was not published and checkpointed: %v", err)
	}
	if status := a.status(); status.Admission.Accepted != 2 || status.LossStreak != 2 || status.Scale != .02 || a.blocked("A") {
		t.Fatalf("reset discarded a confirmed loss or relearned the old ticker: %+v", status)
	}
}

func TestAdaptiveBoundaryCapitalUsesOwnerLimitWithoutDoubleScaling(t *testing.T) {
	// 10000 capital * 10% owner order limit * .5 adaptive = 500 RUB.
	// At ask 100.1, four shares fit; five exceed the cap. A correct already
	// reduced order must not be reduced for a second time at submission.
	for _, quantity := range []int{4, 5, 9} {
		t.Run(fmt.Sprint(quantity), func(t *testing.T) {
			b := validSnapshotBroker()
			e := recoveryEngine(t, "", b, nil)
			e.cfg.MaxShare = .1
			rc := e.rk.Config()
			rc.MaxPosShare = .2
			e.rk = risk.New(rc)
			e.SetAdaptive(adaptiveLosses(1))
			err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: quantity, Price: 100}, time.Now()), nil)
			if quantity == 4 {
				if err != nil || b.buys != 1 {
					t.Fatal("valid reduced entry rejected", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "adaptive capital cap") || b.buys != 0 {
				t.Fatal("oversized entry reached broker", err)
			}
		})
	}
}

type adaptiveLateLossBroker struct {
	*snapshotBroker
	onRead func()
}

func (b *adaptiveLateLossBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	if b.onRead != nil {
		b.onRead()
		b.onRead = nil
	}
	return b.snapshotBroker.AccountSnapshot()
}

func TestAdaptiveBoundaryRechecksLossRecordedDuringBrokerRead(t *testing.T) {
	b := &adaptiveLateLossBroker{snapshotBroker: validSnapshotBroker()}
	e := recoveryEngine(t, "", b, nil)
	e.cfg.MaxShare = .1
	rc := e.rk.Config()
	rc.MaxPosShare = .2
	e.rk = risk.New(rc)
	a := adaptiveLosses(0)
	e.SetAdaptive(a)
	b.onRead = func() { e.accountAdaptiveOutcome(admittedLearningTrade("late", -10, time.Now().Add(-time.Second))) }
	err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 9, Price: 100}, time.Now()), nil)
	if err == nil || !strings.Contains(err.Error(), "adaptive capital cap") || b.buys != 0 || a.scale() != .5 {
		t.Fatal("late loss failed to tighten submission", err)
	}
}

func TestAdaptiveBoundaryNoInventedCapitalLimit(t *testing.T) {
	b := validSnapshotBroker()
	e := recoveryEngine(t, "", b, nil)
	rc := e.rk.Config()
	rc.MaxPosShare = 0
	e.rk = risk.New(rc)
	e.SetAdaptive(adaptiveLosses(1))
	if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now()), nil); err == nil || b.buys != 0 {
		t.Fatal("missing owner sizing anchor silently became a limit", err)
	}
}

func TestAdaptiveBoundaryDeferredSubmissionRechecksBan(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	a := NewAdaptive(adaptiveConfig{BlockWR: .5, MinTrades: 1})
	e.SetAdaptive(a)
	e.propose(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100})
	a.account(admittedLearningTrade("late", -10, time.Now().Add(-time.Second)))
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, e.pending[0]); err == nil || !strings.Contains(err.Error(), "adaptive") || b.buys != 0 {
		t.Fatal("old proposal bypassed current ban", err)
	}
}

func TestAdaptiveBoundaryQuarantineDoesNotBlockReductions(t *testing.T) {
	for _, held := range []int{10, -10} {
		b := &fakeBroker{}
		e := manualReduceFixture(t, held, b)
		a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .5})
		a.restore(adaptiveStateJSON{Losses: 1})
		e.SetAdaptive(a)
		side := "long"
		if held < 0 {
			side = "short"
		}
		if err := e.ReducePosition(context.Background(), "A", 4, side); err != nil || b.buys+b.sells != 1 {
			t.Fatal("adaptive entry hold blocked risk reduction", err)
		}
	}
}

func TestAdaptiveBoundaryTrialRequiresSealedFreshEvidenceAndBoundedSize(t *testing.T) {
	for _, kind := range []string{"valid", "oversize", "no decision", "unsealed", "wrong ticker", "expired", "invalid score floor", "invalid size"} {
		t.Run(kind, func(t *testing.T) {
			b := validSnapshotBroker()
			e := recoveryEngine(t, "", b, nil)
			e.cfg.MaxShare, e.cfg.AdvTrialScore, e.cfg.AdvTrialSize = .1, .8, .25
			// Isolate trial-evidence checks with a 10% order / 20% position
			// basis: the 25% trial permits 250 RUB, so two shares fit.
			// Tighter-position combinations are covered by the capital regression.
			rc := e.rk.Config()
			rc.MaxPosShare = .2
			e.rk = risk.New(rc)
			a := NewAdaptive(adaptiveConfig{BlockWR: .5, MinTrades: 1})
			a.account(admittedLearningTrade("loss", -10, time.Now().Add(-time.Minute)))
			e.SetAdaptive(a)
			act := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Trial: true, Shares: 2, Price: 100}, time.Now())
			decision := *act.EntryDecision
			decision.Score = .9
			var err error
			act.EntryDecision, err = trades.SealEntryDecision(decision)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "oversize":
				act.Shares = 3
			case "no decision":
				act.EntryDecision = nil
			case "unsealed":
				act.EntryDecision.Score = 1
			case "wrong ticker":
				decision.Ticker = "B"
				act.EntryDecision, err = trades.SealEntryDecision(decision)
				if err != nil {
					t.Fatal(err)
				}
			case "expired":
				decision.At = time.Now().Add(-time.Hour)
				decision.Market.ObservedAt = decision.At
				decision.Market.BarBegin = decision.At.Add(-time.Second)
				act.EntryDecision, err = trades.SealEntryDecision(decision)
				if err != nil {
					t.Fatal(err)
				}
			case "invalid score floor":
				e.cfg.AdvTrialScore = math.NaN()
			case "invalid size":
				e.cfg.AdvTrialSize = math.Inf(1)
			}
			err = e.place(context.Background(), act, nil)
			if kind == "valid" {
				if err != nil || b.buys != 1 {
					t.Fatal("bounded trial rejected", err)
				}
			} else if err == nil || b.buys != 0 {
				t.Fatal("unbounded trial reached broker", kind, err)
			}
		})
	}
}

func TestAdaptiveBoundaryControllerCannotBeDetachedOrReplaced(t *testing.T) {
	for _, replacement := range []*adaptive{nil, NewAdaptive(adaptiveConfig{})} {
		path := filepath.Join(t.TempDir(), "engine.json")
		e := recoveryEngine(t, path, &fakeBroker{}, nil)
		a := adaptiveLosses(0)
		e.SetAdaptive(a)
		e.saveState()
		e.SetAdaptive(replacement)
		if e.adaptiveSource() != a || e.accountingIssues["*"] == "" {
			t.Fatal("research replacement removed required controller")
		}
		r := recoveryEngine(t, path, &fakeBroker{}, nil)
		r.RestoreState()
		if !r.adaptiveRequired || r.checkSubmissionRisk(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil, time.Now()) == nil {
			t.Fatal("restart cleared retained hold")
		}
	}
}

func TestAdaptiveBoundaryMissingRequiredAndNonfiniteConfigurationFailClosed(t *testing.T) {
	for _, cfg := range []adaptiveConfig{{Streak: 1, Scale: math.NaN()}, {Streak: 1, Scale: math.Inf(1)}, {BlockWR: math.NaN()}, {BlockWR: math.Inf(-1)}} {
		e := recoveryEngine(t, "", &fakeBroker{}, nil)
		a := NewAdaptive(cfg)
		e.SetAdaptive(a)
		if _, err := e.adaptiveEntryControl(Action{Ticker: "A", IsBuy: true}); err == nil || a.scale() != 0 || !a.status().NeedsRebuild {
			t.Fatal("invalid configuration relaxed protection", cfg)
		}
	}
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.adaptiveRequired = true
	if _, err := e.adaptiveEntryControl(Action{Ticker: "A", IsBuy: true}); err == nil {
		t.Fatal("missing required controller accepted")
	}
}

func TestAdaptiveBoundaryTrialIsPersistedAndChangesProposalRevision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	act := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
	e.propose(act)
	before := e.PendingOrders()[0].Revision
	act.Trial = true
	e.propose(act)
	p := e.PendingOrders()[0]
	if !p.Trial || p.Revision == before {
		t.Fatal("trial intent missing from displayed proposal identity")
	}
	e.saveState()
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if ps := r.PendingOrders(); len(ps) != 1 || !ps[0].Trial || ps[0].Revision != p.Revision {
		t.Fatal("restart changed trial intent")
	}
}
