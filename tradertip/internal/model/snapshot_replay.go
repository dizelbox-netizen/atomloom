package model

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"tradertip/internal/trades"
)

// ReplaySnapshot exposes only offline inference from retained evidence. It
// cannot be attached with Engine.SetModel and has no training, persistence or
// deployment methods. A content identity is not validation or release approval.
type ReplaySnapshot struct {
	view *InferenceSnapshot
}

// ParseSnapshotForReplay owns all decoded memory and uses the same Evaluate
// implementation as the original frozen model. In addition to canonical schema
// inspection, replay requires the complete retained regime window and valid
// outcome clocks, so RegimeBias cannot silently skip malformed observations or
// clamp a future label's age to zero. Training provenance still needs separate
// source evidence; reconstructing weights does not establish its authenticity.
func ParseSnapshotForReplay(raw []byte) (*ReplaySnapshot, error) {
	info, err := InspectSnapshot(raw)
	if err != nil {
		return nil, err
	}
	var state snapshotArtifact
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, fmt.Errorf("invalid model replay artifact")
	}
	if len(state.Statistics.Recent) != min(state.Trades, maxStatTrades) {
		return nil, fmt.Errorf("incomplete model regime window")
	}
	for _, r := range state.Statistics.Recent {
		entry, entryErr := time.Parse(time.RFC3339Nano, r.EntryTime)
		exit, exitErr := time.Parse(time.RFC3339Nano, r.ExitTime)
		if strings.TrimSpace(r.Ticker) == "" || entryErr != nil || exitErr != nil || entry.IsZero() || exit.IsZero() ||
			exit.Before(entry) || exit.After(state.LatestOutcomeAt) {
			return nil, fmt.Errorf("invalid model regime observation")
		}
	}
	stats := NewStats()
	stats.global, stats.globalClean = state.Statistics.Global, state.Statistics.GlobalClean
	for ticker, value := range state.Statistics.ByTick {
		owned := value
		stats.byTick[ticker] = &owned
	}
	for ticker, value := range state.Statistics.ByTickClean {
		owned := value
		stats.byTickClean[ticker] = &owned
	}
	for _, r := range state.Statistics.Recent {
		stats.trades = append(stats.trades, trades.Trade{Ticker: r.Ticker, Regime: r.Regime, ExitTime: r.ExitTime,
			EntryTime: r.EntryTime, PnLPct: r.PnLPct, ExitDistorted: r.ExitDistorted})
	}
	return &ReplaySnapshot{view: &InferenceSnapshot{id: info.ID, artifact: string(raw), state: state, stats: stats}}, nil
}

func (s *ReplaySnapshot) Info() SnapshotInfo {
	if s == nil {
		return (*InferenceSnapshot)(nil).Info()
	}
	return s.view.Info()
}

func (s *ReplaySnapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return s.view.Artifact()
}

func (s *ReplaySnapshot) Evaluate(f Features, at time.Time) Estimate {
	if s == nil {
		return Estimate{}
	}
	return s.view.Evaluate(f, at)
}
