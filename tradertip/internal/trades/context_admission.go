package trades

// ContextLearningPolicyVersion is independent of financial-outcome admission.
// A source label alone never proves which inputs were present at a decision.
const ContextLearningPolicyVersion = 1

// ContextLearningExclusion establishes local consistency with an original
// versioned decision. It is not broker authentication, freshness validation,
// an independent release certificate or evidence of trading advantage.
// Consumers must additionally validate financial outcomes and feature coverage.
func ContextLearningExclusion(t Trade) string {
	if t.ContextSource != "snapshot" {
		return "missing_entry_snapshot"
	}
	if t.EntryDecisionIssue != "" {
		return "invalid_entry_decision"
	}
	if t.EntryDecision == nil {
		return "missing_entry_decision"
	}
	if ValidateRecordedDecision(t) != nil {
		return "invalid_entry_decision"
	}
	return ""
}

type EntryContextAdmission struct {
	PolicyVersion int            `json:"policyVersion"`
	InputRecords  int            `json:"inputRecords"`
	Accepted      int            `json:"accepted"`
	Excluded      map[string]int `json:"excluded"`
}

// AssessEntryContexts records missing or invalid provenance without changing
// the source records or discarding their financial results.
func AssessEntryContexts(list []Trade) EntryContextAdmission {
	r := EntryContextAdmission{PolicyVersion: ContextLearningPolicyVersion, InputRecords: len(list), Excluded: map[string]int{}}
	for _, t := range list {
		if reason := ContextLearningExclusion(t); reason != "" {
			r.Excluded[reason]++
		} else {
			r.Accepted++
		}
	}
	return r
}
