package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/durablefile"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
)

const (
	classifierPublicationSchema = "sandbox-classifier-publication-v1"
	classifierOutcomeSchema     = "sandbox-classifier-markout-v1"
	classifierHorizon           = time.Hour
	classifierCostPct           = 0.30
	classifierOutcomeLimit      = 64 << 10
)

type classifierJournal struct {
	root        string
	candidateID string
	clock       func() time.Time
	phaseIDs    func(string, time.Time, time.Time, time.Time) (string, string, bool)
	observe     func(string, time.Time) (aistrat.ClassifierResearchObservation, bool)
}

type classifierPublication struct {
	Schema, Ticker                                    string
	MarketReceipt, CalendarID, RecordID, AnchorSHA256 string
	Anchor, MarketObservedAt, CapturedAt              time.Time
	Observation                                       aistrat.ClassifierResearchObservation
}

type classifierOutcome struct {
	Schema, PublicationSHA256, MarketReceipt, Issue string
	ObservedAt                                      time.Time
	TargetClose                                     float64
	targetRevised                                   bool
}

type classifierCapture struct {
	candle     aistrat.BarRecord
	receipt    string
	observedAt time.Time
}

func (j *classifierJournal) directory(day time.Time, ticker string) string {
	return filepath.Join(j.root, day.In(risk.MSK).Format(time.DateOnly), ticker)
}

func (j *classifierJournal) ingest(input m5RangeInput) (*classifierCapture, error) {
	now := j.clock().UTC()
	if input.observedAt.IsZero() || input.observedAt.After(now) || !decisionValidHash(input.receipt) ||
		!m5RangeEligibleTicker(input.ticker, input.observedAt) {
		return nil, nil
	}
	day := behaviorMidnight(input.observedAt)
	pending, err := j.captureInput(input, day, now)
	for offset := -3; offset <= 0; offset++ {
		date := day.AddDate(0, 0, offset)
		if m5RangeEligibleTicker(input.ticker, date) {
			if settleErr := j.settle(input, date); settleErr != nil {
				err = errors.Join(err, fmt.Errorf("settle %s: %w", date.Format(time.DateOnly), settleErr))
			}
		}
	}
	return pending, err
}

func (j *classifierJournal) captureInput(input m5RangeInput, day, now time.Time) (*classifierCapture, error) {
	anchor := input.lastBegin.Add(m5RangeStep).UTC()
	if !anchor.Equal(anchor.Truncate(time.Hour)) || anchor.After(input.observedAt) || !now.Before(anchor.Add(m5RangeStep)) ||
		!behaviorMidnight(anchor).Equal(day) {
		return nil, nil
	}
	bars, ok := m5RangeBars(input, anchor.Add(-m5RangeStep), 1)
	if !ok || bars[0].Bar.Volume <= 0 {
		return nil, nil
	}
	pending := classifierCapture{candle: bars[0], receipt: input.receipt, observedAt: input.observedAt}
	retry, err := j.capture(pending, now)
	if retry {
		return &pending, err
	}
	return nil, err
}

// Retain one verified candle while its schedule or matching recommendation
// is pending. Both must be available before the next candle closes.
func (j *classifierJournal) capture(pending classifierCapture, now time.Time) (retry bool, err error) {
	ticker, bar := pending.candle.Ticker, pending.candle.Bar
	anchor := bar.Time.Add(m5RangeStep)
	if now.Before(pending.observedAt) || !now.Before(anchor.Add(m5RangeStep)) {
		return false, nil
	}
	day := behaviorMidnight(anchor)
	path := filepath.Join(j.directory(day, ticker), anchor.In(risk.MSK).Format("1504")+".json")
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return false, err
	}
	calendar, record, ok := j.phaseIDs(ticker, bar.Time, anchor.Add(classifierHorizon), now)
	if !ok {
		return true, nil
	}
	obs, ok := j.observe(ticker, now)
	if !ok || !obs.Bar.Time.Equal(bar.Time) {
		return true, nil
	}
	obs.Bar.Time = obs.Bar.Time.UTC()
	if obs.Bar != bar {
		return true, nil
	}
	row := classifierPublication{Schema: classifierPublicationSchema, Ticker: ticker, Anchor: anchor,
		MarketReceipt: pending.receipt, CalendarID: calendar, RecordID: record, AnchorSHA256: m5RangeInputID([]aistrat.BarRecord{pending.candle}),
		MarketObservedAt: pending.observedAt.UTC(), Observation: obs}
	raw, err := json.Marshal(row)
	if err != nil {
		return false, err
	}
	provisional := path + ".provisional"
	if err := durablefile.Write(provisional, raw, 0600); err != nil {
		return false, err
	}
	defer os.Remove(provisional)
	row.CapturedAt = j.clock().UTC()
	if !j.valid(row, day, row.CapturedAt) {
		return false, nil
	}
	return false, writeJSONAtomic(path, row)
}

func (j *classifierJournal) valid(row classifierPublication, day, now time.Time) bool {
	obs := row.Observation
	if row.Schema != classifierPublicationSchema || obs.CandidateSHA256 != j.candidateID || !decisionValidHash(obs.ReferenceSHA256) ||
		!decisionValidHash(obs.FeatureSHA256) || !decisionValidHash(row.AnchorSHA256) || !decisionValidHash(row.MarketReceipt) ||
		!decisionValidHash(row.CalendarID) || !decisionValidHash(row.RecordID) ||
		!m5RangeEligibleTicker(row.Ticker, day) || !row.Anchor.Equal(row.Anchor.Truncate(time.Hour)) ||
		!behaviorMidnight(row.Anchor).Equal(day) || !behaviorMidnight(row.Anchor.Add(classifierHorizon)).Equal(day) ||
		!obs.Bar.Time.Add(m5RangeStep).Equal(row.Anchor) || obs.Bar.DurationMinutes != 5 || !fillNumber(obs.Bar.Close) || obs.Bar.Close <= 0 ||
		row.Anchor.After(row.MarketObservedAt) || row.Anchor.After(obs.ObservedAt) || row.MarketObservedAt.After(row.CapturedAt) ||
		obs.ObservedAt.After(row.CapturedAt) || row.CapturedAt.After(now) || !row.CapturedAt.Before(row.Anchor.Add(m5RangeStep)) {
		return false
	}
	for _, signal := range []aistrat.ClassifierResearchSignal{obs.Reference, obs.Candidate} {
		if !signal.BarClosedAt.Equal(row.Anchor) || !fillNumber(signal.Score) || signal.Score < 0 || signal.Score > 1 ||
			(signal.Action != "BUY" && signal.Action != "SELL" && signal.Action != "HOLD") {
			return false
		}
	}
	return m5RangeInputID([]aistrat.BarRecord{{Ticker: row.Ticker, Bar: obs.Bar}}) == row.AnchorSHA256
}

func (j *classifierJournal) publications(day time.Time, ticker string, visit func(string, classifierPublication, string) error) error {
	dir := j.directory(day, ticker)
	fd, err := os.Open(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer fd.Close()
	entries, err := fd.ReadDir(73)
	if err != nil && err != io.EOF {
		return err
	}
	if len(entries) > 72 {
		return fmt.Errorf("too many classifier journal files")
	}
	for _, item := range entries {
		name := item.Name()
		if len(name) != 9 || !strings.HasSuffix(name, ".json") {
			continue
		}
		path := filepath.Join(dir, name)
		raw, err := researchstore.ReadFile(path, 64<<10)
		var row classifierPublication
		if err != nil || decisionStrictJSON(raw, &row) != nil || !j.valid(row, day, j.clock()) || row.Ticker != ticker ||
			row.Anchor.In(risk.MSK).Format("1504")+".json" != name {
			return fmt.Errorf("invalid recorded classifier comparison")
		}
		if err := visit(path, row, researchstore.Hash(raw)); err != nil {
			return err
		}
	}
	return nil
}

func (j *classifierJournal) settle(input m5RangeInput, day time.Time) error {
	return j.publications(day, input.ticker, func(path string, row classifierPublication, id string) error {
		target := row.Anchor.Add(classifierHorizon)
		if input.observedAt.Before(target) || input.lastBegin.Add(m5RangeStep).Before(target) {
			return nil
		}
		anchor, ok := m5RangeBars(input, row.Anchor.Add(-m5RangeStep), 1)
		end, closed := m5RangeBars(input, target.Add(-m5RangeStep), 1)
		if !ok {
			return nil
		}
		result := classifierOutcome{Schema: classifierOutcomeSchema, PublicationSHA256: id, MarketReceipt: input.receipt,
			ObservedAt: input.observedAt.UTC()}
		if m5RangeInputID(anchor) != row.AnchorSHA256 {
			result.Issue = "anchor_corrected"
		} else {
			if !closed || end[0].Bar.Volume <= 0 {
				return nil
			}
			result.TargetClose = end[0].Bar.Close
		}
		history, err := readClassifierOutcomeHistory(path, row, id)
		if err != nil {
			return err
		}
		if len(history) == 0 {
			return writeJSONAtomic(path+".outcome", result)
		}
		if !result.revises(history[len(history)-1]) {
			return nil
		}
		raw, err := json.Marshal(append(history[1:], result))
		if err != nil {
			return err
		}
		if len(raw) > classifierOutcomeLimit {
			return fmt.Errorf("classifier outcome revision history is too large")
		}
		// Keep the first observation immutable. A complete atomic replacement
		// gives readers either the old or the new history for subsequent cutoffs.
		return durablefile.Write(path+".revisions", raw, 0600)
	})
}

func (o classifierOutcome) revises(previous classifierOutcome) bool {
	return previous.Issue == "" && o.ObservedAt.After(previous.ObservedAt) && o.MarketReceipt != previous.MarketReceipt &&
		(o.Issue != "" || o.TargetClose != previous.TargetClose)
}

func (o classifierOutcome) validFor(row classifierPublication, id string) bool {
	if o.Schema != classifierOutcomeSchema || o.PublicationSHA256 != id || !decisionValidHash(o.MarketReceipt) ||
		o.ObservedAt.Before(row.Anchor.Add(classifierHorizon)) {
		return false
	}
	if o.Issue == "anchor_corrected" {
		return o.TargetClose == 0
	}
	return o.Issue == "" && o.TargetClose > 0 && fillNumber(100*(o.TargetClose/row.Observation.Bar.Close-1))
}

func readClassifierOutcomeHistory(path string, row classifierPublication, id string) ([]classifierOutcome, error) {
	raw, err := researchstore.ReadFile(path+".outcome", classifierOutcomeLimit)
	if os.IsNotExist(err) {
		return nil, nil
	}
	var first classifierOutcome
	if err != nil || decisionStrictJSON(raw, &first) != nil || !first.validFor(row, id) {
		return nil, fmt.Errorf("invalid classifier journal outcome")
	}
	history := []classifierOutcome{first}
	raw, err = researchstore.ReadFile(path+".revisions", classifierOutcomeLimit)
	if os.IsNotExist(err) {
		return history, nil
	}
	var revisions []classifierOutcome
	if err != nil || decisionStrictJSON(raw, &revisions) != nil || len(revisions) == 0 {
		return nil, fmt.Errorf("invalid classifier journal revisions")
	}
	for _, revision := range revisions {
		if !revision.validFor(row, id) || !revision.revises(history[len(history)-1]) {
			return nil, fmt.Errorf("invalid classifier journal revision")
		}
		revision.targetRevised = revision.Issue == ""
		history = append(history, revision)
	}
	return history, nil
}
