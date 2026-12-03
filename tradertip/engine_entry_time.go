package main

import (
	"fmt"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/risk"
)

// Entry timing belongs to the shared submission boundary, including retries
// after slow account reads or intent writes. It is never applied to a verified
// reduction. Risk configuration and the existing intraday rules remain the
// authority; neither an AI signal nor a client timestamp can extend permission.
func (e *Engine) checkEntryTime(ticker string, now time.Time) error {
	return e.checkEntryTimeWithClock(ticker, false, func() time.Time { return now })
}

func restingEntryCutoffReached(now time.Time) bool {
	msk := now.In(risk.MSK)
	return msk.Hour()*60+msk.Minute() >= buyCutoffMinutes
}

// A limit order can leave an unfilled balance even when it crosses the spread.
func restingLimitReason(schedule *runtimeSessionSchedule, session *intraday.Session, now time.Time) string {
	if schedule == nil && session != nil && restingEntryCutoffReached(now) && session.Config().Enabled {
		return fmt.Sprintf("лимитные входы закрыты с %02d:%02d МСК", buyCutoffMinutes/60, buyCutoffMinutes%60)
	}
	return ""
}

func (e *Engine) checkEntryTimeWithClock(ticker string, limitEntry bool, clock func() time.Time) error {
	e.mu.Lock()
	session, schedule := e.iday, e.sessionSchedule
	window := EngineConfig{LastEntryMinute: e.cfg.LastEntryMinute, NoEntryFirstMin: e.cfg.NoEntryFirstMin}
	entryCooldown := e.cfg.Cooldown
	lastTrade, hasTrade := e.lastTrade[ticker]
	cooldown := e.cfg.AfterLossCooldown
	lastLoss, hasLoss := e.lastLoss[ticker]
	deniedUntil := e.entryDenied[ticker]
	e.mu.Unlock()
	now := clock()
	venue := schedule.decision(session, ticker, now)
	if result := e.rk.CanEnterWithSession(now, venue.ReviewedOpen != nil); !result.Allow {
		return fmt.Errorf("entry blocked by risk engine: %s", result.Reason)
	}
	if err := venue.entryError(); err != nil {
		return err
	}
	if reason := venue.configuredWindowReason(window, now); reason != "" {
		return fmt.Errorf("entry blocked by configured window: %s", reason)
	}
	if limitEntry {
		if reason := restingLimitReason(schedule, session, now); reason != "" {
			return fmt.Errorf("%s", reason)
		}
	}
	if reason := configuredEntryCooldownReason(entryCooldown, lastTrade, hasTrade, now); reason != "" {
		return fmt.Errorf("entry blocked: %s", reason)
	}
	if cooldown > 0 && hasLoss && now.Sub(lastLoss) < cooldown {
		return fmt.Errorf("entry blocked by recent loss cooldown")
	}
	if now.Before(deniedUntil) {
		return fmt.Errorf("entry blocked by broker rejection cooldown")
	}
	return nil
}

// The configured frequency limit applies to every new-exposure path. A signal
// or a profitable exit cannot shorten it. Repeated status reads do not renew
// the underlying fill timestamp; an invalid persisted timestamp fails closed.
func configuredEntryCooldownReason(cooldown time.Duration, lastTrade time.Time, known bool, now time.Time) string {
	if cooldown < 0 {
		return "invalid configured entry cooldown"
	}
	if cooldown == 0 || !known {
		return ""
	}
	if lastTrade.IsZero() {
		return "entry cooldown timestamp is unknown"
	}
	if now.Sub(lastTrade) < cooldown {
		return "configured entry cooldown has not elapsed"
	}
	return ""
}

// Same MSK boundaries as signal generation, also enforced for manual requests,
// confirmations and final adapter rechecks. Zero keeps the existing disabled
// setting. Invalid values cannot silently remove a configured restriction.
func configuredEntryWindowReason(cfg EngineConfig, now time.Time) string {
	return (sessionClockDecision{}).configuredWindowReason(cfg, now)
}

func configuredEntryDeadline(minute int, now time.Time) time.Time {
	if minute <= 0 || minute >= 24*60 {
		return time.Time{}
	}
	local := now.In(risk.MSK)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, minute, 0, 0, risk.MSK)
}

func (v sessionClockDecision) configuredWindowReason(cfg EngineConfig, now time.Time) string {
	if cfg.LastEntryMinute < 0 || cfg.LastEntryMinute >= 24*60 || cfg.NoEntryFirstMin < 0 || cfg.NoEntryFirstMin > 24*60-600 {
		return "invalid configured entry window"
	}
	if blocked, reason := morningEntryBlockedAt(cfg, now, v.ReviewedOpen); blocked {
		return reason
	}
	if deadline := configuredEntryDeadline(cfg.LastEntryMinute, now); !deadline.IsZero() && !now.Before(deadline) {
		return "входы закрыты с " + deadline.In(risk.MSK).Format("15:04") + " МСК по настройкам"
	}
	return ""
}

// A timetable cutoff is displayable only within a verified continuous phase.
func (v sessionClockDecision) effectiveEntryDeadline(cfg EngineConfig, now time.Time) time.Time {
	if v.continuousFrom.IsZero() || v.EntryDeadline.IsZero() {
		return time.Time{}
	}
	if configured := configuredEntryDeadline(cfg.LastEntryMinute, now); !configured.IsZero() && configured.Before(v.EntryDeadline) {
		return configured
	}
	return v.EntryDeadline
}

func (v sessionClockDecision) displayEntryWindowReason(cfg EngineConfig, now time.Time) string {
	configured := v.configuredWindowReason(cfg, now)
	if err := v.entryError(); err != nil {
		deadline := v.effectiveEntryDeadline(cfg, now)
		if v.Reason == "calendar_entry_cutoff" && !deadline.IsZero() && deadline.Before(v.EntryDeadline) {
			return configured
		}
		return err.Error()
	}
	return configured
}
