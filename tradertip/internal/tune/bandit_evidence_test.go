package tune

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func banditSourceTrade(id string, c EntryCtx, pnl float64, exit time.Time) trades.Trade {
	entry := time.Date(exit.In(moscow).Year(), exit.In(moscow).Month(), exit.In(moscow).Day(), c.Hour, 0, 0, 0, moscow)
	if !entry.Before(exit) {
		entry = entry.AddDate(0, 0, -1)
	}
	return syntheticTuneDecision(trades.Trade{ID: id, Ticker: c.Ticker, Qty: 1000, EntryPrice: 100, ExitPrice: 100 + (pnl+1)/1000,
		EntryTime: entry.Format(time.RFC3339Nano), ExitTime: exit.Format(time.RFC3339Nano), PnL: pnl, PnLPct: pnl / 1000,
		Commission: 1, CommissionSource: "broker", Win: pnl > 0, ContextSource: "snapshot", Regime: c.Regime,
		EntryTurnover: c.Turnover, Vol: c.Vol, Score: c.Score, EntryRvol: c.RVOL})
}

func banditSourceContext() EntryCtx {
	return EntryCtx{Hour: 12, Ticker: "SBER", Regime: "боковик", Turnover: 500000, Vol: 1.2, RVOL: 1.1, Score: .8}
}

func banditSourceOutcome(tr trades.Trade) Outcome {
	return Outcome{TradeID: tr.ID, PnL: tr.PnL, Win: tr.Win, Notional: tr.EntryPrice * float64(tr.Qty)}
}

// Legacy mechanics tests use the actual financial admission path, with a
// distinct identity and a complete source snapshot for every observation.
func observeSourceFixture(t *testing.T, p *LiveProvider, c EntryCtx, pnl float64, at time.Time) {
	t.Helper()
	if c.Ticker == "" {
		c.Ticker = "SBER"
	}
	if c.Regime == "" {
		c.Regime = "боковик"
	}
	if c.Vol <= 0 {
		c.Vol = 1
	}
	if c.RVOL <= 0 {
		c.RVOL = 1.2
	}
	if c.Turnover <= 0 {
		c.Turnover = 500000
	}
	tr := banditSourceTrade(fmt.Sprintf("bandit-test-%d", sustainFixtureID.Add(1)), c, pnl, at)
	if err := p.ReportTrade(tr, at); err != nil {
		t.Fatal(err)
	}
	p.Observe(c, banditSourceOutcome(tr), at)
	if p.tbl.BanditEvidence == nil || p.tbl.BanditEvidence.Eligible == 0 {
		t.Fatal("fixture did not enter source-derived statistics")
	}
}

func TestBanditEvidenceRejectsNumericOutcomeWithoutFinancialSource(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	p.Observe(banditSourceContext(), Outcome{TradeID: "fabricated", PnL: 100000, Win: true, Notional: 100000}, base)
	if p.globalN != 0 || len(p.tbl.Cells) != 0 || p.EntryBlockReason() == "" {
		t.Fatal("unattributed numeric profit entered bandit statistics")
	}
}

func TestBanditEvidenceFinancialReportFeedsContextDirectly(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	c := banditSourceContext()
	tr := banditSourceTrade("source", c, 99, base)
	if err := p.ReportTrade(tr, base); err != nil {
		t.Fatal(err)
	}
	if p.globalN != 1 || p.globalWins != 1 || p.tbl.Cells[ctxKeys(c)[0]] == nil || p.tbl.Cells[ctxKeys(c)[0]].N != 1 {
		t.Fatal("committed financial outcome is missing from context statistics")
	}
}

func TestBanditEvidenceRepeatedObservationIsIdempotent(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	c := banditSourceContext()
	tr := banditSourceTrade("source", c, 99, base)
	if err := p.ReportTrade(tr, base); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		p.Observe(c, banditSourceOutcome(tr), base)
	}
	if p.globalN != 1 || p.tbl.Cells[ctxKeys(c)[0]].N != 1 {
		t.Fatal("one financial identity counted more than once")
	}
}

func TestBanditEvidenceChangedContextOrAmountRequiresReview(t *testing.T) {
	for _, kind := range []string{"context", "amount", "notional"} {
		t.Run(kind, func(t *testing.T) {
			p := newTestProvider(t, ModeOff)
			c := banditSourceContext()
			tr := banditSourceTrade("source", c, 99, base)
			if err := p.ReportTrade(tr, base); err != nil {
				t.Fatal(err)
			}
			o := banditSourceOutcome(tr)
			switch kind {
			case "context":
				c.Hour++
			case "amount":
				o.PnL++
			case "notional":
				o.Notional++
			}
			p.Observe(c, o, base)
			if p.EntryBlockReason() == "" || p.globalN != 1 {
				t.Fatal("changed numeric context/amount was accepted")
			}
		})
	}
}

func TestBanditEvidenceRestartRestoresBenchmark(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	c := banditSourceContext()
	tr := banditSourceTrade("source", c, 99, base)
	if err := p.ReportTrade(tr, base); err != nil {
		t.Fatal(err)
	}
	p.Observe(c, banditSourceOutcome(tr), base)
	p.Close()
	r, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.globalN != 1 || r.globalWins != 1 || r.tbl.Cells[ctxKeys(c)[0]].N != 1 {
		t.Fatal("restart lost the global benchmark or disagreed with cell counts")
	}
}

func TestBanditEvidenceSavedAggregatesCannotReplaceSource(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	c := banditSourceContext()
	tr := banditSourceTrade("source", c, 99, base)
	if err := p.ReportTrade(tr, base); err != nil {
		t.Fatal(err)
	}
	p.Observe(c, banditSourceOutcome(tr), base)
	p.tbl.Cells[ctxKeys(c)[0]].MinScoreSteps = 2
	p.tbl.Cells[ctxKeys(c)[0]].N = 9000
	p.tbl.Cells[ctxKeys(c)[0]].PnL = 1e9
	p.Close()
	r, err := NewLiveProvider(dir, ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	st := r.tbl.Cells[ctxKeys(c)[0]]
	if st.N != 1 || st.PnL != 99 || st.MinScoreSteps != 2 || r.tbl.Version != 0 {
		t.Fatal("saved aggregates replaced financial source or changed restrictions")
	}
}

func TestBanditEvidenceUsesRecordedFeeInsteadOfInventedRoundTrip(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	c := banditSourceContext()
	tr := banditSourceTrade("source", c, 99, base)
	if err := p.ReportTrade(tr, base); err != nil {
		t.Fatal(err)
	}
	p.Observe(c, banditSourceOutcome(tr), base)
	if got := p.tbl.Cells[ctxKeys(c)[0]].GrossSum; math.Abs(got-100) > 1e-12 {
		t.Fatalf("expected net 99 + recorded fee 1 = 100, got %g", got)
	}
}

func TestBanditEvidenceFinancialOutcomeWithoutSnapshotCannotTrainContext(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	c := banditSourceContext()
	tr := banditSourceTrade("source", c, 99, base)
	tr.ContextSource = "raw-replay"
	tr.EntryDecision = nil // Reconstructed context has no original decision.
	if err := p.ReportTrade(tr, base); err != nil {
		t.Fatal(err)
	}
	p.Observe(c, banditSourceOutcome(tr), base)
	if p.globalN != 0 || len(p.tbl.Cells) != 0 || p.EntryBlockReason() == "" {
		t.Fatal("post-hoc context entered online bandit learning")
	}
}

func TestBanditEvidenceFutureCompatibilityAssertionCannotUseOutcome(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	c := banditSourceContext()
	tr := banditSourceTrade("source", c, 99, base)
	if err := p.ReportTrade(tr, base); err != nil {
		t.Fatal(err)
	}
	p.Observe(c, banditSourceOutcome(tr), base.Add(-time.Minute))
	if p.EntryBlockReason() == "" || p.globalN != 1 {
		t.Fatal("an outcome was made available before its exit")
	}
}

func TestBanditEvidenceChronologicalRebuildMatchesHandTotals(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	c := banditSourceContext()
	pnls := []float64{-11, -21, 0, 31}
	for _, i := range []int{3, 1, 0, 2} {
		tr := banditSourceTrade(fmt.Sprint(i), c, pnls[i], base.Add(time.Duration(i-4)*time.Hour))
		if err := p.ReportTrade(tr, base); err != nil {
			t.Fatal(err)
		}
	}
	e, st := p.tbl.BanditEvidence, p.tbl.Cells[ctxKeys(c)[0]]
	// Four distinct outcomes: net -1, fees 4, before fee 3; squares 100+400+1+1024.
	if e.Eligible != 4 || e.NetPnL != -1 || e.RecordedCommission != 4 || e.BeforeCommissionPnL != 3 ||
		st.N != 4 || st.Wins != 1 || st.GrossSum != 3 || st.GrossSq != 1525 || st.NoSignal ||
		len(st.RecentLosses) != 2 || st.RecentLosses[0] != "0" || st.RecentLosses[1] != "1" {
		t.Fatalf("manual totals or chronological loss history differ: %+v %+v", e, st)
	}
}

func TestBanditEvidenceIncompleteAndShortContextsRemainFinancialOnly(t *testing.T) {
	for _, kind := range []string{"rvol", "vol", "regime", "short"} {
		t.Run(kind, func(t *testing.T) {
			p := newTestProvider(t, ModeOff)
			tr := banditSourceTrade("source", banditSourceContext(), 99, base)
			switch kind {
			case "rvol":
				tr.EntryRvol = 0
			case "vol":
				tr.Vol = 0
			case "regime":
				tr.Regime = ""
			case "short":
				tr.IsShort = true
				tr.ExitPrice = tr.EntryPrice - (tr.PnL+tr.Commission)/float64(tr.Qty)
			}
			tr = syntheticTuneDecision(tr)
			if err := p.ReportTrade(tr, base); err != nil {
				t.Fatal(err)
			}
			m, _ := p.Rolling()
			if m.N != 1 || m.PnL != 99 || p.globalN != 0 || len(p.tbl.Cells) != 0 || len(p.tbl.BanditEvidence.Excluded) != 1 {
				t.Fatal("excluded entry context either trained or erased a financial fact")
			}
		})
	}
}

func TestBanditEvidenceLegacyArchiveFailureCannotBecomeSuccessfulDefaults(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	p.tbl.Axes["legacy"] = &CellState{Forbidden: true, N: 100, Wins: 90, PnL: 10000}
	p.Close()
	path := filepath.Join(dir, "tune", "tune-live.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tune", "bandit-legacy"), []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := NewLiveProvider(dir, ModeObserve, false)
	if r != nil {
		r.Close()
	}
	if err == nil {
		t.Fatal("archive failure ignored")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatal("failed migration changed policy evidence")
	}
}

func TestBanditEvidenceLegacyCacheArchivedAndRestrictionsRetained(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	p.tbl.Version = 9
	p.tbl.Axes["legacy"] = &CellState{Forbidden: true, MinScoreSteps: 2, N: 100, Wins: 90, PnL: 10000}
	p.Close()
	for i := 0; i < 2; i++ {
		r, err := NewLiveProvider(dir, ModeObserve, false)
		if err != nil {
			t.Fatal(err)
		}
		st := r.tbl.Axes["legacy"]
		if !st.Forbidden || st.MinScoreSteps != 2 || st.N != 0 || st.PnL != 0 || r.tbl.Version != 9 || r.tbl.BanditEvidence.LegacySHA256 == "" {
			t.Fatal("migration either trusted old counters or changed a restriction")
		}
		r.Close()
	}
	files, err := os.ReadDir(filepath.Join(dir, "tune", "bandit-legacy"))
	if err != nil || len(files) != 1 {
		t.Fatalf("archive not idempotent: %v %d", err, len(files))
	}
	data, err := os.ReadFile(filepath.Join(dir, "tune", "bandit-legacy", files[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	var saved struct{ Axes map[string]banditAggregate }
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Axes["legacy"].N != 100 || saved.Axes["legacy"].PnL != 10000 {
		t.Fatal("old evidence was not preserved")
	}
}

func TestBanditEvidenceSnapshotCannotMutateLineage(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	tr := banditSourceTrade("source", banditSourceContext(), 99, base)
	tr.ContextSource = "raw-replay"
	tr.EntryDecision = nil // Reconstructed context has no original decision.
	if err := p.ReportTrade(tr, base); err != nil {
		t.Fatal(err)
	}
	snapshot := p.SnapshotTable()
	snapshot.BanditEvidence.Eligible = 1000
	snapshot.BanditEvidence.Excluded["missing_entry_snapshot"] = 1000
	if p.tbl.BanditEvidence.Eligible != 0 || p.tbl.BanditEvidence.Excluded["missing_entry_snapshot"] != 1 {
		t.Fatal("snapshot changed source lineage")
	}
}

func TestBanditEvidenceUncommittedOutcomeCannotChangeCounters(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	if err := os.Mkdir(p.ledgerPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := p.ReportTrade(banditSourceTrade("source", banditSourceContext(), 99, base), base); err == nil {
		t.Fatal("financial write failure hidden")
	}
	if p.globalN != 0 || len(p.tbl.Cells) != 0 || p.tbl.BanditEvidence.Eligible != 0 || p.EntryBlockReason() == "" {
		t.Fatal("uncommitted outcome trained")
	}
}

func TestBanditEvidenceAggregateOverflowRetainsPriorStatistics(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	c := banditSourceContext()
	if err := p.ReportTrade(banditSourceTrade("good", c, 99, base), base); err != nil {
		t.Fatal(err)
	}
	if err := p.ReportTrade(banditSourceTrade("overflow", c, 1e155, base), base); err == nil {
		t.Fatal("overflow hidden")
	}
	if p.globalN != 1 || p.tbl.Cells[ctxKeys(c)[0]].PnL != 99 || len(p.ledger) != 2 || p.EntryBlockReason() == "" {
		t.Fatal("partial aggregate published or financial fact discarded")
	}
}

func TestBanditEvidenceCapacityDoesNotRetireIdentities(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	c := banditSourceContext()
	for i := 0; i < maxLearningOutcomes; i++ {
		tr := banditSourceTrade(fmt.Sprintf("source-%d", i), c, 0, base)
		p.ledger = append(p.ledger, tradeRec{day: dayOf(base), pnl: tr.PnL, outcome: &tr})
	}
	if err := p.saveLedgerLocked(); err != nil {
		t.Fatal(err)
	}
	digest, err := p.learningLedgerFingerprintLocked()
	if err != nil {
		t.Fatal(err)
	}
	p.tbl.LedgerSHA256 = digest
	if err := p.restoreBanditViewLocked(); err != nil {
		t.Fatal(err)
	}
	if err := p.ReportTrade(banditSourceTrade("extra", c, 99, base), base); err == nil {
		t.Fatal("history silently truncated")
	}
	if len(p.ledger) != maxLearningOutcomes || p.ledger[0].outcome.ID != "source-0" || p.globalN != maxLearningOutcomes || p.EntryBlockReason() == "" {
		t.Fatal("capacity loss erased identities or evidence")
	}
	if err := p.ReportTrade(*p.ledger[0].outcome, base); err != nil {
		t.Fatal("exact replay at capacity is not idempotent")
	}
}

func TestBanditEvidenceUnreconciledSourceCannotBeRepairedByNewProfit(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	c := banditSourceContext()
	if err := p.ReportTrade(banditSourceTrade("source", c, 99, base), base); err != nil {
		t.Fatal(err)
	}
	p.Close()
	path := filepath.Join(dir, "tune", "trade_ledger.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved ledgerFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	tr := banditSourceTrade("unexpected", c, 100, base)
	saved.Days = append(saved.Days, ledgerRecJSON{Day: dayOf(base), PnL: tr.PnL, Outcome: &tr})
	data, err = json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.globalN != 0 || r.tbl.BanditEvidence.Status != "unreconciled" {
		t.Fatal("disputed checkpoint trained")
	}
	if err := r.ReportTrade(banditSourceTrade("new-profit", c, 100, base), base); err == nil {
		t.Fatal("new profit auto-reconciled old history")
	}
	if r.globalN != 0 || len(r.ledger) != 2 || r.EntryBlockReason() == "" {
		t.Fatal("review bypassed or evidence deleted")
	}
}

func TestBanditEvidenceRepeatedReportsCannotAdvanceShadowWindow(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	if err := p.SetBases(sweepBases); err != nil {
		t.Fatal(err)
	}
	if err := p.ProposeCandidate(diagnosticFixtureCandidate(t, .2), base); err != nil {
		t.Fatal(err)
	}
	c := banditSourceContext()
	c.RVOL = .8
	tr := banditSourceTrade("source", c, 99, base)
	for i := 0; i < 3; i++ {
		if err := p.ReportTrade(tr, base.Add(time.Duration(i)*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		p.Observe(c, banditSourceOutcome(tr), base.Add(time.Duration(i)*24*time.Hour))
	}
	sh := p.tbl.Candidate
	if sh.LiveN != 1 || sh.AdaptN != 0 || len(sh.Days) != 1 || sh.Status != "shadow" || p.globalN != 1 {
		t.Fatal("replays fabricated additional shadow days or outcomes")
	}
}

func TestBanditEvidenceUnsupportedMetadataCannotLoad(t *testing.T) {
	for _, kind := range []string{"version", "negative-count", "negative-fee"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			p, err := NewLiveProvider(dir, ModeOff, false)
			if err != nil {
				t.Fatal(err)
			}
			tbl := p.SnapshotTable()
			p.Close()
			switch kind {
			case "version":
				tbl.BanditEvidence.Version++
			case "negative-count":
				tbl.BanditEvidence.Excluded["bad"] = -1
			case "negative-fee":
				tbl.BanditEvidence.RecordedCommission = -1
			}
			data, err := json.Marshal(tbl)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "tune", "tune-live.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			r, err := NewLiveProvider(dir, ModeOff, false)
			if r != nil {
				r.Close()
			}
			if err == nil {
				t.Fatal("unsupported diagnostic schema loaded as successful policy")
			}
		})
	}
}

func TestBanditEvidenceBackdatedReportCannotCreateFutureInformedHypothesis(t *testing.T) {
	lowEvidence(t, MinCellN)
	p := newTestProvider(t, ModeOff)
	good := banditSourceContext()
	bad := good
	bad.Hour = 10
	for i := 0; i < 30; i++ {
		if err := p.ReportTrade(banditSourceTrade(fmt.Sprintf("good-%d", i), good, 100, base), base); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < MinCellN-1; i++ {
		if err := p.ReportTrade(banditSourceTrade(fmt.Sprintf("bad-%d", i), bad, -10, base.Add(-time.Hour)), base); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.SetMode(ModeObserve); err != nil {
		t.Fatal(err)
	}
	if err := p.SetBases(sweepBases); err != nil {
		t.Fatal(err)
	}
	if err := p.ProposeCandidate(diagnosticFixtureCandidate(t, .2), base); err != nil {
		t.Fatal(err)
	}
	if err := p.ReportTrade(banditSourceTrade("delayed", bad, -10, base.Add(-time.Hour)), base.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if p.tbl.PolicyReview != nil || p.tbl.Candidate.LiveN != 0 || len(p.tbl.Candidate.Days) != 0 {
		t.Fatal("future-known outcomes generated a backdated hypothesis or shadow observation")
	}
	if p.globalN != 30+MinCellN {
		t.Fatal("delayed financial fact was discarded")
	}
}
