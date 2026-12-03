package trades

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"reflect"
	"sort"
	"strings"
	"time"
)

// Financial admission is necessary data hygiene, not proof of settlement or
// independent validation of a trading strategy. Feature models add their own
// stricter entry-snapshot rules on top of this contract.
const LegacyLearningPolicyVersion = 1
const LearningPolicyVersion = 2

func LearningOutcomeExclusion(t Trade, asOf time.Time) string {
	return LearningOutcomeExclusionVersion(t, asOf, LearningPolicyVersion)
}

// Version 1 is available only for explicit historical reproduction. New
// adaptive decisions use version 2 and cannot infer executions from labels.
func LearningOutcomeExclusionVersion(t Trade, asOf time.Time, version int) string {
	if version != LearningPolicyVersion && version != LegacyLearningPolicyVersion {
		return "unsupported_outcome_policy"
	}
	if version == LearningPolicyVersion {
		t = CopyTrade(t) // Normalize omitted empty feature slices, as persistence does.
	}
	if strings.TrimSpace(t.AccountingIssue) != "" {
		return "accounting_issue"
	}
	if strings.TrimSpace(t.ID) == "" || strings.TrimSpace(t.Ticker) == "" {
		return "missing_identity"
	}
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	if t.Qty <= 0 || !finite(t.EntryPrice) || !finite(t.ExitPrice) || t.EntryPrice <= 0 || t.ExitPrice <= 0 ||
		!finite(t.PnL) || !finite(t.PnLPct) || !finite(t.Commission) || t.Commission < 0 || !finite(t.RMultiple) ||
		t.Win != (t.PnL > 0) ||
		(t.PnL > 0 && t.PnLPct < 0) || (t.PnL < 0 && t.PnLPct > 0) {
		return "invalid_outcome"
	}
	if t.CommissionSource != "broker" {
		return "unconfirmed_commission"
	}
	exit, err := time.Parse(time.RFC3339Nano, t.ExitTime)
	if err != nil || asOf.IsZero() {
		return "invalid_time"
	}
	if exit.After(asOf) {
		return "outcome_not_available"
	}
	if version == LearningPolicyVersion || t.CashFlow != nil || t.PnLPctBasis != "" {
		if VerifyLifecycleCash(t, asOf) != nil {
			return "unverified_lifecycle_cash"
		}
	}
	if version == LearningPolicyVersion && (t.CashFlow.Events == 0 || t.CashFlow.NativeEvents != t.CashFlow.Events) {
		return "unattributed_execution"
	}
	if t.EntryTime != "" {
		entry, err := time.Parse(time.RFC3339Nano, t.EntryTime)
		if err != nil || exit.Before(entry) {
			return "invalid_time"
		}
	}
	if version == LearningPolicyVersion {
		entry, entryErr := time.Parse(time.RFC3339Nano, t.EntryTime)
		first, firstErr := time.Parse(time.RFC3339Nano, t.CashFlow.FirstAt)
		last, lastErr := time.Parse(time.RFC3339Nano, t.CashFlow.LastAt)
		if entryErr != nil || firstErr != nil || lastErr != nil || !entry.Equal(first) || !exit.Equal(last) {
			return "execution_time_mismatch"
		}
	}
	if t.EntryDecisionIssue != "" || ValidateRecordedDecision(t) != nil {
		return "invalid_entry_decision"
	}
	if _, err := json.Marshal(t); err != nil {
		return "invalid_record"
	}
	return ""
}

type LearningAdmission struct {
	PolicyVersion int            `json:"policyVersion"`
	InputRecords  int            `json:"inputRecords"`
	Accepted      int            `json:"accepted"`
	Excluded      map[string]int `json:"excluded"`
	DatasetSHA256 string         `json:"datasetSHA256"`
}

func CopyTrade(t Trade) Trade {
	t.CashFlow = CopyLifecycleCash(t.CashFlow)
	t.InitialRisk = CopyInitialRisk(t.InitialRisk)
	t.EntryDecision = CopyEntryDecision(t.EntryDecision)
	t.Ind = append([]float64(nil), t.Ind...)
	t.EntryStrats = append([]float64(nil), t.EntryStrats...)
	return t
}

// SameLearningRecord compares the complete persisted record, never hidden
// time.Location/monotonic fields or omitted empty slices. Marshal failures
// cannot establish an identical source. Financial eligibility is separate.
func SameLearningRecord(a, b Trade) bool {
	x, err := json.Marshal(CopyTrade(a))
	if err != nil {
		return false
	}
	y, err := json.Marshal(CopyTrade(b))
	return err == nil && bytes.Equal(x, y)
}

// Reject every member of a conflicting identity group before counting any
// outcome. Stable exit/ID ordering makes a history reload reproducible.
func PrepareLearningOutcomes(list []Trade, asOf time.Time) ([]Trade, LearningAdmission) {
	return PrepareLearningOutcomesVersion(list, asOf, LearningPolicyVersion)
}

func PrepareLearningOutcomesVersion(list []Trade, asOf time.Time, version int) ([]Trade, LearningAdmission) {
	r := LearningAdmission{PolicyVersion: version, InputRecords: len(list), Excluded: map[string]int{}}
	// A future outcome cannot change which past records conflict, even if its
	// ID is identical. Legacy replay preserves the original policy exactly.
	available := func(t Trade) bool {
		exit, err := time.Parse(time.RFC3339Nano, t.ExitTime)
		return version != LearningPolicyVersion || asOf.IsZero() || err != nil || !exit.After(asOf)
	}
	first := map[string]Trade{}
	conflicts := map[string]bool{}
	sourceIDs, conflictingSources := map[string]string{}, map[string]bool{}
	for _, t := range list {
		if !available(t) {
			continue
		}
		if version == LearningPolicyVersion && t.CashFlow != nil && t.CashFlow.Digest != "" && t.ID != "" {
			key := t.CashFlow.Digest
			if id, ok := sourceIDs[key]; ok && id != t.ID {
				conflictingSources[key] = true
			}
			sourceIDs[key] = t.ID
		}
		if t.ID != "" {
			if old, ok := first[t.ID]; ok {
				same := SameLearningRecord(old, t)
				if version == LegacyLearningPolicyVersion {
					same = reflect.DeepEqual(CopyTrade(old), CopyTrade(t))
				}
				if !same {
					conflicts[t.ID] = true
				}
			}
			first[t.ID] = t
		}
	}
	seen := map[string]bool{}
	accepted := make([]Trade, 0, len(list))
	for _, t := range list {
		if !available(t) {
			r.Excluded["outcome_not_available"]++
			continue
		}
		reason := LearningOutcomeExclusionVersion(t, asOf, version)
		if conflicts[t.ID] {
			reason = "conflicting_identity"
		} else if t.CashFlow != nil && conflictingSources[t.CashFlow.Digest] {
			reason = "conflicting_execution_source"
		} else if reason == "" && seen[t.ID] {
			reason = "duplicate"
		}
		if reason != "" {
			r.Excluded[reason]++
			continue
		}
		seen[t.ID] = true
		accepted = append(accepted, CopyTrade(t))
	}
	sort.Slice(accepted, func(i, j int) bool {
		a, _ := time.Parse(time.RFC3339Nano, accepted[i].ExitTime)
		b, _ := time.Parse(time.RFC3339Nano, accepted[j].ExitTime)
		if !a.Equal(b) {
			return a.Before(b)
		}
		return accepted[i].ID < accepted[j].ID
	})
	b, _ := json.Marshal(accepted)
	sum := sha256.Sum256(b)
	r.DatasetSHA256 = hex.EncodeToString(sum[:])
	r.Accepted = len(accepted)
	return accepted, r
}
