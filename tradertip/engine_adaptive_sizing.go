package main

import (
	"fmt"
	"strings"
	"time"

	"tradertip/internal/adaptation"
)

// This receipt covers exactly the native adaptive multiplication. Model,
// Kelly, liquidity, lot and subsequent repricing are separate sizing steps.
// Neither a receipt nor its replay grants execution authority.
type adaptiveSizingRead struct {
	Source                             *adaptiveSourceRef `json:",omitempty"`
	SourceIssue                        string             `json:",omitempty"`
	Kelly                              *kellySizingRead   `json:",omitempty"`
	Schema                             string
	StartedAt, CapturedAt, CompletedAt time.Time
	Mode, State                        string
	Required                           bool
	Before, After                      int
	Scale                              float64
	Issue                              string `json:",omitempty"`
}

type adaptiveSizingResult struct {
	scale float64
	read  *adaptiveSizingRead
	limit *adaptiveOrderLimit
}

func (e *Engine) adaptiveSizeObserved(shares int, capture bool) (int, adaptiveSizingResult) {
	source := e.adaptiveSource()
	if !capture {
		scale := 1.0
		if source != nil {
			scale = source.scale()
		}
		if scale < 1 {
			shares = int(float64(shares) * scale)
		}
		return shares, adaptiveSizingResult{scale: scale}
	}
	r := &adaptiveSizingRead{Schema: "native-adaptive-sizing-v1", StartedAt: time.Now(), Mode: "DISABLED", Before: shares, Scale: 1}
	e.mu.Lock()
	r.Required = e.adaptiveRequired
	e.mu.Unlock()
	if source == nil {
		r.CapturedAt = time.Now()
		if r.Required {
			r.Mode, r.Issue = "UNAVAILABLE", "required_source_missing"
		}
	} else {
		// Same native read and lock as scale(); snapshot copies share that lock.
		source.mu.Lock()
		r.Source, r.SourceIssue = source.consumedSourceReferenceLocked()
		r.Mode, r.Scale = "CAPTURED", source.scaleLocked()
		cfg, state, history, err := source.snapshotInputLocked()
		r.CapturedAt = time.Now()
		source.mu.Unlock()
		if err == nil {
			var frozen *adaptation.Snapshot
			frozen, err = finishAdaptiveSnapshot(cfg, state, history, r.CapturedAt)
			if err == nil {
				r.State = string(frozen.Artifact())
			}
		}
		if err != nil {
			r.Issue = "original_adaptive_state_unavailable"
		}
	}
	if r.Scale < 1 {
		shares = int(float64(shares) * r.Scale)
	}
	r.After, r.CompletedAt = shares, time.Now()
	return shares, adaptiveSizingResult{scale: r.Scale, read: r}
}

func verifyAdaptiveSizingRead(r *adaptiveSizingRead, notBefore, notAfter time.Time, configured, required bool, originalRule string) error {
	if r == nil || r.Schema != "native-adaptive-sizing-v1" && r.Schema != adaptiveKellySizingSchema || r.Issue != "" || r.Before < 0 || r.After < 0 ||
		r.StartedAt.IsZero() || r.StartedAt.Before(notBefore) || r.CapturedAt.Before(r.StartedAt) || r.CompletedAt.Before(r.CapturedAt) || r.CompletedAt.After(notAfter) || r.Required != required {
		return fmt.Errorf("original adaptive sizing read missing, invalid or reordered")
	}
	scale := 1.0
	if configured {
		if r.Mode != "CAPTURED" {
			return fmt.Errorf("configured adaptive sizing source unavailable")
		}
		view, err := adaptation.Parse([]byte(r.State))
		if err != nil {
			return err
		}
		_, scale, err = view.ReadNative("", r.CapturedAt)
		if err != nil {
			return err
		}
		rule, err := view.RuleDefinition()
		if err != nil || rule.ID() != originalRule {
			return fmt.Errorf("adaptive sizing rules differ from original decision")
		}
	} else if r.Mode != "DISABLED" || r.State != "" || required || originalRule != "" {
		return fmt.Errorf("adaptive sizing incorrectly declared disabled")
	}
	after := r.Before
	if scale < 1 {
		after = int(float64(after) * scale)
	}
	if r.Scale != scale || r.After != after {
		return fmt.Errorf("adaptive sizing multiplication differs from original native inputs")
	}
	return nil
}

func (c *decisionCycleAudit) adaptiveSizing(index int, a Action, r *adaptiveSizingRead) {
	if c != nil {
		_ = c.journal.write(decisionAuditRecord{Cycle: c.id, Stage: "adaptive_sizing", ActionIndex: index, Actions: []Action{a}, AdaptiveSizing: r})
	}
}

func runtimeOutcomeRequiresSizing(a Action, held int, outcome string) bool {
	if !manualEntry(a, held) {
		return false
	}
	for _, code := range strings.Fields("risk_size_zero position_below_minimum adaptive_cap_below_minimum monte_carlo_audit_unavailable monte_carlo_lot_unavailable risk_cap_zero cash_reserve_zero monte_carlo_binding_unavailable working_order_deduplicated order_rate_limit manual_proposal proposal_unavailable placement_returned_success placement_returned_error insufficient_funds_after_placement") {
		if code == outcome {
			return true
		}
	}
	return strings.HasPrefix(outcome, "monte_carlo_gate:")
}
