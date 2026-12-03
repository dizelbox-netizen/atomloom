package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"tradertip/internal/risk"
)

type entryQuotaState struct {
	Version     int       `json:"version"`
	Day         string    `json:"day"`
	Count       int       `json:"count"`
	Unknown     bool      `json:"unknown,omitempty"`
	Attempts    int       `json:"attempts"`
	LastAttempt time.Time `json:"lastAttempt,omitempty"`
}

// Historical checkpoints can lack a counter. Keep the available counter and
// positions for reconciliation, but never turn the missing value into a grant.
func (s *entryQuotaState) UnmarshalJSON(raw []byte) error {
	type quota entryQuotaState
	var fields struct {
		quota
		Count    *int `json:"count"`
		Attempts *int `json:"attempts"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&fields); err != nil {
		return err
	}
	result := entryQuotaState(fields.quota)
	if fields.Count != nil {
		result.Count = *fields.Count
	}
	if fields.Attempts != nil {
		result.Attempts = *fields.Attempts
	}
	result.Unknown = result.Unknown || fields.Count == nil || fields.Attempts == nil
	*s = result
	return nil
}

// Caller holds e.mu. A backward clock adjustment must not grant another quota.
func (e *Engine) advanceEntryDayLocked(now time.Time) {
	day := now.In(risk.MSK).Format("2006-01-02")
	if e.entryCountDay == "" || day > e.entryCountDay {
		e.entryCountDay, e.entryCount, e.entryCountUnknown = day, 0, false
		e.entryAttempts = 0
	}
}

func (e *Engine) entryCountSnapshot() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.entryCount
}

// Legacy checkpoints cannot prove the remaining budget. Hold today's entries;
// the next MSK day may start fresh. Unresolved submissions have a separate,
// persistent accounting hold and never expire through this day rollover.
func (e *Engine) restoreEntryQuotaLocked(st *entryQuotaState, now time.Time) {
	if st == nil {
		e.entryCountDay = now.In(risk.MSK).Format("2006-01-02")
		e.entryCount, e.entryCountUnknown = 0, true
		return
	}
	day, err := time.Parse("2006-01-02", st.Day)
	if err != nil || day.Format("2006-01-02") != st.Day || st.Version != 1 || st.Count < 0 || st.Attempts < 0 || (st.Attempts > 0 && st.LastAttempt.IsZero()) {
		e.accountingHaltLocked("*", "invalid daily entry quota checkpoint")
		return
	}
	e.entryCountDay, e.entryCount, e.entryCountUnknown = st.Day, st.Count, st.Unknown
	e.entryAttempts, e.lastEntryAttempt = st.Attempts, st.LastAttempt
	e.advanceEntryDayLocked(now)
}

// The dashboard reads this predicate without advancing the day or resetting counters.
func (e *Engine) entryHistoryUnknownLocked(now time.Time) bool {
	day := now.In(risk.MSK).Format("2006-01-02")
	return e.entryCountDay > day || e.entryCountDay == day && e.entryCountUnknown
}

func (e *Engine) entryQuotaHoldLocked(now time.Time) bool {
	limited := e.cfg.MaxEntriesDay > 0 || e.cfg.MaxEntryAttemptsDay > 0 || e.cfg.MinEntryInterval > 0
	return limited && e.entryHistoryUnknownLocked(now)
}

// Caller holds e.mu. A rejection still spends a request; otherwise repeated
// rejected entries could overload the broker without consuming any daily quota.
func (e *Engine) entryAttemptBlockedLocked(now time.Time) error {
	e.advanceEntryDayLocked(now)
	if e.cfg.MaxEntryAttemptsDay <= 0 && e.cfg.MinEntryInterval <= 0 {
		return nil
	}
	if e.entryHistoryUnknownLocked(now) {
		return fmt.Errorf("entry attempt history is unknown")
	}
	if e.cfg.MaxEntryAttemptsDay > 0 && e.entryAttempts >= e.cfg.MaxEntryAttemptsDay {
		return fmt.Errorf("daily entry attempt limit exhausted")
	}
	if e.cfg.MinEntryInterval > 0 && !e.lastEntryAttempt.IsZero() && now.Sub(e.lastEntryAttempt) < e.cfg.MinEntryInterval {
		return fmt.Errorf("minimum interval between entry attempts has not elapsed")
	}
	return nil
}

// Caller holds orderMu. Persist the budget BEFORE any broker effect. A crash
// between this checkpoint and the intent may waste one slot, never add a slot.
func (e *Engine) reserveEntryAttempt(now time.Time) error {
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	e.mu.Lock()
	if err := e.entryAttemptBlockedLocked(now); err != nil {
		e.mu.Unlock()
		return err
	}
	e.entryAttempts++
	e.lastEntryAttempt = now
	e.mu.Unlock()
	return e.saveStateSerial()
}
