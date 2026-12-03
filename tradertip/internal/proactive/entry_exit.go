package proactive

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"tradertip/internal/strictjson"
)

// EntryExit is a locally sealed copy of original exit rules. It carries no
// permission to enter, change risk limits, or enable a strategy. Callers own
// copies at every mutable boundary; ID detects changed content, not provenance.
type EntryExit struct {
	Version      int       `json:"version"`
	ID           string    `json:"id"`
	Ticker       string    `json:"ticker"`
	BranchID     string    `json:"branchId"`
	Kind         string    `json:"kind"`
	Direction    int       `json:"direction"`
	CapturedAt   time.Time `json:"capturedAt"`
	StepMinutes  int       `json:"stepMinutes"`
	ATR          float64   `json:"atr"`
	MedianVolume float64   `json:"medianVolume"`
	Plan         ExitPlan  `json:"plan"`
}

func CopyEntryExit(p *EntryExit) *EntryExit {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func CloneEntryExits(m map[string]*EntryExit) map[string]*EntryExit {
	if m == nil {
		return nil
	}
	out := make(map[string]*EntryExit, len(m))
	for k, v := range m {
		out[k] = CopyEntryExit(v)
	}
	return out
}

func (p EntryExit) digest() (string, error) {
	p.ID = ""
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return runtimeHash(raw), nil
}

func SealEntryExit(b *Branch, at time.Time, steps ...int) (*EntryExit, error) {
	if b == nil {
		return nil, fmt.Errorf("original proactive branch absent")
	}
	if len(steps) > 1 {
		return nil, fmt.Errorf("ambiguous original proactive timeframe")
	}
	step := 5
	if len(steps) == 1 && steps[0] > 0 {
		step = steps[0]
	}
	p := EntryExit{Version: 1, Ticker: b.Ticker, BranchID: b.ID, Kind: b.Kind, Direction: b.Dir, CapturedAt: at.UTC().Round(0), StepMinutes: step, ATR: b.atr, MedianVolume: b.medianVol, Plan: b.Exit}
	id, err := p.digest()
	if err != nil {
		return nil, err
	}
	p.ID = id
	if err = p.Validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

func (p *EntryExit) Validate() error {
	if p == nil || p.Version != 1 || strings.TrimSpace(p.Ticker) == "" || strings.TrimSpace(p.BranchID) == "" || p.Direction != 1 && p.Direction != -1 || p.CapturedAt.IsZero() || !runtimeFinite(p.ATR) || p.ATR <= 0 || !runtimeFinite(p.MedianVolume) || p.MedianVolume < 0 || p.Plan.FlatMins < 0 {
		return fmt.Errorf("invalid original proactive exit plan")
	}
	if p.StepMinutes <= 0 || p.StepMinutes > 1440 {
		return fmt.Errorf("invalid original proactive timeframe")
	}
	if p.Kind != "breakoutHigh" && p.Kind != "breakoutLow" && p.Kind != "pullbackLevel" {
		return fmt.Errorf("invalid original proactive exit kind")
	}
	for _, v := range []float64{p.Plan.StopATR, p.Plan.TakeATR, p.Plan.TrailATR, p.Plan.BreakEvenFrac, p.Plan.VolSpikeMult} {
		if !runtimeFinite(v) || v < 0 {
			return fmt.Errorf("invalid original proactive exit parameter")
		}
	}
	id, err := p.digest()
	if err != nil || p.ID != id {
		return fmt.Errorf("original proactive exit content changed")
	}
	return nil
}

func (p *EntryExit) Matches(ticker, branch string, buy bool, at time.Time) bool {
	return p != nil && p.Validate() == nil && p.Ticker == ticker && p.BranchID == branch && (p.Direction > 0) == buy && !at.IsZero() && !p.CapturedAt.After(at)
}

// Branch reconstructs only the captured exit context. No lookup of today's
// controller plan, trigger level, entry authorization or mutable statistics.
func (p *EntryExit) Branch() *Branch {
	if p == nil || p.Validate() != nil {
		return nil
	}
	return &Branch{ID: p.BranchID, Ticker: p.Ticker, Kind: p.Kind, Dir: p.Direction, Exit: p.Plan, atr: p.ATR, medianVol: p.MedianVolume}
}

func (p *EntryExit) UnmarshalJSON(raw []byte) error {
	if len(raw) > 8192 || strictjson.Check(raw) != nil {
		return fmt.Errorf("invalid original proactive exit JSON")
	}
	type wire EntryExit
	var v wire
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&v) != nil {
		return fmt.Errorf("invalid original proactive exit schema")
	}
	decoded := EntryExit(v)
	if err := decoded.Validate(); err != nil {
		return err
	}
	*p = decoded
	return nil
}

// Caller holds c.mu. Reused IDs are insufficient to attribute a past outcome
// or admission to a current branch whose date or original parameters differ.
func (c *Controller) currentEntryExitBranchLocked(ticker string, p *EntryExit) *Branch {
	if p == nil || c.plans[ticker] == nil || c.plans[ticker].Date != p.CapturedAt.In(msk).Format("2006-01-02") {
		return nil
	}
	b := c.ownedBranchLocked(ticker, p.BranchID)
	if b == nil || b.Exit != p.Plan || b.atr != p.ATR || b.medianVol != p.MedianVolume {
		return nil
	}
	return b
}

func (c *Controller) RecordOriginalAdmission(date, ticker string, p *EntryExit, attributed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.beginSessionLocked(date) {
		return
	}
	c.dayTrades++
	if !attributed {
		return
	}
	c.stats.Approved++
	if p != nil && p.Validate() == nil && p.Ticker == ticker {
		if b := c.currentEntryExitBranchLocked(ticker, p); b != nil {
			b.Stats.Trades++
		}
	}
}
