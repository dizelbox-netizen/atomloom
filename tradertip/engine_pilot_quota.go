package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"tradertip/internal/risk"
)

type pilotEntryFlags uint16

const (
	pilotContrarian pilotEntryFlags = 1 << iota
	pilotCell
	pilotTrend
	pilotNano
	pilotSideways
	pilotAIConfirm
	pilotShort
	pilotClassified // a fresh proposal can have no pilot flags
)

const allPilotFlags = pilotClassified - 1

const legacyPilotProposal = "предложение создано до записи признаков пилотного входа; требуется новое решение"

func entryPilotFlags(a Action) pilotEntryFlags {
	var flags pilotEntryFlags
	if a.Contrarian {
		flags |= pilotContrarian
	}
	if a.CellPilot {
		flags |= pilotCell
	}
	if a.TrendPilot {
		flags |= pilotTrend
	}
	if a.TrendPilotNano {
		flags |= pilotNano
	}
	if a.SidePilot {
		flags |= pilotSideways
	}
	if a.AIConfirm {
		flags |= pilotAIConfirm
	}
	if a.ShortPilot {
		flags |= pilotShort
	}
	return flags
}

func (flags pilotEntryFlags) apply(a *Action) {
	a.Contrarian = flags&pilotContrarian != 0
	a.CellPilot = flags&pilotCell != 0
	a.TrendPilot = flags&pilotTrend != 0
	a.TrendPilotNano = flags&pilotNano != 0
	a.SidePilot = flags&pilotSideways != 0
	a.AIConfirm = flags&pilotAIConfirm != 0
	a.ShortPilot = flags&pilotShort != 0
}

type pilotQuotaState struct {
	Day        string          `json:"day"`
	Unknown    bool            `json:"unknown,omitempty"`
	Counts     map[string]int  `json:"counts,omitempty"`
	Contrarian map[string]bool `json:"contrarian,omitempty"`
}

type pilotLimit struct {
	flags pilotEntryFlags
	code  string
	max   int
}

func pilotEntryLimits(c *EngineConfig) [5]pilotLimit {
	return [5]pilotLimit{
		{pilotCell, "cell_pilot_quota", c.CellPilotQuota},
		{pilotTrend | pilotNano, "trend_pilot_quota", c.TrendPilotMaxDay},
		{pilotSideways, "side_pilot_quota", c.SidePilotMaxDay},
		{pilotAIConfirm, "ai_confirm_quota", c.AIPilotConfirmMaxDay},
		{pilotShort, "short_pilot_quota", c.ShortPilotMaxDay},
	}
}

func validatePilotQuota(s *pilotQuotaState) error {
	if s == nil {
		return nil // older checkpoints did not record pilot usage
	}
	day, err := time.Parse(time.DateOnly, s.Day)
	if err != nil || day.Format(time.DateOnly) != s.Day {
		return fmt.Errorf("invalid pilot quota date")
	}
	validCounts := 0
	for _, rule := range pilotEntryLimits(&EngineConfig{}) {
		if n, ok := s.Counts[rule.code]; ok {
			if n <= 0 {
				return fmt.Errorf("invalid pilot quota count")
			}
			validCounts++
		}
	}
	if validCounts != len(s.Counts) {
		return fmt.Errorf("unknown pilot quota counter")
	}
	for ticker, used := range s.Contrarian {
		if !used || strings.TrimSpace(ticker) != ticker || ticker == "" {
			return fmt.Errorf("invalid contrarian quota checkpoint")
		}
	}
	return nil
}

func checkPilotQuotaTransition(prior, next *pilotQuotaState) error {
	if prior == nil {
		return nil
	}
	if next == nil || next.Day < prior.Day {
		return fmt.Errorf("pilot quota checkpoint disappeared or moved backward")
	}
	if next.Day > prior.Day {
		return nil
	}
	if prior.Unknown && !next.Unknown {
		return fmt.Errorf("unknown pilot history cannot become a free quota during the same day")
	}
	for name, count := range prior.Counts {
		if next.Counts[name] < count {
			return fmt.Errorf("pilot quota count decreased")
		}
	}
	for ticker := range prior.Contrarian {
		if !next.Contrarian[ticker] {
			return fmt.Errorf("contrarian quota usage disappeared")
		}
	}
	return nil
}

func (e *Engine) restorePilotQuotaLocked(saved *pilotQuotaState, checkpointTime, now time.Time) {
	if saved != nil {
		e.pilotQuota = *saved
		return
	}
	if checkpointTime.IsZero() || checkpointTime.Before(now) {
		checkpointTime = now
	}
	e.pilotQuota = pilotQuotaState{Day: checkpointTime.In(risk.MSK).Format(time.DateOnly), Unknown: true}
}

func (e *Engine) pilotQuotaSnapshotLocked(now time.Time) *pilotQuotaState {
	if e.pilotQuota.Day == "" {
		e.pilotQuota.Day = now.In(risk.MSK).Format(time.DateOnly)
	}
	s := e.pilotQuota
	return &s
}

func (e *Engine) pilotQuotaRestriction(a Action, now time.Time) string {
	flags := entryPilotFlags(a)
	if flags == 0 {
		return ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	limits := pilotEntryLimits(&e.cfg)
	limited := flags&pilotContrarian != 0
	for _, rule := range limits {
		limited = limited || rule.max > 0 && flags&rule.flags != 0
	}
	if !limited {
		return ""
	}
	day := now.In(risk.MSK).Format(time.DateOnly)
	s := e.pilotQuota
	if day < s.Day || day < e.entryCountDay {
		return "pilot_quota_clock"
	}
	if day > s.Day {
		return ""
	}
	if s.Unknown {
		return "pilot_quota_history_unknown"
	}
	if flags&pilotContrarian != 0 && s.Contrarian[a.Ticker] {
		return "contrarian_quota"
	}
	for _, rule := range limits {
		if rule.max > 0 && flags&rule.flags != 0 && s.Counts[rule.code] >= rule.max {
			return rule.code
		}
	}
	return ""
}

// Called only for a confirmed admission at the same boundary as the general
// entry count. An unresolved intent remains a global entry hold after a crash.
func (e *Engine) recordPilotAdmissionLocked(a Action, at time.Time) {
	flags := entryPilotFlags(a)
	if flags == 0 {
		return
	}
	s := &e.pilotQuota
	day := at.In(risk.MSK).Format(time.DateOnly)
	if day < s.Day || day < e.entryCountDay {
		s.Unknown = true
		e.accountingHaltLocked("*", "pilot admission preceded the saved quota date")
		return
	}
	if day > s.Day {
		*s = pilotQuotaState{Day: day}
	}
	if flags&pilotContrarian != 0 {
		if s.Contrarian == nil {
			s.Contrarian = make(map[string]bool)
		}
		s.Contrarian[a.Ticker] = true
	}
	for _, rule := range pilotEntryLimits(&e.cfg) {
		if flags&rule.flags != 0 && s.Counts[rule.code] < math.MaxInt {
			if s.Counts == nil {
				s.Counts = make(map[string]int)
			}
			s.Counts[rule.code]++
		}
	}
}
