package aistrat

import (
	"fmt"
	"time"
)

// Operational archive scheduling only. It is never exchange-calendar evidence
// or permission to submit orders, admit a model or change a financial limit.
type FinalizationPolicy struct {
	Mode            string `json:"mode"`
	QuietSeconds    int    `json:"quiet_seconds"`
	SuccessfulPolls int    `json:"successful_polls"`
}

func (p FinalizationPolicy) Normalized(analysisMinutes int) (FinalizationPolicy, error) {
	if p.Mode == "" {
		p.Mode = "previous_civil_day"
	}
	if p.QuietSeconds == 0 {
		if analysisMinutes < 1 || analysisMinutes > 1440 {
			return p, fmt.Errorf("invalid finalization analysis interval")
		}
		// One configured analysis bar, capped at an hour for coarser modes.
		// This is an operational default, not a measured broker latency bound.
		p.QuietSeconds = min(analysisMinutes, 60) * 60
	}
	if p.SuccessfulPolls == 0 {
		p.SuccessfulPolls = 2
	}
	if p.Mode != "previous_civil_day" && p.Mode != "off" || p.QuietSeconds < 1 || p.QuietSeconds > 86400 || p.SuccessfulPolls < 2 || p.SuccessfulPolls > 1000 {
		return p, fmt.Errorf("invalid finalization policy")
	}
	return p, nil
}

func (p FinalizationPolicy) TargetAt(at time.Time) (time.Time, bool) {
	if at.IsZero() || p.Mode != "previous_civil_day" {
		return time.Time{}, false
	}
	return forecastDate(at).AddDate(0, 0, -1), true
}

type RawDayObservation struct {
	Available bool   `json:"available"`
	Running   bool   `json:"running"`
	Pending   bool   `json:"pending"`
	Epoch     uint64 `json:"recording_epoch"`
	Revision  uint64 `json:"raw_write_revision"`
	Issue     string `json:"issue,omitempty"`
}

// Process-local write fencing, deliberately not a durable data receipt. Only
// eight recently written civil dates are retained; current/yesterday polling
// cannot grow this map indefinitely. Reopening starts a new observation epoch.
func (r *DataRecorder) noteRawDayWriteLocked(at time.Time) {
	if r.rawDayWrites == nil {
		r.rawDayWrites = map[string]uint64{}
	}
	r.rawWriteSequence++
	r.rawDayWrites[at.In(mskZone).Format("2006-01-02")] = r.rawWriteSequence
	for len(r.rawDayWrites) > 8 {
		oldest := "9999-99-99"
		for day := range r.rawDayWrites {
			if day < oldest {
				oldest = day
			}
		}
		delete(r.rawDayWrites, oldest)
	}
}

func (s *AIStrategy) RawDayObservation(day time.Time) RawDayObservation {
	v := RawDayObservation{Issue: "raw_recording_unavailable"}
	if s == nil || s.rec == nil {
		return v
	}
	r := s.rec
	if !r.mu.TryLock() {
		v.Issue = "raw_recording_busy"
		return v
	}
	defer r.mu.Unlock()
	v.Available, v.Running, v.Pending = r.rawRecoveryLoaded, r.running, len(r.pend) > 0
	v.Epoch, v.Revision, v.Issue = r.rawRecordingEpoch, r.rawDayWrites[day.In(mskZone).Format("2006-01-02")], r.rawRecordingIssue
	return v
}

type FinalizationStatus struct {
	Schema                  string             `json:"schema"`
	ReadOnly                bool               `json:"read_only"`
	ExchangeSessionVerified bool               `json:"exchange_session_verified"`
	Policy                  FinalizationPolicy `json:"policy"`
	State                   string             `json:"state"`
	Issue                   string             `json:"issue,omitempty"`
	TargetDay               string             `json:"target_day,omitempty"`
	ArchiveFiles            int                `json:"archive_files,omitempty"`
	SuccessfulPolls         int                `json:"successful_polls"`
	QuietSince              time.Time          `json:"quiet_since,omitempty"`
	NotBefore               time.Time          `json:"not_before,omitempty"`
	ObservedAt              time.Time          `json:"observed_at"`
}

func (s *AIStrategy) SetFinalizationStatus(v FinalizationStatus) {
	v.Schema = "civil-day-research-status-v1"
	v.ReadOnly, v.ExchangeSessionVerified = true, false
	s.finalizationMu.Lock()
	s.finalizationState = v
	s.finalizationMu.Unlock()
}

func (s *AIStrategy) FinalizationStatus() FinalizationStatus {
	s.finalizationMu.RLock()
	v := s.finalizationState
	s.finalizationMu.RUnlock()
	v.ReadOnly, v.ExchangeSessionVerified = true, false
	v.Schema = "civil-day-research-status-v1"
	if v.State == "" {
		v.State = "not_started"
		v.Policy, _ = s.cfg.Finalization.Normalized(s.cfg.AnalysisIntervalMin)
	}
	return v
}
