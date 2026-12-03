package main

import (
	"context"
	"fmt"
)

// A separate versioned execution restriction. It does not change the native
// accounting contract or financial limits. Older strict readers refuse this
// new section rather than silently discard manual confirmation.
type executionControlState struct {
	Version int  `json:"version"`
	Manual  bool `json:"manualConfirmationRequired"`
}

func validateExecutionControlState(state *executionControlState) error {
	if state != nil && state.Version != 1 {
		return fmt.Errorf("unsupported execution control checkpoint")
	}
	return nil
}

func checkExecutionControlChange(previous, next *executionControlState, ownerRelease bool) error {
	if err := validateExecutionControlState(next); err != nil {
		return err
	}
	if previous != nil && (next == nil || previous.Manual && !next.Manual && !ownerRelease) {
		return fmt.Errorf("execution confirmation restriction cannot be dropped by a checkpoint writer")
	}
	return nil
}

// Requests are serialized independently of orderMu, so an owner can revoke an
// automatic request while the adapter waits before its final local guard. The
// success acknowledgement follows the durable checkpoint. Failed writes keep
// manual confirmation enabled and never acknowledge an automatic resumption.
func (e *Engine) SetManualContext(parent context.Context, manual bool) (result error) {
	var observation *completedExecutionControlObservation
	defer func() {
		if observation == nil {
			observation = e.captureExecutionControl(manual, result)
		}
		e.observeExecutionControl(observation)
	}()
	ctx, cancel, err := engineOperationContext(parent)
	if err != nil {
		return err
	}
	defer cancel()
	if err := e.manualControlMu.LockContext(ctx); err != nil {
		return err
	}
	defer e.manualControlMu.Unlock()
	// Capture an admitted result before another owner command changes the mode.
	// This observer does not authorize execution or participate in the commit.
	defer func() { observation = e.captureExecutionControl(manual, result) }()
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	e.mu.Lock()
	if manual {
		e.manual = true
	}
	e.mu.Unlock()
	if err := e.saveStateSerialWithControl(!manual); err != nil {
		e.mu.Lock()
		e.manual = true
		e.mu.Unlock()
		return fmt.Errorf("execution mode was not durably saved; manual confirmation retained")
	}
	e.mu.Lock()
	e.manual = manual
	e.mu.Unlock()
	return nil
}

// Default/profile values do not erase a saved owner restriction. The existing
// explicit --execute option remains an owner-controlled startup override.
func applyStartupExecutionMode(ctx context.Context, engine *Engine, mode string, originalCLI bool) error {
	if !originalCLI {
		return nil
	}
	if engine == nil {
		return fmt.Errorf("explicit --execute must be auto or manual")
	}
	if err := validateStartupExecutionMode(mode); err != nil {
		return err
	}
	return engine.SetManualContext(ctx, mode == "manual")
}

func validateStartupExecutionMode(mode string) error {
	if mode != "auto" && mode != "manual" {
		return fmt.Errorf("--execute must be auto or manual")
	}
	return nil
}

// Caller holds mu. This only gates the automatic path; explicit owner orders
// and confirmations retain their existing risk/preflight checks. A current
// bounded protection or urgent reduction remains eligible for those checks.
func (e *Engine) checkAutomaticManualControlLocked(action Action, held int) error {
	if action.automaticExecution && e.manual && !automaticRiskReduction(action, held) {
		return fmt.Errorf("automatic execution requires owner confirmation in manual mode")
	}
	return nil
}
