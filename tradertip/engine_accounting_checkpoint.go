package main

// A second durable copy of already latched independent restrictions. This is
// not an event history, a broker attestation or permission to clear a hold.
import (
	"encoding/json"
	"fmt"
	"strings"
)

type accountingSafetyState struct {
	Version   int               `json:"version"`
	Issues    map[string]string `json:"issues"`
	Uncertain map[string]bool   `json:"uncertain"`
	// Sequence of a typed original quantity-resolution event. This is an audit
	// marker, never a standalone permission supplied by a checkpoint writer.
	QuantityResolutions   map[string]int `json:"quantityResolutions,omitempty"`
	AdaptiveResolution    int            `json:"adaptiveAttributionResolution,omitempty"`
	StartupReadResolution int            `json:"startupReadResolution,omitempty"`
}

func validateAccountingSafetyState(s *accountingSafetyState) error {
	if s == nil {
		return nil // legacy absence is not evidence of a complete hold history
	}
	bad := func() error { return fmt.Errorf("independent accounting restrictions are invalid or over budget") }
	if s.Version != 1 || s.Issues == nil || s.Uncertain == nil || len(s.Issues) > 10000 || len(s.Uncertain) > 10000 {
		return bad()
	}
	for ticker, reason := range s.Issues {
		if strings.TrimSpace(ticker) == "" || len(ticker) > 128 || strings.TrimSpace(reason) == "" || len(reason) > 8192 {
			return bad()
		}
	}
	for ticker, uncertain := range s.Uncertain {
		if !uncertain || s.Issues[ticker] == "" {
			return bad()
		}
	}
	if len(s.QuantityResolutions) > 10000 {
		return bad()
	}
	for ticker, seq := range s.QuantityResolutions {
		if seq <= 0 || seq > maxAccountingOriginalRecords || s.Issues[ticker] == "" {
			return bad()
		}
	}
	if s.AdaptiveResolution != 0 && s.AdaptiveResolution != 2 {
		return bad()
	}
	if n := s.StartupReadResolution; n != 0 && (s.AdaptiveResolution != 2 || n < 4 || n > maxAccountingOriginalRecords) {
		return bad()
	}
	raw, err := json.Marshal(s)
	if err != nil || len(raw) > 4<<20 {
		return bad()
	}
	return nil
}

// A writer/cache operation is not an owner-authorized reconciliation. Preserve
// any restriction already acknowledged by the existing checkpoint, including
// when another saved version is newer than the caller's cached payload.
func checkAccountingSafetyNotWeakened(previous, next *accountingSafetyState) error {
	if previous == nil {
		return nil
	}
	bad := func() error { return fmt.Errorf("cannot weaken checkpointed independent accounting restrictions") }
	for ticker := range previous.Issues {
		if next == nil || next.Issues[ticker] == "" {
			return bad()
		}
	}
	for ticker := range previous.Uncertain {
		if next == nil || !next.Uncertain[ticker] {
			return bad()
		}
	}
	for ticker, seq := range previous.QuantityResolutions {
		if next == nil || next.QuantityResolutions[ticker] < seq {
			return bad()
		}
	}
	if previous.AdaptiveResolution != 0 && (next == nil || next.AdaptiveResolution != previous.AdaptiveResolution) {
		return bad()
	}
	if previous.StartupReadResolution != 0 && (next == nil || next.StartupReadResolution != previous.StartupReadResolution) {
		return bad()
	}
	return nil
}

// Caller holds e.mu through serialization/commit of the corresponding engine
// checkpoint. Captured maps are detached; no source timestamps are invented.
func (e *Engine) accountingSafetyCheckpointLocked() (*accountingSafetyState, error) {
	s := &accountingSafetyState{Version: 1, Issues: map[string]string{}, Uncertain: map[string]bool{}}
	for ticker, reason := range e.accountingIssues {
		s.Issues[ticker] = reason
	}
	for ticker, uncertain := range e.uncertainTickers {
		if uncertain {
			s.Uncertain[ticker] = true
		}
	}
	if j := e.accountingOriginal; j != nil {
		if len(j.state.QuantityResolutions) > 0 {
			s.QuantityResolutions = copyQuantityResolutions(j.state.QuantityResolutions)
		}
		s.AdaptiveResolution = j.state.AdaptiveResolution
		s.StartupReadResolution = j.state.StartupReadResolution
	}
	if err := validateAccountingSafetyState(s); err != nil {
		return nil, err
	}
	return s, nil
}

// Restore is a monotone union. A stale/empty checkpoint cannot clear a later
// sidecar or in-memory incident, and financial-only holds do not acquire a
// fabricated uncertain-order flag. Caller owns e.mu.
func (e *Engine) restoreAccountingSafetyLocked(st *engineStateJSON) error {
	if st == nil || st.AccountingSafety == nil {
		return nil
	}
	s := st.AccountingSafety
	if err := validateAccountingSafetyState(s); err != nil {
		e.uncertainExecutionLocked("*", "invalid independent restrictions checkpoint")
		return err
	}
	if e.accountingIssues == nil {
		e.accountingIssues = map[string]string{}
	}
	if e.uncertainTickers == nil {
		e.uncertainTickers = map[string]bool{}
	}
	startupResolved := startupReadResolutionSupersedesCheckpoint(e.accountingOriginal, st)
	for ticker, reason := range s.Issues {
		if ticker == "*" && startupResolved {
			continue
		}
		if ticker == "*" && reason == adaptiveReviewReason && e.adaptiveAttributionReady &&
			adaptiveResolutionSupersedesCheckpoint(e.accountingOriginal, st) {
			continue
		}
		if e.accountingIssues[ticker] == "" {
			e.accountingIssues[ticker] = reason
		}
	}
	for ticker := range s.Uncertain {
		if ticker == "*" && startupResolved {
			continue
		}
		// A stale checkpoint cannot resurrect an already reconciled heuristic
		// incident. Its exact original prefix/state must first be established.
		if e.quantityResolutionSupersedesCheckpointLocked(st, ticker) {
			continue
		}
		e.uncertainTickers[ticker] = true
	}
	return nil
}
