package main

import (
	"fmt"
	"math"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/trades"
)

type adaptiveEntryValues struct {
	Config        adaptation.Config
	LossStreak    int
	NeedsRebuild  bool
	ConfigInvalid bool
	Statistic     *adaptation.Statistic
}

type adaptiveControlRead struct {
	Source                             *adaptiveSourceRef `json:",omitempty"`
	SourceIssue                        string             `json:",omitempty"`
	StartedAt, CapturedAt, CompletedAt time.Time
	Mode, State, Outcome               string
	Required                           bool
	ScoreFloor, TrialSize, Scale       float64
	Trial                              bool
	Issue                              string `json:",omitempty"`
}

type adaptiveCapitalCheck struct {
	StartedAt, BasisAt, CompletedAt  time.Time
	Action                           entryFinancialAction
	Trial                            bool
	EntryDecision                    *trades.EntryDecision `json:",omitempty"`
	Control                          adaptiveControlRead
	BrokerCheck                      *entryEvidenceCheck `json:",omitempty"`
	Equity, BaseFraction, UpperPrice float64
	Capacity, Notional               float64
	Outcome                          string
	Issue                            string `json:",omitempty"`
}

// Caller holds the controller mutex.
func (a *adaptive) entryValuesLocked(ticker string) adaptiveEntryValues {
	values := adaptiveEntryValues{
		Config: adaptation.Config{
			Streak: a.cfg.Streak, Scale: a.cfg.Scale, BlockWR: a.cfg.BlockWR, MinTrades: a.cfg.MinTrades,
		},
		LossStreak: a.lossStreak, NeedsRebuild: a.needsRebuild, ConfigInvalid: a.configInvalid,
	}
	if stat := a.tickers[ticker]; stat != nil {
		values.Statistic = &adaptation.Statistic{N: stat.n, Wins: stat.wins, PnL: stat.pnl}
	}
	return values
}

// Identical native rules with detached scalar/statistic inputs. This function
// has no researcher, clock, lock, broker, persistence or authority operations.
func evaluateAdaptiveEntryControl(a Action, required bool, scoreFloor, trialSize float64, v adaptiveEntryValues) (adaptiveEntryControl, string, error) {
	cfg, streak := v.Config, v.LossStreak
	invalid := v.ConfigInvalid || math.IsNaN(cfg.Scale) || math.IsInf(cfg.Scale, 0) || math.IsNaN(cfg.BlockWR) || math.IsInf(cfg.BlockWR, 0) || cfg.Scale <= 0 || cfg.Scale > 1 || cfg.BlockWR > 1 || streak < 0
	blocked := false
	if st := v.Statistic; st != nil {
		invalid = invalid || st.N < 0 || st.Wins < 0 || st.Wins > st.N || math.IsNaN(st.PnL) || math.IsInf(st.PnL, 0)
		blocked = cfg.BlockWR > 0 && st.N-st.Wins >= cfg.MinTrades && st.PnL < 0 && st.N > 0 && float64(st.Wins)/float64(st.N) < cfg.BlockWR
	}
	enabled := cfg.Streak > 0 || cfg.BlockWR > 0
	if invalid || required && !enabled || (v.NeedsRebuild || v.ConfigInvalid) && enabled {
		return adaptiveEntryControl{}, "state_invalid", fmt.Errorf("adaptive state or admitted history unavailable; new entries denied")
	}
	scale := 1.0
	if cfg.Streak > 0 && streak >= cfg.Streak {
		scale = cfg.Scale
	}
	if blocked || a.Trial {
		d := a.EntryDecision
		strength := 0.0
		if d != nil {
			strength = d.Score
			if !a.IsBuy {
				strength = -strength
			}
		}
		if !a.Trial || d == nil || d.Validate() != nil || d.Ticker != a.Ticker || d.Buy != a.IsBuy || math.IsNaN(scoreFloor) || math.IsInf(scoreFloor, 0) || scoreFloor <= 0 || strength < scoreFloor || math.IsNaN(trialSize) || math.IsInf(trialSize, 0) || trialSize <= 0 || trialSize > 1 {
			return adaptiveEntryControl{}, "trial_invalid", fmt.Errorf("%s: adaptive entry ban; no valid bounded trial decision", a.Ticker)
		}
		return adaptiveEntryControl{scale: scale * trialSize, trial: true}, "allowed", nil
	}
	return adaptiveEntryControl{scale: scale}, "allowed", nil
}

func (e *Engine) adaptiveEntryControlObserved(a Action, capture bool) (control adaptiveEntryControl, read adaptiveControlRead, err error) {
	read.StartedAt = time.Now()
	e.mu.Lock()
	read.Required, read.ScoreFloor, read.TrialSize = e.adaptiveRequired, e.cfg.AdvTrialScore, e.cfg.AdvTrialSize
	e.mu.Unlock()
	defer func() { read.Scale, read.Trial, read.CompletedAt = control.scale, control.trial, time.Now() }()
	source := e.adaptiveSource()
	if source == nil {
		read.CapturedAt = time.Now()
		read.Mode, read.Outcome = "DISABLED", "allowed"
		if read.Required {
			read.Mode, read.Outcome = "UNAVAILABLE", "source_missing"
			return adaptiveEntryControl{}, read, fmt.Errorf("adaptive controller required but unavailable")
		}
		return adaptiveEntryControl{scale: 1}, read, nil
	}
	if !source.mu.TryLock() {
		read.Mode, read.Outcome, read.CapturedAt = "BUSY", "source_busy", time.Now()
		return adaptiveEntryControl{}, read, fmt.Errorf("adaptive state busy; new entry deferred")
	}
	source.advanceDayLocked(time.Now())
	read.Mode = "CAPTURED"
	if capture {
		read.Source, read.SourceIssue = source.consumedSourceReferenceLocked()
	}
	v := source.entryValuesLocked(a.Ticker)
	if capture {
		cfg, state, history, snapshotErr := source.snapshotInputLocked()
		read.CapturedAt = time.Now()
		source.mu.Unlock()
		if snapshotErr == nil {
			var frozen *adaptation.Snapshot
			frozen, snapshotErr = finishAdaptiveSnapshot(cfg, state, history, read.CapturedAt)
			if snapshotErr == nil {
				read.State = string(frozen.Artifact())
			}
		}
		if snapshotErr != nil {
			read.Issue = "original_adaptive_state_unavailable"
		}
	} else {
		read.CapturedAt = time.Now()
		source.mu.Unlock()
	}
	control, read.Outcome, err = evaluateAdaptiveEntryControl(a, read.Required, read.ScoreFloor, read.TrialSize, v)
	return control, read, err
}
