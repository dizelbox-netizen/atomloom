package main

// The execution gate copies a known safety failure into the existing persistent
// account-wide hold journal. Detaching an analytics provider cannot clear it.
// Existing positions may still be reduced through checkAccountingOrder.
type policyEntryGate interface{ EntryBlockReason() string }

func (e *Engine) HoldNewEntries(reason string) {
	if reason == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.accountingHaltLocked("*", "policy safety hold: "+reason)
}

func (e *Engine) latchPolicyFailure(provider any) string {
	if gate, ok := provider.(policyEntryGate); ok {
		if reason := gate.EntryBlockReason(); reason != "" {
			e.HoldNewEntries(reason)
			return reason
		}
	}
	return ""
}
