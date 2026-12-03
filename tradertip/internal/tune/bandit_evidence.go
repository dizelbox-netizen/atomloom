package tune

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/trades"
)

const BanditEvidenceVersion = 1
const maxLearningOutcomes = 10000 // Existing reader bound; never retire IDs silently.

// This is data lineage for a diagnostic, not independent strategy validation.
// BeforeCommissionPnL retains spread/slippage already embedded in fill prices.
type BanditEvidence struct {
	Version              int            `json:"version"`
	ContextPolicyVersion int            `json:"contextPolicyVersion"`
	Status               string         `json:"status"`
	LedgerSHA256         string         `json:"ledgerSHA256"`
	InformationThrough   string         `json:"informationThrough,omitempty"`
	Eligible             int            `json:"eligible"`
	Excluded             map[string]int `json:"excluded"`
	NetPnL               float64        `json:"netPnL"`
	RecordedCommission   float64        `json:"recordedCommission"`
	BeforeCommissionPnL  float64        `json:"beforeCommissionPnL"`
	LegacySHA256         string         `json:"legacySHA256,omitempty"`
}

func cloneBanditEvidence(e *BanditEvidence) *BanditEvidence {
	if e == nil {
		return nil
	}
	c := *e
	c.Excluded = make(map[string]int, len(e.Excluded))
	for reason, n := range e.Excluded {
		c.Excluded[reason] = n
	}
	return &c
}

func banditContextOf(tr trades.Trade) (EntryCtx, string) {
	if tr.IsShort {
		return EntryCtx{}, "short_outside_long_only_research"
	}
	if reason := trades.ContextLearningExclusion(tr); reason != "" {
		return EntryCtx{}, reason
	}
	entry, err := time.Parse(time.RFC3339Nano, tr.EntryTime)
	if err != nil {
		return EntryCtx{}, "invalid_entry_time"
	}
	entry = trades.DecisionTime(tr)
	if strings.TrimSpace(tr.Regime) == "" || tr.EntryTurnover <= 0 || tr.Vol <= 0 || tr.EntryRvol <= 0 {
		return EntryCtx{}, "incomplete_entry_context"
	}
	for _, v := range []float64{tr.EntryTurnover, tr.Vol, tr.EntryRvol, tr.Score, tr.EntryPrice * float64(tr.Qty)} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return EntryCtx{}, "nonfinite_entry_context"
		}
	}
	return EntryCtx{Hour: entry.In(moscow).Hour(), Regime: tr.Regime, Turnover: tr.EntryTurnover,
		Vol: tr.Vol, Score: tr.Score, RVOL: tr.EntryRvol, Ticker: tr.Ticker}, ""
}

func validateBanditEvidence(e *BanditEvidence) error {
	if e == nil {
		return nil
	}
	// Zero is legacy metadata, accepted only for loading; source statistics are
	// rebuilt under the current admission policy before becoming observable.
	if e.Version != BanditEvidenceVersion || (e.ContextPolicyVersion != 0 && e.ContextPolicyVersion != trades.ContextLearningPolicyVersion) || (e.Status != "diagnostic_only" && e.Status != "unreconciled") ||
		e.Eligible < 0 || e.Eligible > maxLearningOutcomes || !validHistoricalHash(e.LedgerSHA256) ||
		(e.LegacySHA256 != "" && !validHistoricalHash(e.LegacySHA256)) {
		return fmt.Errorf("invalid bandit evidence metadata")
	}
	total := e.Eligible
	for _, n := range e.Excluded {
		if n < 0 || n > maxLearningOutcomes-total {
			return fmt.Errorf("invalid bandit exclusion count")
		}
		total += n
	}
	for _, n := range []float64{e.NetPnL, e.RecordedCommission, e.BeforeCommissionPnL} {
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return fmt.Errorf("nonfinite bandit evidence total")
		}
	}
	if e.RecordedCommission < 0 {
		return fmt.Errorf("negative recorded commission")
	}
	if e.InformationThrough != "" || e.Eligible > 0 {
		if _, err := time.Parse(time.RFC3339Nano, e.InformationThrough); err != nil {
			return fmt.Errorf("invalid bandit information cutoff")
		}
	}
	return nil
}

func clearBanditStats(st *CellState) {
	if st == nil {
		return
	}
	st.N, st.Wins, st.SinceChange = 0, 0, 0
	st.PnL, st.GrossSum, st.GrossSq = 0, 0, 0
	st.NoSignal = false // Legacy heuristic is not an independent NO_TRADE test.
	st.RecentLosses = nil
}

func addBanditStats(st *CellState, tr trades.Trade, exit time.Time) error {
	st.N++
	if tr.Win {
		st.Wins++
	}
	st.PnL += tr.PnL
	beforeCommission := tr.PnL + tr.Commission
	st.GrossSum += beforeCommission
	st.GrossSq += beforeCommission * beforeCommission
	if st.LastChange == "" || !exit.Before(parseOr(st.LastChange, time.Time{})) {
		st.SinceChange++
	}
	if tr.PnL < 0 {
		st.RecentLosses = append(st.RecentLosses, tr.ID)
		if len(st.RecentLosses) > 3 {
			st.RecentLosses = st.RecentLosses[len(st.RecentLosses)-3:]
		}
	}
	return validateCellState(st)
}

type banditView struct {
	global      *CellState
	cells, axes map[string]*CellState
	byID        map[string]trades.Trade
	evidence    *BanditEvidence
	wins        int
}

func (p *LiveProvider) buildBanditViewLocked() (*banditView, error) {
	digest, err := p.learningLedgerFingerprintLocked()
	if err != nil {
		return nil, err
	}
	v := &banditView{global: cloneCell(p.tbl.Global), cells: copyStates(p.tbl.Cells), axes: copyStates(p.tbl.Axes),
		byID: map[string]trades.Trade{}, evidence: &BanditEvidence{Version: BanditEvidenceVersion,
			ContextPolicyVersion: trades.ContextLearningPolicyVersion,
			Status:               "diagnostic_only", LedgerSHA256: digest, Excluded: map[string]int{}}}
	if p.tbl.BanditEvidence != nil {
		v.evidence.LegacySHA256 = p.tbl.BanditEvidence.LegacySHA256
	}
	clearBanditStats(v.global)
	for _, m := range []map[string]*CellState{v.cells, v.axes} {
		for _, st := range m {
			clearBanditStats(st)
		}
	}
	if (len(p.ledger) > 0 || p.tbl.LedgerSHA256 != "") && p.tbl.LedgerSHA256 != digest {
		v.evidence.Status = "unreconciled"
		v.evidence.Excluded["unreconciled_financial_checkpoint"] = len(p.ledger)
		return v, nil
	}
	for _, r := range p.ledger {
		if r.outcome == nil {
			return nil, fmt.Errorf("bandit source has no financial identity")
		}
	}
	ordered := append([]tradeRec(nil), p.ledger...)
	sort.Slice(ordered, func(i, j int) bool {
		a, _ := time.Parse(time.RFC3339Nano, ordered[i].outcome.ExitTime)
		b, _ := time.Parse(time.RFC3339Nano, ordered[j].outcome.ExitTime)
		if !a.Equal(b) {
			return a.Before(b)
		}
		return ordered[i].outcome.ID < ordered[j].outcome.ID
	})
	for _, r := range ordered {
		tr := *r.outcome // Financial admission and duplicate rejection precede this view.
		c, reason := banditContextOf(tr)
		if reason != "" {
			v.evidence.Excluded[reason]++
			continue
		}
		exit, _ := time.Parse(time.RFC3339Nano, tr.ExitTime)
		for i, key := range ctxKeys(c) {
			m := v.axes
			if i == 0 {
				m = v.cells
			}
			st := m[key]
			if st == nil {
				st = &CellState{}
				m[key] = st
			}
			if err := addBanditStats(st, tr, exit); err != nil {
				return nil, fmt.Errorf("bandit aggregate: %w", err)
			}
		}
		if v.global != nil {
			if err := addBanditStats(v.global, tr, exit); err != nil {
				return nil, err
			}
		}
		v.byID[tr.ID] = trades.CopyTrade(tr)
		v.evidence.InformationThrough = exit.UTC().Format(time.RFC3339Nano)
		v.evidence.Eligible++
		if tr.Win {
			v.wins++
		}
		v.evidence.NetPnL += tr.PnL
		v.evidence.RecordedCommission += tr.Commission
	}
	v.evidence.BeforeCommissionPnL = v.evidence.NetPnL + v.evidence.RecordedCommission
	for _, n := range []float64{v.evidence.NetPnL, v.evidence.RecordedCommission, v.evidence.BeforeCommissionPnL} {
		if math.IsInf(n, 0) || math.IsNaN(n) {
			return nil, fmt.Errorf("bandit totals overflow")
		}
	}
	return v, nil
}

func (p *LiveProvider) commitBanditViewLocked(v *banditView) {
	p.tbl.Global, p.tbl.Cells, p.tbl.Axes = v.global, v.cells, v.axes
	p.tbl.BanditEvidence, p.banditByID = v.evidence, v.byID
	p.globalN, p.globalWins = v.evidence.Eligible, v.wins
	p.dirty = true
}

type banditAggregate struct {
	N, Wins, SinceChange                         int
	PnL, BeforeCommissionSum, BeforeCommissionSq float64
	NoSignal                                     bool
	RecentLosses                                 []string
}

func banditAggregateOf(st *CellState) *banditAggregate {
	if st == nil {
		return nil
	}
	return &banditAggregate{st.N, st.Wins, st.SinceChange, st.PnL, st.GrossSum, st.GrossSq, st.NoSignal, st.RecentLosses}
}

func banditAggregateBytes(global *CellState, cells, axes map[string]*CellState) ([]byte, error) {
	convert := func(states map[string]*CellState) map[string]*banditAggregate {
		m := map[string]*banditAggregate{}
		for k, st := range states {
			m[k] = banditAggregateOf(st)
		}
		return m
	}
	return json.Marshal(struct {
		Global      *banditAggregate
		Cells, Axes map[string]*banditAggregate
	}{banditAggregateOf(global), convert(cells), convert(axes)})
}

// A cached aggregate is never authority. Preserve a discrepant cache before
// replacing statistics, while keeping every execution restriction unchanged.
func (p *LiveProvider) restoreBanditViewLocked() error {
	v, err := p.buildBanditViewLocked()
	if err != nil {
		return err
	}
	old, err := banditAggregateBytes(p.tbl.Global, p.tbl.Cells, p.tbl.Axes)
	if err != nil {
		return err
	}
	current, err := banditAggregateBytes(v.global, v.cells, v.axes)
	if err != nil {
		return err
	}
	if !bytes.Equal(old, current) {
		id := historicalHash(old)
		path := filepath.Join(filepath.Dir(p.tblPath), "bandit-legacy", id+".json")
		existing, readErr := os.ReadFile(path)
		if readErr == nil {
			if !bytes.Equal(existing, old) {
				return fmt.Errorf("archived bandit cache was modified")
			}
		} else if !os.IsNotExist(readErr) {
			return readErr
		} else if err := durablefile.Write(path, old, 0600); err != nil {
			return err
		}
		v.evidence.LegacySHA256 = id
	}
	p.commitBanditViewLocked(v)
	return nil
}

func (p *LiveProvider) proposeBanditOutcomeLocked(tr trades.Trade, asOf time.Time) {
	c, reason := banditContextOf(tr)
	if reason != "" {
		return
	}
	through, err := time.Parse(time.RFC3339Nano, p.tbl.BanditEvidence.InformationThrough)
	if err != nil || asOf.Before(through) {
		p.jrnl.log(JournalEntry{Ts: asOf.Format(time.RFC3339Nano), Param: "research cutoff", Cell: tr.ID,
			Reason: "backdated observation cannot create a hypothesis from later-known outcomes", Source: "financial-ledger", Version: p.tbl.Version, Status: "deferred"})
		return
	}
	for i, key := range ctxKeys(c) {
		st := p.tbl.Axes[key]
		if i == 0 {
			st = p.tbl.Cells[key]
		}
		if p.maybeAct(st, key, asOf) {
			break
		}
	}
	p.shadowStep(c, banditSourceOutcomeFromTrade(tr), asOf)
}

func banditSourceOutcomeFromTrade(tr trades.Trade) Outcome {
	return Outcome{TradeID: tr.ID, PnL: tr.PnL, Win: tr.Win, Notional: tr.EntryPrice * float64(tr.Qty)}
}
