package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
)

type pilotQuotaBroker struct {
	fakeBroker
	requests []broker.OrderRequest
	refuse   bool
}

func (b *pilotQuotaBroker) SubmitOrder(r broker.OrderRequest) (*broker.Order, error) {
	b.requests = append(b.requests, r)
	if b.refuse {
		return nil, errors.New("explicit test rejection")
	}
	fee := 0.0
	return &broker.Order{ID: r.RequestID, Ticker: r.Ticker, IsBuy: r.IsBuy, Shares: r.Shares, Price: r.Limit,
		Status: statusCanceled, Commission: &fee}, nil
}

func TestPilotAdmissionOnlyOneConcurrentConfirmation(t *testing.T) {
	b := &pilotQuotaBroker{}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, b, nil)
	e.cfg.TrendPilotMaxDay = 1
	for _, a := range []Action{
		{Ticker: "A", IsBuy: true, Price: 100, Shares: 1, TrendPilot: true},
		{Ticker: "B", IsBuy: true, Price: 100, Shares: 1, TrendPilotNano: true},
	} {
		if err := e.proposeContext(context.Background(), a); err != nil {
			t.Fatal(err)
		}
	}
	e.saveState()
	r := recoveryEngine(t, path, b, nil)
	r.cfg.TrendPilotMaxDay = 1
	r.RestoreState()
	proposals := r.PendingOrders()
	if len(proposals) != 2 {
		t.Fatalf("expected two restored proposals, got %d", len(proposals))
	}
	var workers sync.WaitGroup
	results := make(chan error, len(proposals))
	for _, p := range proposals {
		workers.Add(1)
		go func(p *PendingOrder) {
			defer workers.Done()
			results <- r.Confirm(context.Background(), p.ID, p.Revision)
		}(p)
	}
	workers.Wait()
	close(results)
	refused := 0
	for err := range results {
		if err != nil {
			refused++
			if !strings.Contains(err.Error(), "trend_pilot_quota") {
				t.Error(err)
			}
		}
	}
	if refused != 1 || len(b.requests) != 1 || r.entryCountSnapshot() != 1 {
		t.Errorf("shared quota allowed %d dispatches, %d refusals, %d recorded entries",
			len(b.requests), refused, r.entryCountSnapshot())
	}
}

func TestPilotAdmissionProposalRevisionCoversPilotChange(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &pilotQuotaBroker{}, nil)
	a := Action{Ticker: "A", IsBuy: true, Price: 100, Shares: 1, TrendPilot: true}
	if err := e.proposeContext(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	p := e.PendingOrders()[0]
	a.TrendPilot, a.TrendPilotNano = false, true
	if err := e.proposeContext(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	updated := e.PendingOrders()[0]
	if updated.ID != p.ID || updated.Revision == p.Revision {
		t.Fatal("changing the pilot did not invalidate the shown revision")
	}
	if err := e.Confirm(context.Background(), p.ID, p.Revision); err == nil {
		t.Fatal("accepted a stale proposal revision")
	}
}

func TestPilotAdmissionCancellationCountsAfterRestart(t *testing.T) {
	for _, mode := range []string{"side", "cell", "ai", "short", "contrarian"} {
		t.Run(mode, func(t *testing.T) {
			b := &pilotQuotaBroker{}
			path := filepath.Join(t.TempDir(), "engine.json")
			cfg := func(e *Engine) {
				e.cfg.SidePilotMaxDay, e.cfg.CellPilotQuota, e.cfg.AIPilotConfirmMaxDay, e.cfg.ShortPilotMaxDay = 1, 1, 1, 1
				e.cfg.Short, e.short = mode == "short", mode == "short"
			}
			e := recoveryEngine(t, path, b, nil)
			cfg(e)
			a := Action{Ticker: "A", IsBuy: mode != "short", Short: mode == "short", Price: 100, Shares: 1,
				SidePilot: mode == "side", CellPilot: mode == "cell", AIConfirm: mode == "ai",
				ShortPilot: mode == "short", Contrarian: mode == "contrarian"}
			if err := e.placeAutomatic(context.Background(), a); err != nil {
				t.Fatal("first pilot", err)
			}
			r := recoveryEngine(t, path, b, nil)
			cfg(r)
			r.RestoreState()
			if mode != "contrarian" {
				a.Ticker = "B"
			}
			if err := r.place(context.Background(), a, nil); err == nil || !strings.Contains(err.Error(), "_quota") || len(b.requests) != 1 {
				t.Errorf("canceled order did not count after restart: err=%v, dispatches=%d", err, len(b.requests))
			}
			a = Action{Ticker: "OTHER", IsBuy: true, Price: 100, Shares: 1}
			if err := r.place(context.Background(), a, nil); err != nil {
				t.Fatalf("pilot quota blocked an ordinary entry: %v", err)
			}
		})
	}
}

func TestPilotAdmissionLegacyEntryNeedsNewProposalButExitWorks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	now := time.Now()
	state := engineStateJSON{
		EntryQuota: &entryQuotaState{Version: 1, Day: now.In(risk.MSK).Format(time.DateOnly)},
		Ledger:     map[string]ledgerPosJSON{"EXIT": {Qty: 4, Opened: 4, Avg: 100}},
		Pending: []pendingOrderJSON{
			{ID: "ord1", Ticker: "ENTRY", IsBuy: true, Shares: 1, Price: 100, Created: now, Updated: now, Status: statusProposed},
			{ID: "ord2", Ticker: "EXIT", Shares: 1, Price: 100, Created: now, Updated: now, Status: statusProposed},
		},
	}
	if err := SaveEngineState(path, state); err != nil {
		t.Fatal(err)
	}
	b := &pilotQuotaBroker{}
	e := recoveryEngine(t, path, b, nil)
	e.RestoreState()
	if err := e.Confirm(context.Background(), "ord1"); err == nil || !strings.Contains(err.Error(), "требуется новое решение") {
		t.Errorf("legacy entry could still be confirmed: %v", err)
	}
	if row := e.pending[1]; row.legacyPilotEntry {
		t.Fatal("legacy exit confused with an unknown pilot entry")
	}
	if err := e.place(context.Background(), Action{Ticker: "EXIT", Shares: 1, Price: 100}, nil); err != nil {
		t.Fatalf("fresh reduction was rejected: %v", err)
	}
	if err := e.proposeContext(context.Background(), Action{Ticker: "ENTRY", IsBuy: true, Shares: 1, Price: 100}); err != nil {
		t.Fatal(err)
	}
	var ready *PendingOrder
	for _, proposal := range e.PendingOrders() {
		if proposal.ID == "ord1" {
			ready = proposal
		}
	}
	if ready == nil || ready.Revision == "" {
		t.Fatal("new ordinary entry not actionable")
	}
	if err := e.Confirm(context.Background(), ready.ID, ready.Revision); err != nil || len(b.requests) != 2 {
		t.Fatalf("new classification did not reach the test broker: %v", err)
	}
}

func TestPilotAdmissionRejectionDoesNotSpendButCombinedFlagsDo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &pilotQuotaBroker{refuse: true}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.CellPilotQuota, e.cfg.TrendPilotMaxDay, e.cfg.SidePilotMaxDay = 1, 1, 1
	a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100, CellPilot: true, TrendPilot: true, TrendPilotNano: true, SidePilot: true}
	if err := e.place(context.Background(), a, nil); err == nil || e.entryCountSnapshot() != 0 {
		t.Fatalf("rejected request spent confirmed entry quota: %v", err)
	}
	b.refuse = false
	if err := e.place(context.Background(), a, nil); err != nil || len(b.requests) != 2 {
		t.Fatalf("rejection spent a pilot slot: %v, dispatches=%d", err, len(b.requests))
	}
	st, err := LoadEngineState(path)
	if err != nil || st == nil {
		t.Fatal("cannot load pilot checkpoint", err)
	}
	uses := st.PilotQuota.Counts
	for _, code := range []string{"cell_pilot_quota", "trend_pilot_quota", "side_pilot_quota"} {
		if uses[code] != 1 {
			t.Errorf("%s charged %d times", code, uses[code])
		}
	}
	history, err := readSubmissionHistory(path + ".submissions.jsonl")
	if err != nil || len(history) != 2 || history[1].Intent.PilotFlags == 0 || history[1].Intent.PilotFlags != history[0].Intent.PilotFlags ||
		history[0].Completion == nil || history[0].Completion.BrokerOrderID != "" ||
		history[1].Completion == nil || history[1].Completion.BrokerOrderID == "" {
		t.Fatalf("cannot distinguish receipt from rejection in journal: %v", err)
	}
}

func TestPilotAdmissionLegacySameDayHoldsOnlyPilot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	day := time.Now().In(risk.MSK).Format(time.DateOnly)
	if err := SaveEngineState(path, engineStateJSON{EntryQuota: &entryQuotaState{Version: 1, Day: day}}); err != nil {
		t.Fatal(err)
	}
	b := &pilotQuotaBroker{}
	r := recoveryEngine(t, path, b, nil)
	r.cfg.TrendPilotMaxDay = 1
	r.RestoreState()
	pilot := Action{Ticker: "A", IsBuy: true, Price: 100, Shares: 1, TrendPilot: true}
	if err := r.place(context.Background(), pilot, nil); err == nil || !strings.Contains(err.Error(), "pilot_quota_history_unknown") || len(b.requests) != 0 {
		t.Errorf("unknown old pilot history counted as free slots: %v", err)
	}
	pilot.TrendPilot = false
	if err := r.place(context.Background(), pilot, nil); err != nil || len(b.requests) != 1 {
		t.Fatalf("legacy checkpoint blocked ordinary entries: %v", err)
	}
}

func TestPilotAdmissionCheckpointRejectsSameDayReductionAndRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	st := engineStateJSON{PilotQuota: &pilotQuotaState{
		Day: "2026-11-18", Unknown: true, Counts: map[string]int{"trend_pilot_quota": 2},
		Contrarian: map[string]bool{"A": true},
	}}
	if err := SaveEngineState(path, st); err != nil {
		t.Fatal(err)
	}
	for _, replacement := range []*pilotQuotaState{
		nil,
		{Day: "2026-11-17"},
		{Day: "2026-11-18", Counts: st.PilotQuota.Counts, Contrarian: st.PilotQuota.Contrarian},
		{Day: "2026-11-18", Unknown: true, Counts: map[string]int{"trend_pilot_quota": 1}, Contrarian: st.PilotQuota.Contrarian},
		{Day: "2026-11-18", Unknown: true, Counts: st.PilotQuota.Counts},
		{Day: "2026-11-19", Counts: map[string]int{"wrong_name": 2}},
	} {
		if err := SaveEngineState(path, engineStateJSON{PilotQuota: replacement}); err == nil {
			t.Errorf("accepted an unsafe quota replacement: %+v", replacement)
		}
	}
	if err := SaveEngineState(path, engineStateJSON{PilotQuota: &pilotQuotaState{Day: "2026-11-19"}}); err != nil {
		t.Fatal("genuine day rollover rejected", err)
	}
	if _, err := decodeEngineCheckpoint([]byte(`{"pilotQuota":null}`)); err == nil {
		t.Error("explicitly unknown quota was accepted")
	}
}
