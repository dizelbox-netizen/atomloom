package tune

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"time"

	"tradertip/internal/trades"
)

func readLearningLedger(path string) ([]tradeRec, string, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	return decodeLearningLedgerAt(b, time.Now())
}

func decodeLearningLedgerAt(b []byte, at time.Time) ([]tradeRec, string, error) {
	var f ledgerFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, "", fmt.Errorf("invalid performance ledger: %w", err)
	}
	if f.Version == 0 && f.Days != nil {
		return nil, string(b), nil
	}
	if f.Version != trades.LearningPolicyVersion && f.Version != trades.LegacyLearningPolicyVersion || len(f.Days) > maxLearningOutcomes {
		return nil, "", fmt.Errorf("unsupported or oversized performance ledger")
	}
	out := make([]tradeRec, 0, len(f.Days))
	seen := map[string]bool{}
	seenSources := map[string]string{}
	for _, r := range f.Days {
		if r.Outcome == nil || trades.LearningOutcomeExclusionVersion(*r.Outcome, at, f.Version) != "" || seen[r.Outcome.ID] {
			return nil, "", fmt.Errorf("unverified or duplicate performance outcome")
		}
		exit, _ := time.Parse(time.RFC3339Nano, r.Outcome.ExitTime)
		if r.Day != exit.In(time.FixedZone("MSK", 3*60*60)).Format("2006-01-02") || r.PnL != r.Outcome.PnL || r.R != r.Outcome.RMultiple {
			return nil, "", fmt.Errorf("performance amounts differ from attributed outcome")
		}
		tr := trades.CopyTrade(*r.Outcome)
		if f.Version == trades.LearningPolicyVersion {
			if id, ok := seenSources[tr.CashFlow.Digest]; ok && id != tr.ID {
				return nil, "", fmt.Errorf("repeated execution source under different trade identities")
			}
			seenSources[tr.CashFlow.Digest] = tr.ID
		}
		out = append(out, tradeRec{day: r.Day, pnl: r.PnL, r: r.R, outcome: &tr})
		seen[tr.ID] = true
	}
	if f.Version == trades.LegacyLearningPolicyVersion {
		// Preserve exact former observations without relabelling them as current
		// evidence. Startup retains its restrictions and requires reconciliation.
		return nil, string(b), nil
	}
	return out, f.UnverifiedLegacy, nil
}

func (p *LiveProvider) learningHoldLocked(reason string) {
	p.recordEntryHoldLocked(reason)
	if p.tbl.Sustain == nil {
		p.tbl.Sustain = &SustainState{}
	}
	p.tbl.Sustain.Degraded = true
	p.tbl.Sustain.Sustainable = false
	p.tbl.Sustain.Reason = reason
	if p.mode == ModeApply {
		p.mode = ModeObserve
		p.tbl.Mode = ModeObserve
	}
	p.tbl.Sustain.Status = p.mode
	p.dirty = true
	p.saveLocked()
}

func (p *LiveProvider) rejectLearningOutcomeLocked(tr trades.Trade, reason string) error {
	p.learningHoldLocked("learning outcome requires review: " + reason)
	b, err := json.Marshal(struct {
		At         time.Time `json:"at"`
		ID         string    `json:"id"`
		Ticker     string    `json:"ticker"`
		Reason     string    `json:"reason"`
		PnL        string    `json:"pnl"`
		Commission string    `json:"commission"`
		Source     string    `json:"commissionSource"`
		Exit       string    `json:"exitTime"`
	}{time.Now().UTC(), tr.ID, tr.Ticker, reason, strconv.FormatFloat(tr.PnL, 'g', -1, 64), strconv.FormatFloat(tr.Commission, 'g', -1, 64), tr.CommissionSource, tr.ExitTime})
	if err == nil {
		var f *os.File
		f, err = os.OpenFile(p.ledgerPath+".rejections.jsonl", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err == nil {
			data := append(b, '\n')
			n, werr := f.Write(data)
			if werr == nil && n != len(data) {
				werr = io.ErrShortWrite
			}
			if werr == nil {
				werr = f.Sync()
			}
			cerr := f.Close()
			if werr != nil {
				err = werr
			} else {
				err = cerr
			}
		}
		if err == nil {
			var d *os.File
			d, err = os.Open(filepath.Dir(p.ledgerPath))
			if err == nil {
				err = d.Sync()
				d.Close()
			}
		}
	}
	if err != nil {
		return fmt.Errorf("learning outcome rejected (%s); journal: %w", reason, err)
	}
	return fmt.Errorf("learning outcome rejected: %s", reason)
}

// ReportTrade is the production financial boundary. A duplicate is harmless;
// a conflicting identity or persistence failure requires review, never reset.
func (p *LiveProvider) ReportTrade(tr trades.Trade, asOf time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if reason := trades.LearningOutcomeExclusion(tr, asOf); reason != "" {
		return p.rejectLearningOutcomeLocked(tr, reason)
	}
	if e := p.tbl.BanditEvidence; e != nil && e.Status == "unreconciled" {
		return p.rejectLearningOutcomeLocked(tr, "financial_checkpoint_requires_reconciliation")
	}
	tr = trades.CopyTrade(tr)
	for _, old := range p.ledger {
		if old.outcome != nil && old.outcome.ID != tr.ID && old.outcome.CashFlow != nil && old.outcome.CashFlow.Digest == tr.CashFlow.Digest {
			return p.rejectLearningOutcomeLocked(tr, "conflicting_execution_source")
		}
		if old.outcome != nil && old.outcome.ID == tr.ID {
			if reflect.DeepEqual(*old.outcome, tr) {
				return nil
			}
			return p.rejectLearningOutcomeLocked(tr, "conflicting_identity")
		}
	}
	if len(p.ledger) >= maxLearningOutcomes {
		return p.rejectLearningOutcomeLocked(tr, "performance_history_capacity_requires_archival")
	}
	tr = trades.CopyTrade(tr)
	exit, _ := time.Parse(time.RFC3339Nano, tr.ExitTime)
	previous := append([]tradeRec(nil), p.ledger...)
	p.ledger = append(p.ledger, tradeRec{day: exit.In(time.FixedZone("MSK", 3*60*60)).Format("2006-01-02"), pnl: tr.PnL, r: tr.RMultiple, outcome: &tr})
	if err := p.saveLedgerLocked(); err != nil {
		p.ledger = previous
		return p.rejectLearningOutcomeLocked(tr, "performance_persistence_failure")
	}
	digest, err := p.learningLedgerFingerprintLocked()
	if err != nil {
		p.learningHoldLocked("financial checkpoint fingerprint failed")
		return err
	}
	p.tbl.LedgerSHA256 = digest
	view, err := p.buildBanditViewLocked()
	if err != nil {
		p.learningHoldLocked("admitted financial history cannot form valid bandit statistics")
		return err
	}
	p.commitBanditViewLocked(view)
	p.checkSustainability(asOf)
	p.proposeBanditOutcomeLocked(tr, asOf)
	if err := p.saveLocked(); err != nil {
		p.learningHoldLocked("financial history committed but policy checkpoint failed")
		return fmt.Errorf("financial checkpoint: %w", err)
	}
	if p.entryHoldErr != nil {
		return p.entryHoldErr
	}
	return nil
}
