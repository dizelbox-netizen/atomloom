package tune

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
	"tradertip/internal/trades"
)

func TestOutcomePolicyTuningRejectsLegacyFinancialLabels(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	tr := sustainTradeFixture(time.Now().Add(-time.Minute), 99, 1)
	tr.CashFlow, tr.PnLPctBasis = nil, ""
	if err := p.ReportTrade(tr, time.Now()); err == nil || len(p.ledger) != 0 || p.Mode() == ModeApply {
		t.Fatal("legacy label changed automatic tuning without a complete financial source")
	}
}

func TestOutcomePolicyLegacyLedgerRetainsSourceAndRestrictions(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	p.tbl.Global = &CellState{MinScoreSteps: 2, Forbidden: true}
	p.Close()
	tr := sustainTradeFixture(time.Now().Add(-time.Minute), -11, -1)
	tr.CashFlow, tr.PnLPctBasis = nil, ""
	exit, _ := time.Parse(time.RFC3339Nano, tr.ExitTime)
	legacy := ledgerFile{Version: 1, Days: []ledgerRecJSON{{Day: exit.In(moscow).Format("2006-01-02"), PnL: -11, R: -1, Outcome: &tr}}}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "tune", "trade_ledger.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.Mode() == ModeApply || r.EntryBlockReason() == "" || len(r.ledger) != 0 || r.unverifiedLedger != string(raw) || r.tbl.Global == nil || r.tbl.Global.MinScoreSteps != 2 || !r.tbl.Global.Forbidden {
		t.Fatal("legacy evidence was upgraded or protection was removed")
	}
	retained, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, retained) {
		t.Fatal("original legacy loss was overwritten", err)
	}
}

func TestOutcomePolicyBootstrapExcludesUnprovenFinancialLabels(t *testing.T) {
	var history []trades.Trade
	for i := 0; i < 30; i++ {
		tr := historicalFixture(1, 12, i, -100, 1)
		tr.CashFlow, tr.PnLPctBasis = nil, ""
		history = append(history, tr)
	}
	table := BuildTable(history, DefaultBootstrap)
	if len(table.Cells) != 0 || len(table.Axes) != 0 || table.Evidence.FinancialAdmission == nil || table.Evidence.FinancialAdmission.Excluded["unverified_lifecycle_cash"] != 30 {
		t.Fatal("bootstrap bypassed financial admission")
	}
}
