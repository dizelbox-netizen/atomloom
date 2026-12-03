package main

import (
	"errors"
	"fmt"
	"reflect"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/trades"
)

var errAdaptiveSnapshotBusy = errors.New("adaptive snapshot busy")

var adaptiveSnapshotFields = map[string]string{
	"cfg": "parameters", "mu": "synchronization", "lossStreak": "state", "tickers": "state", "wins": "state", "losses": "state", "day": "state",
	"history": "lineage", "seen": "admission_deduplication", "seenCash": "execution_deduplication", "admission": "admission_diagnostic", "needsRebuild": "hold", "configInvalid": "hold", "tickerResets": "state",
	"sourceEvents": "original_transition_journal", "sourceErr": "evidence_failure_hold",
	"historyRoot":      "immutable_admitted_history_fingerprint",
	"storeHistoryFrom": "checkpoint_reconciliation_window",
}

func checkAdaptiveSnapshotContract() error {
	typ := reflect.TypeOf(adaptive{})
	if typ.NumField() != len(adaptiveSnapshotFields) {
		return fmt.Errorf("adaptive snapshot field contract incomplete")
	}
	for i := 0; i < typ.NumField(); i++ {
		if adaptiveSnapshotFields[typ.Field(i).Name] == "" {
			return fmt.Errorf("unclassified adaptive field")
		}
	}
	return nil
}

func (a *adaptive) snapshot(at time.Time) (*adaptation.Snapshot, error) {
	if a == nil || at.IsZero() {
		return nil, fmt.Errorf("adaptive source or observation time missing")
	}
	if err := checkAdaptiveSnapshotContract(); err != nil {
		return nil, err
	}
	if !a.mu.TryLock() {
		return nil, errAdaptiveSnapshotBusy
	}
	cfg, state, history, err := a.snapshotInputLocked()
	a.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return finishAdaptiveSnapshot(cfg, state, history, at)
}

// Caller owns mu. Only detached values leave this boundary; admission checks
// and canonical encoding happen after releasing the native controller lock.
func (a *adaptive) snapshotInputLocked() (adaptation.Config, adaptation.State, []trades.Trade, error) {
	cfg := adaptation.Config{Streak: a.cfg.Streak, Scale: a.cfg.Scale, BlockWR: a.cfg.BlockWR, MinTrades: a.cfg.MinTrades}
	if err := checkAdaptiveSnapshotContract(); err != nil {
		return cfg, adaptation.State{}, nil, err
	}
	s := adaptation.State{Day: a.day.UTC(), LossStreak: a.lossStreak, Wins: a.wins, Losses: a.losses, Observations: len(a.history), NeedsRebuild: a.needsRebuild, ConfigInvalid: a.configInvalid, Tickers: map[string]adaptation.Statistic{}, TickerResets: map[string]time.Time{}}
	if len(a.history) > 10000 || len(a.tickers) > 10000 || len(a.tickerResets) > 10000 {
		return cfg, s, nil, fmt.Errorf("adaptive snapshot exceeds state budget")
	}
	for ticker, v := range a.tickers {
		if v == nil {
			return cfg, s, nil, fmt.Errorf("invalid adaptive ticker")
		}
		s.Tickers[ticker] = adaptation.Statistic{N: v.n, Wins: v.wins, PnL: v.pnl}
	}
	for ticker, reset := range a.tickerResets {
		s.TickerResets[ticker] = reset.UTC()
	}
	return cfg, s, append([]trades.Trade(nil), a.history...), nil
}

func finishAdaptiveSnapshot(cfg adaptation.Config, s adaptation.State, history []trades.Trade, at time.Time) (*adaptation.Snapshot, error) {
	if at.IsZero() {
		return nil, fmt.Errorf("adaptive observation time missing")
	}
	for _, reset := range s.TickerResets {
		if reset.After(at) {
			return nil, fmt.Errorf("adaptive reset not yet available")
		}
	}
	if s.Day.After(at) {
		return nil, fmt.Errorf("adaptive day not yet available")
	}
	// Accepted records are owned and never mutated after admission. Detach the
	// slice before heavier checks; no history I/O occurs in this snapshot.
	accepted, report := trades.PrepareLearningOutcomes(history, at)
	if len(accepted) != len(history) {
		return nil, fmt.Errorf("adaptive history no longer establishes this observation")
	}
	s.DatasetSHA256 = report.DatasetSHA256
	for _, tr := range accepted {
		exit, _ := time.Parse(time.RFC3339Nano, tr.ExitTime)
		if exit.After(s.LatestOutcomeAt) {
			s.LatestOutcomeAt = exit.UTC()
		}
	}
	return adaptation.CaptureVerified(cfg, s, accepted, at)
}
