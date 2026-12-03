package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"reflect"
	"sort"
	"strings"
	"time"

	"tradertip/internal/trades"
)

// Version 3 uses the original decision time for weekday when captured.
// Outcome aggregates remain excluded from neural inputs.
const featureSchemaVersion = 3

// Admission rules are versioned independently of the input vector. Broker
// reported costs are necessary, but not proof of completed operation settlement.
// Version 5 also requires complete lifecycle cash and native execution sources.
const legacyTrainingPolicyVersion = 4
const trainingPolicyVersion = 5
const CurrentTrainingPolicyVersion = trainingPolicyVersion

// TrainingReport accounts for every supplied record, including rejected ones.
// Eligibility is data hygiene, not independent approval to trade a model.
type TrainingReport struct {
	InputRecords  int            `json:"inputRecords"`
	Accepted      int            `json:"accepted"`
	Excluded      map[string]int `json:"excluded"`
	DatasetSHA256 string         `json:"datasetSHA256"`
}

func (r TrainingReport) clone() TrainingReport {
	r.Excluded = cloneCounts(r.Excluded)
	return r
}

func cloneCounts(src map[string]int) map[string]int {
	dst := make(map[string]int, len(src))
	for k, n := range src {
		dst[k] = n
	}
	return dst
}

// FeaturesFromTrade is the single mapping used by online and batch learning.
// The engine records an entry snapshot; features are never rebuilt from current
// market data or from outcomes available only at position close.
func FeaturesFromTrade(t trades.Trade) Features {
	f := Features{Ticker: t.Ticker, Regime: t.Regime, Ind: t.Ind, Vol: t.Vol, IsShort: t.IsShort,
		Rvol: t.EntryRvol, DropPct: t.EntryDrop,
		TrendOK: t.EntryTrendOK, HTFOK: t.EntryHTFOK, HTFDown: t.EntryHTFDown,
		GatePeak: float64(t.EntryGatePeak), GateKnife: float64(t.EntryGateKnife), GateWall: float64(t.EntryGateWall),
		Strats: t.EntryStrats}
	if entry := trades.DecisionTime(t); !entry.IsZero() {
		f.Weekday = entry.In(time.FixedZone("MSK", 3*60*60)).Weekday()
	}
	return f
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func finiteFeatures(f Features) bool {
	for _, v := range []float64{f.Vol, f.Rvol, f.DropPct, f.GatePeak, f.GateKnife, f.GateWall} {
		if !finite(v) {
			return false
		}
	}
	for _, values := range [][]float64{f.Ind, f.Strats} {
		for _, v := range values {
			if !finite(v) {
				return false
			}
		}
	}
	return true
}

func trainingExclusion(t trades.Trade, asOf time.Time) string {
	switch {
	case t.AccountingIssue != "":
		return "accounting_issue"
	case strings.TrimSpace(t.ID) == "" || strings.TrimSpace(t.Ticker) == "":
		return "missing_identity"
	case !finite(t.PnL) || !finite(t.PnLPct) || !finite(t.Commission) || t.Commission < 0 || !finite(t.EntryPrice) || !finite(t.ExitPrice):
		return "invalid_outcome"
	case t.CommissionSource != "broker":
		return "unconfirmed_commission"
	case (t.PnL > 0 && t.PnLPct < 0) || (t.PnL < 0 && t.PnLPct > 0):
		return "invalid_outcome"
	case t.ContextSource != "snapshot":
		return "missing_entry_snapshot"
	}
	entry, entryErr := time.Parse(time.RFC3339Nano, t.EntryTime)
	exit, exitErr := time.Parse(time.RFC3339Nano, t.ExitTime)
	if entryErr != nil || exitErr != nil || exit.Before(entry) {
		return "invalid_time"
	}
	if exit.After(asOf) {
		return "outcome_not_available"
	}
	if len(t.Ind) != nInd || len(t.EntryStrats) != nStrats {
		return "incomplete_features"
	}
	f := FeaturesFromTrade(t)
	if !finiteFeatures(f) || f.Vol < 0 || f.Rvol < 0 || f.GatePeak < 0 || f.GateKnife < 0 || f.GateWall < 0 {
		return "invalid_features"
	}
	if reason := trades.LearningOutcomeExclusion(t, asOf); reason != "" {
		return reason
	}
	if reason := trades.ContextLearningExclusion(t); reason != "" {
		return reason
	}
	if _, err := json.Marshal(t); err != nil {
		return "invalid_record"
	}
	return ""
}

func copyTrade(t trades.Trade) trades.Trade { return trades.CopyTrade(t) }

func datasetDigest(list []trades.Trade) string {
	data, _ := json.Marshal(list) // validated finite records, stable struct field order
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// PrepareTrainingOutcomes exposes current deterministic admission for offline
// source reconciliation. It neither trains a network nor installs a model.
// Returned records own their nested evidence; old policies are not upgraded.
func PrepareTrainingOutcomes(list []trades.Trade, asOf time.Time) ([]trades.Trade, TrainingReport) {
	return prepareDataset(list, asOf)
}

func prepareDataset(list []trades.Trade, asOf time.Time) ([]trades.Trade, TrainingReport) {
	report := TrainingReport{InputRecords: len(list), Excluded: map[string]int{}}
	financial, _ := trades.PrepareLearningOutcomes(list, asOf)
	financialIDs := map[string]bool{}
	for _, tr := range financial {
		financialIDs[tr.ID] = true
	}
	first := map[string]trades.Trade{}
	conflicts := map[string]bool{}
	for _, tr := range list {
		if exit, err := time.Parse(time.RFC3339Nano, tr.ExitTime); err == nil && !asOf.IsZero() && exit.After(asOf) {
			continue
		}
		if tr.ID == "" {
			continue
		}
		if old, ok := first[tr.ID]; ok && !reflect.DeepEqual(old, tr) {
			conflicts[tr.ID] = true
		}
		first[tr.ID] = tr
	}
	accepted := make([]trades.Trade, 0, len(list))
	seen := map[string]bool{}
	for _, tr := range list {
		if exit, err := time.Parse(time.RFC3339Nano, tr.ExitTime); err == nil && !asOf.IsZero() && exit.After(asOf) {
			report.Excluded["outcome_not_available"]++
			continue
		}
		reason := trainingExclusion(tr, asOf)
		if conflicts[tr.ID] {
			reason = "conflicting_identity"
		} else if reason == "" && !financialIDs[tr.ID] {
			reason = "conflicting_execution_source"
		} else if reason == "" && seen[tr.ID] {
			reason = "duplicate"
		}
		if reason != "" {
			report.Excluded[reason]++
			continue
		}
		seen[tr.ID] = true
		accepted = append(accepted, copyTrade(tr))
	}
	// Labels become available on exit. Ties have a stable identity order; input
	// file order cannot change the result of a complete rebuild.
	sort.Slice(accepted, func(i, j int) bool {
		a, _ := time.Parse(time.RFC3339Nano, accepted[i].ExitTime)
		b, _ := time.Parse(time.RFC3339Nano, accepted[j].ExitTime)
		if !a.Equal(b) {
			return a.Before(b)
		}
		return accepted[i].ID < accepted[j].ID
	})
	report.Accepted = len(accepted)
	report.DatasetSHA256 = datasetDigest(accepted)
	return accepted, report
}
