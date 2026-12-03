package tune

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTuneLearningRejectsUnattributedNumericReport(t *testing.T) {
	p, err := NewLiveProvider(t.TempDir(), ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Report(time.Now(), 1000, 2)
	if len(p.ledger) != 0 {
		t.Fatal("unattributed profit entered performance history")
	}
}

func TestTuneLearningLegacyLedgerCannotAuthorizeApply(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tune", "trade_ledger.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	legacy := []byte(`{"days":[{"day":"2026-09-01","pnl":1000,"r":2}]}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if len(p.ledger) != 0 || p.mode == ModeApply {
		t.Fatal("unverified legacy aggregates resumed apply")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(legacy) {
		t.Fatal("legacy evidence overwritten during startup")
	}
}

func TestTuneLearningConfirmedTradeDeduplicatesAndSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().Add(-time.Minute)
	tr := sustainTradeFixture(day, 99, 1)
	if err := p.ReportTrade(tr, time.Now()); err != nil {
		t.Fatal(err)
	}
	p.Close()
	r, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.ReportTrade(tr, time.Now()); err != nil {
		t.Fatal(err)
	}
	m, _ := r.Rolling()
	if m.N != 1 || m.PnL != 99 {
		t.Fatalf("restart doubled the result: %+v", m)
	}
	tr.PnL = 100
	tr.PnLPct = .1
	if err := r.ReportTrade(tr, time.Now()); err == nil || !r.tbl.Sustain.Degraded {
		t.Fatal("conflicting identity did not require review")
	}
}

func TestTuneLearningRejectsNonfiniteAndUnknownCostsAcrossRestart(t *testing.T) {
	for _, kind := range []string{"nonfinite", "fees", "future"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			p, err := NewLiveProvider(dir, ModeApply, false)
			if err != nil {
				t.Fatal(err)
			}
			tr := sustainTradeFixture(time.Now().Add(-time.Minute), 99, 1)
			switch kind {
			case "nonfinite":
				tr.PnL = math.NaN()
			case "fees":
				tr.CommissionSource = "estimated"
			case "future":
				tr.ExitTime = time.Now().Add(time.Hour).Format(time.RFC3339Nano)
			}
			if err := p.ReportTrade(tr, time.Now()); err == nil || len(p.ledger) != 0 || p.mode == ModeApply {
				t.Fatal("invalid outcome affected automatic tuning")
			}
			p.Close()
			data, err := os.ReadFile(filepath.Join(dir, "tune", "trade_ledger.json.rejections.jsonl"))
			if err != nil || !strings.Contains(string(data), tr.ID) {
				t.Fatal("rejected observation not preserved")
			}
			if kind == "nonfinite" && !strings.Contains(string(data), `"pnl":"NaN"`) {
				t.Fatal("NaN evidence lost")
			}
			r, err := NewLiveProvider(dir, ModeApply, false)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if r.mode == ModeApply {
				t.Fatal("restart cleared learning review hold")
			}
		})
	}
}

func TestTuneLearningCorruptLedgerCannotBecomeEmptySuccess(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tune", "trade_ledger.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"days":[`), 0600); err != nil {
		t.Fatal(err)
	}
	if p, err := NewLiveProvider(dir, ModeApply, false); err == nil {
		p.Close()
		t.Fatal("corrupt financial history became an empty successful load")
	}
}

func TestTuneLearningPersistenceFailureCannotCountOutcome(t *testing.T) {
	p, err := NewLiveProvider(t.TempDir(), ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := os.Mkdir(p.ledgerPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := p.ReportTrade(sustainTradeFixture(time.Now().Add(-time.Minute), 99, 1), time.Now()); err == nil || len(p.ledger) != 0 || p.mode == ModeApply {
		t.Fatal("uncommitted result counted as successful learning")
	}
}
