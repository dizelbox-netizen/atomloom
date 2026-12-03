package tune

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/trades"
)

// Declared synthetic inputs only; never use this fixture builder on history.
func syntheticTuneDecision(tr trades.Trade) trades.Trade {
	if tr.Qty > 0 && tr.ExitTime != "" {
		tr = syntheticOutcomeCash(tr)
	}
	at, err := time.Parse(time.RFC3339Nano, tr.EntryTime)
	if err != nil {
		panic(err)
	}
	tr.EntryDecision, err = trades.SealEntryDecision(trades.EntryDecision{
		At: at, Ticker: tr.Ticker, Buy: !tr.IsShort, ReferencePrice: tr.EntryPrice,
		PolicyID: tr.PolicyID, PolicyContextID: tr.PolicyContextID, PolicyVersion: tr.ProfileVersion,
		Score: tr.Score, Vol: tr.Vol, RVOL: tr.EntryRvol, Drop: tr.EntryDrop,
		VWAP: tr.EntryVwap, VWAPPct: tr.EntryVwapPct, Turnover: tr.EntryTurnover,
		Breadth: tr.EntryBreadth, BreadthKnown: tr.EntryBreadth != 0,
		TrendOK: tr.EntryTrendOK, HTFOK: tr.EntryHTFOK, HTFDown: tr.EntryHTFDown,
		Regime: tr.Regime, Strategy: tr.Strategy, Ind: tr.Ind, Strats: tr.EntryStrats,
		GatePeak: tr.EntryGatePeak, GateKnife: tr.EntryGateKnife, GateWall: tr.EntryGateWall,
	})
	if err != nil {
		panic(err)
	}
	return tr
}

func TestContextAdmissionBanditKeepsFinancialOutcomeWithoutTraining(t *testing.T) {
	p := newTestProvider(t, ModeOff)
	tr := banditSourceTrade("legacy", banditSourceContext(), -11, base)
	tr.EntryDecision = nil
	if err := p.ReportTrade(tr, base); err != nil {
		t.Fatal(err)
	}
	m, _ := p.rollingMetrics()
	if len(p.ledger) != 1 || m.PnL != -11 {
		t.Fatal("financial loss disappeared with missing context")
	}
	if p.globalN != 0 || p.tbl.BanditEvidence.Excluded["missing_entry_decision"] != 1 {
		t.Fatal("standalone snapshot label entered bandit evidence")
	}
}

func TestContextAdmissionRestartCannotTrustLegacyCounters(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	c := banditSourceContext()
	tr := banditSourceTrade("legacy", c, 99, base)
	tr.EntryDecision = nil
	if err := p.ReportTrade(tr, base); err != nil {
		t.Fatal(err)
	}
	p.tbl.Cells[ctxKeys(c)[0]] = &CellState{N: 9000, PnL: 1e9, MinScoreSteps: 2, Forbidden: true}
	p.Close()
	r, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	st := r.tbl.Cells[ctxKeys(c)[0]]
	if len(r.ledger) != 1 || r.globalN != 0 || st.N != 0 || st.PnL != 0 || st.MinScoreSteps != 2 || !st.Forbidden || r.tbl.BanditEvidence.LegacySHA256 == "" {
		t.Fatal("legacy counters survived admission rebuild or restrictions were lost")
	}
}

func TestContextAdmissionBootstrapCannotUseStandaloneLabel(t *testing.T) {
	var list []trades.Trade
	for i := 0; i < 30; i++ {
		tr := historicalFixture(1, 12, i, -100, 1)
		tr.EntryDecision = nil
		list = append(list, tr)
	}
	table := BuildTable(list, DefaultBootstrap)
	if len(table.Cells) != 0 || len(table.Axes) != 0 {
		t.Fatal("standalone labels generated learned context policies")
	}
}

func TestContextAdmissionEconomicsWithholdsUnverifiedProjection(t *testing.T) {
	tr := historicalFixture(1, 12, 1, -100, 1)
	tr.EntryDecision = nil
	tbl := &LiveTable{Global: &CellState{MinScoreSteps: 1}}
	if _, reason := profileViewAssessment(tr, sweepBases, tbl); reason != "missing_entry_decision" {
		t.Fatalf("unverified score produced known policy contribution: %q", reason)
	}
}

func TestContextAdmissionBanditMixedHistorySurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	legacy := banditSourceTrade("legacy", banditSourceContext(), -11, base)
	legacy.EntryDecision = nil
	good := banditSourceTrade("new", banditSourceContext(), 99, base)
	for _, tr := range []trades.Trade{legacy, good} {
		if err := p.ReportTrade(tr, base); err != nil {
			t.Fatal(err)
		}
	}
	p.Close()
	r, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	m, _ := r.Rolling()
	e := r.tbl.BanditEvidence
	if m.N != 2 || m.PnL != 88 || e.Eligible != 1 || e.NetPnL != 99 || e.RecordedCommission != 1 || e.Excluded["missing_entry_decision"] != 1 || e.ContextPolicyVersion != trades.ContextLearningPolicyVersion {
		t.Fatalf("financial and contextual totals mixed after restart: %+v %+v", m, e)
	}
	if len(r.ledger) != 2 || r.ledger[0].outcome.EntryDecision != nil {
		t.Fatal("legacy source was discarded or retrospectively attested")
	}
}

func TestContextAdmissionMetadataLegacyRebuiltFutureRejected(t *testing.T) {
	for _, version := range []int{0, trades.ContextLearningPolicyVersion + 1} {
		t.Run(string(rune('0'+version)), func(t *testing.T) {
			dir := t.TempDir()
			p, err := NewLiveProvider(dir, ModeOff, false)
			if err != nil {
				t.Fatal(err)
			}
			tbl := p.SnapshotTable()
			p.Close()
			tbl.BanditEvidence.ContextPolicyVersion = version
			data, _ := json.Marshal(tbl)
			if err := os.WriteFile(filepath.Join(dir, "tune", "tune-live.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			r, err := NewLiveProvider(dir, ModeOff, false)
			if version == 0 {
				if err != nil {
					t.Fatal(err)
				}
				defer r.Close()
				if r.tbl.BanditEvidence.ContextPolicyVersion != trades.ContextLearningPolicyVersion {
					t.Fatal("legacy metadata not rebuilt")
				}
			} else {
				if r != nil {
					r.Close()
				}
				if err == nil {
					t.Fatal("unsupported context admission policy loaded")
				}
			}
		})
	}
}

func TestContextAdmissionBootstrapReportsMissingContext(t *testing.T) {
	var all []trades.Trade
	for i := 0; i < 30; i++ {
		good := historicalFixture(1, 12, i, -100, 1.1)
		all = append(all, good)
	}
	legacy := historicalFixture(1, 12, 99, 10000, 1.1)
	legacy.EntryDecision = nil
	all = append(all, legacy)
	table := BuildTable(all, DefaultBootstrap)
	if table.Evidence.ContextAdmission.Accepted != 30 || table.Evidence.ContextAdmission.Excluded["missing_entry_decision"] != 1 {
		t.Fatal("bootstrap does not account for missing source")
	}
	if rule := table.Axes["час 12"]; !rule.Forbidden || rule.N != 30 || rule.PnL != -3000 {
		t.Fatalf("unverified winner changed contextual proposal: %+v", rule)
	}
}

func TestContextAdmissionReplayRemainsDiagnosticOnly(t *testing.T) {
	tr := historicalFixture(1, 12, 1, 99, 1.1)
	tr.ContextSource, tr.EntryDecision = "raw-replay", nil
	checked, e, err := historicalEvidence([]trades.Trade{tr}, sweepBases, base)
	if err != nil || len(checked) != 1 || e.Scope != ClosedTradeSubsetScope || e.ContextAdmission.Accepted != 0 || e.ContextAdmission.Excluded["missing_entry_snapshot"] != 1 {
		t.Fatalf("reconstructed data lost or misrepresented: %+v %v", e, err)
	}
	if _, ok := CellOf(tr); ok {
		t.Fatal("replay acquired learned cell")
	}
	if _, why := banditContextOf(tr); why != "missing_entry_snapshot" {
		t.Fatal("replay acquired learning admission")
	}
}

func TestContextAdmissionUnknownEconomicsCannotBecomeZeroBenefit(t *testing.T) {
	var all []trades.Trade
	for day := 1; day <= 10; day++ {
		tr := historicalFixture(day, 12, 1, -100, 1.1)
		tr.EntryDecision = nil
		all = append(all, tr)
	}
	for _, win := range EconomicsOf(all, sweepBases, &LiveTable{}) {
		if win.ContributionKnown || win.UnknownN != EconomicsWindow || win.Reason != "missing_entry_decision" || win.Contribution != 0 {
			t.Fatalf("missing context represented as known effect: %+v", win)
		}
	}
}

func TestContextAdmissionCandidateMetadataDoesNotAliasCaller(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.SetBases(sweepBases)
	c := diagnosticFixtureCandidate(t, .1)
	if err := p.ProposeCandidate(c, base); err != nil {
		t.Fatal(err)
	}
	c.Evidence.ContextAdmission.Excluded["caller"] = 123
	snapshot := p.SnapshotTable()
	snapshot.Candidate.Evidence.ContextAdmission.Excluded["snapshot"] = 456
	if len(p.tbl.Candidate.Evidence.ContextAdmission.Excluded) != 0 || p.tbl.Candidate.Evidence.ContextAdmission.Accepted != 20 {
		t.Fatal("caller changed stored context provenance")
	}
}

func TestContextAdmissionTextReportExplainsExcludedContext(t *testing.T) {
	tr := historicalFixture(1, 12, 1, -100, 1.1)
	tr.EntryDecision = nil
	var out bytes.Buffer
	Report([]trades.Trade{tr}, &out)
	if !strings.Contains(out.String(), "missing_entry_decision — 1 (финансовая история сохранена)") {
		t.Fatal("legacy exclusion has no diagnostic reason", out.String())
	}
}
