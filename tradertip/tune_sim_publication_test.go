package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"tradertip/internal/backtest"
	"tradertip/internal/execution"
	"tradertip/internal/simarchive"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

// Persistence-only fixtures: these values do not claim valid financial
// receipts or an edge. SAC1 tests own the numerical accounting boundary.
func publicationFixture(month string, pnl float64) trades.Trade {
	at := month + "-12T10:00:00+03:00"
	return trades.Trade{ID: "synthetic-" + month, Ticker: "A", EntryTime: at, ExitTime: at,
		Qty: 1, EntryPrice: 100, ExitPrice: 100 + pnl, PnL: pnl, ContextSource: "sim"}
}

func publicationSummary(n int, pnl float64) simHistory {
	return simHistory{Status: "TESTED_NOT_VALIDATED_OOS", BuiltAt: "2026-11-14T10:00:00+03:00", InitialCapital: 10000, Trades: n, PnL: pnl}
}

func TestSimulationPublicationFailureCannotReplaceSummary(t *testing.T) {
	root := t.TempDir()
	prior := []trades.Trade{publicationFixture("2026-01", 2), publicationFixture("2026-02", 3)}
	if err := publishTuneSimulationArtifacts(root, prior, publicationSummary(2, 5)); err != nil {
		t.Fatal(err)
	}
	// Make the old final step fail, after its summary/monthly writes. A new
	// generation publisher may ignore the obsolete path and commit fully.
	blocked := filepath.Join(root, "tune", "tune-config-sim.json")
	if err := os.Remove(blocked); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	next := []trades.Trade{publicationFixture("2026-02", -7)}
	err := publishTuneSimulationArtifacts(root, next, publicationSummary(1, -7))
	got := loadSimHistory(root)
	if err != nil {
		if got == nil || got.Trades != 2 || got.PnL != 5 {
			t.Fatalf("publication failed after replacing prior summary: error=%v summary=%+v", err, got)
		}
	} else if got == nil || got.Trades != 1 || got.PnL != -7 {
		t.Fatalf("successful complete publication unavailable: %+v", got)
	}
}

func TestSimulationPublicationDoesNotRetainStaleMonths(t *testing.T) {
	root := t.TempDir()
	prior := []trades.Trade{publicationFixture("2026-01", 2), publicationFixture("2026-02", 3)}
	if err := publishTuneSimulationArtifacts(root, prior, publicationSummary(2, 5)); err != nil {
		t.Fatal(err)
	}
	next := []trades.Trade{publicationFixture("2026-02", -7)}
	if err := publishTuneSimulationArtifacts(root, next, publicationSummary(1, -7)); err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		snapshot, err := readTuneSimulationArtifacts(root)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for name, raw := range snapshot {
			if filepath.Dir(name) != "trades" {
				continue
			}
			var records []trades.Trade
			if err := json.Unmarshal(raw, &records); err != nil {
				t.Fatal(err)
			}
			count += len(records)
		}
		if count != want {
			t.Errorf("selected snapshot contains stale monthly records: got=%d want=%d", count, want)
		}
	}
	check(1)
	if err := publishTuneSimulationArtifacts(root, nil, publicationSummary(0, 0)); err != nil {
		t.Fatal(err)
	}
	check(0)
}

// Production readers use the same complete snapshot; this test adapter exposes
// monthly members for the unchanged stale-history assertions above.
func readTuneSimulationArtifacts(root string) (map[string]json.RawMessage, error) {
	snapshot, err := simarchive.Read(root)
	if err != nil || snapshot == nil {
		return nil, err
	}
	return snapshot.Files, nil
}

func TestSimulationPublicationActualDashboardAndProposalConsumers(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	testBasketResearchSession(t, raw)
	p.Cost = execution.CostModel{CommissionPct: .001}
	r := runBasketExperiment(basketRequestControl{}, stocks, p)
	if r == nil || r.Full.InputError != "" || r.Attempt == nil || !r.Attempt.Recorded || r.Attempt.State != "TESTED" {
		t.Fatalf("registered control unavailable: %+v", r)
	}
	all, h, _ := simAccountingBuild(t, r, stocks, p.Initial)
	if len(all) != 1 || h.PnL >= 0 {
		t.Fatal("registered nonzero cost control missing", all)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "tune")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	oldSummary := []byte(`{"trades":99,"pnl":99999}`)
	oldTable := []byte(`{"status":"applied","trades":99,"axes":{"час 10":{"forbidden":true}}}`)
	for name, raw := range map[string][]byte{"sim-history.json": oldSummary, "tune-config-sim.json": oldTable} {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if legacy := loadSimHistory(root); legacy == nil || legacy.PublicationState != "legacy_unattested" || legacy.Trades != 99 {
		t.Fatal("legacy input lost its label", legacy)
	}
	if err := publishTuneSimulationArtifacts(root, all, h); err != nil {
		t.Fatal(err)
	}
	snapshot, err := simarchive.Read(root)
	if err != nil || snapshot == nil {
		t.Fatal(err)
	}
	var proposal struct {
		SimulationSource struct {
			Attempt *backtest.BasketAttempt `json:"attempt"`
		} `json:"simulationSource"`
	}
	if err := json.Unmarshal(snapshot.Files["bootstrap.json"], &proposal); err != nil || proposal.SimulationSource.Attempt == nil || *proposal.SimulationSource.Attempt != *h.Attempt {
		t.Fatal("bootstrap belongs to another/unrecorded attempt", err)
	}
	if err := publishTuneSimulationArtifacts(root, all, h); err != nil {
		t.Fatal(err)
	}
	repeated, err := simarchive.Read(root)
	if err != nil || repeated.Reference != snapshot.Reference {
		t.Fatal("identical publication generated a different identity", err)
	}
	d := newDashboard(nil, nil, nil, nil, nil, nil, nil, "test", 5, 60, 30, 20, 5, .01, false, true, 0, 0, "127.0.0.1:0")
	d.SetTune(nil, root, tune.Bases{})
	readAPI := func() *simHistory {
		t.Helper()
		rr := httptest.NewRecorder()
		d.apiTuneStateHandler(rr, httptest.NewRequest("GET", "/api/tune/state", nil))
		var response tuneStateResp
		if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &response) != nil {
			t.Fatalf("actual dashboard state failed: %d %s", rr.Code, rr.Body.String())
		}
		return response.Sim
	}
	if got := readAPI(); got == nil || got.PublicationID != snapshot.Reference.SHA256 || got.Trades != 1 || !simClose(got.PnL, h.PnL) || got.Attempt == nil || got.Attempt.TerminalHash != h.Attempt.TerminalHash {
		t.Fatalf("dashboard mixed/ignored selected report: %+v", got)
	}
	provider, err := tune.NewLiveProvider(root, tune.ModeObserve, true)
	if err != nil {
		t.Fatal(err)
	}
	if table := provider.SnapshotTable(); len(table.Cells) != 0 || len(table.Axes) != 0 || table.Global != nil {
		t.Fatal("historical proposal changed execution policy")
	}
	provider.Close()
	journal, err := os.ReadFile(filepath.Join(dir, "param_journal.jsonl"))
	if err != nil || !strings.Contains(string(journal), snapshot.Reference.SHA256) || !strings.Contains(string(journal), "review_required") {
		t.Fatal("proposal review not bound to selected bundle", err, string(journal))
	}
	for name, expected := range map[string][]byte{"sim-history.json": oldSummary, "tune-config-sim.json": oldTable} {
		actual, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(actual, expected) {
			t.Fatal("legacy evidence overwritten", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, simarchive.Directory, "selected.json"), []byte(`{`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := readAPI(); got == nil || got.Status != "UNAVAILABLE" || got.Error == "" || got.Trades != 0 {
		t.Fatalf("corrupt selection fell back to old profit: %+v", got)
	}
	provider, err = tune.NewLiveProvider(root, tune.ModeObserve, true)
	if err != nil {
		t.Fatal("optional diagnostic corruption broke deterministic provider", err)
	}
	provider.Close()
	journal, err = os.ReadFile(filepath.Join(dir, "param_journal.jsonl"))
	if err != nil || !strings.Contains(string(journal), "simulation selection unavailable") {
		t.Fatal("corrupt selected proposal was silently replaced", err)
	}
}
