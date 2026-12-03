package main

import (
	"fmt"
	"sync"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/openingrange"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/sessionfeed"
	"tradertip/internal/trades"
)

type runtimeSessionSchedule struct {
	path                 string
	reviewedSessionHours bool // use verified early and weekend hours in the closed-candle Sandbox profile
	orbAbsoluteClock     bool // registered ORB uses Moscow deadlines and separate default phase margins
	loadMu               sync.Mutex
	mu                   sync.RWMutex
	scheduleCheckpoint
	store       *scheduleCheckpointStore
	storeFailed bool
	issue       string
}

func newRuntimeSessionSchedule(path string) *runtimeSessionSchedule {
	return &runtimeSessionSchedule{path: path, issue: "calendar_missing"}
}

// Serialize reloads. Removing a file, a rollback, or an equivocal publication
// revokes admissions. Keep the previous phase boundaries for protective exits.
func (s *runtimeSessionSchedule) refresh() { s.refreshWithClock(time.Now) }

func (s *runtimeSessionSchedule) closedObservation(ticker string, through, now time.Time, step time.Duration) sessioncalendar.Decision {
	d, _ := s.closedObservationCheckpoint(ticker, through, now, step)
	return d
}

// A fresh broker receipt can straddle an auction or a halt. For entries the
// entire signal candle and the decision must lie in the same continuous phase.
func (s *runtimeSessionSchedule) entryCandleAllowed(ticker string, market *trades.EntryMarketData, at time.Time) bool {
	if market == nil || market.VolumeReceiptID == "" {
		return true
	}
	step := sandboxSignalStep(market.IntervalMinutes)
	if step == 0 {
		return true
	}
	if s == nil {
		return step != time.Minute
	}
	closeAt := market.BarBegin.Add(step)
	if !market.BarBegin.Equal(market.BarBegin.Truncate(step)) || closeAt.After(market.ObservedAt) {
		return false
	}
	phase := s.closedObservation(ticker, closeAt, at, step)
	return phase.InContinuousPhase(at)
}

func (s *runtimeSessionSchedule) openingRangePhaseAllowed(ticker string, market *trades.EntryMarketData, at time.Time) bool {
	if s == nil || market == nil || market.IntervalMinutes != 1 || market.VolumeReceiptID == "" {
		return false
	}
	through := market.BarBegin.Add(time.Minute)
	open := behaviorMidnight(through).Add(time.Duration(openingrange.DefaultConfig().SessionStartMinute) * time.Minute)
	if !through.After(open) || through.Sub(open)%(openingrange.ReviewedSignalMinutes*time.Minute) != 0 {
		return false
	}
	return s.closedObservation(ticker, through, at, through.Sub(open)).InContinuousPhase(at)
}

func (s *runtimeSessionSchedule) closedObservationCheckpoint(ticker string, through, now time.Time, step time.Duration) (sessioncalendar.Decision, scheduleCheckpoint) {
	s.mu.RLock()
	checkpoint, issue := s.scheduleCheckpoint, s.issue
	s.mu.RUnlock()
	if issue != "" {
		return sessioncalendar.Decision{}, scheduleCheckpoint{}
	}
	return checkpoint.closedObservation(ticker, through, now, step), checkpoint
}

func (c scheduleCheckpoint) closedObservation(ticker string, through, now time.Time, step time.Duration) sessioncalendar.Decision {
	if c.Conflict || now.Before(c.ObservedAt) || now.Before(c.ReceivedAt) || !now.Before(c.ValidUntil) ||
		!c.Calendar.HasInstrumentRecord(ticker, now) {
		return sessioncalendar.Decision{}
	}
	return c.Calendar.ObservationFor(ticker, through.Add(-step), through, now)
}

func (s *runtimeSessionSchedule) refreshWithClock(clock func() time.Time) {
	if s == nil {
		return
	}
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	s.refreshAt(clock())
}

func (s *runtimeSessionSchedule) refreshAt(now time.Time) {
	if s.store != nil {
		if s.storeFailed {
			return
		}
		// Detect a lost or replaced checkpoint before considering the publication.
		if !s.store.intact() {
			s.mu.Lock()
			s.storeFailed, s.issue = true, "calendar_checkpoint_unavailable"
			s.mu.Unlock()
			return
		}
	}
	var raw []byte
	var err error
	var issue string
	if s.path == "" {
		issue = "calendar_missing"
	} else if raw, err = researchstore.ReadFile(s.path, 2<<20); err != nil {
		issue = "calendar_unavailable"
	}
	var cal *sessioncalendar.Calendar
	var pub sessionfeed.Publication
	if issue == "" {
		// Attachments may disappear or change while publication bytes stay the same.
		cal, pub, issue = sessionfeed.Verify(s.path, raw, now)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.issue = issue
	if issue != "" {
		return
	}
	if pub.ObservedAt.Before(s.ObservedAt) {
		s.issue = "calendar_rollback"
		return
	}
	next := s.scheduleCheckpoint
	if pub.ObservedAt.Equal(next.ObservedAt) {
		if next.Conflict {
			s.issue = "calendar_conflict"
			return
		}
		if cal.ID() == next.Calendar.ID() && pub.ValidUntil.Equal(next.ValidUntil) {
			return
		}
		next.Conflict = true
		s.issue = "calendar_conflict"
	} else {
		next = scheduleCheckpoint{Calendar: cal, ObservedAt: pub.ObservedAt, ReceivedAt: now.UTC(), ValidUntil: pub.ValidUntil}
	}
	if s.store != nil && s.store.save(next) != nil {
		s.storeFailed, s.issue = true, "calendar_checkpoint_unavailable"
		return
	}
	s.scheduleCheckpoint = next
}

// A view uses the board and instrument declarations known at the server clock.
// Retained or expired evidence can only narrow admission and accelerate exits.
type sessionClockDecision struct {
	At                                                            time.Time
	Source                                                        string
	CalendarID, RecordID                                          string
	ObservedAt, ReceivedAt, ValidUntil, PhaseUntil, EntryDeadline time.Time
	EntryAllowed, ProfitExit, HardExit                            bool
	Reason                                                        string
	ReviewedOpen                                                  *time.Time `json:",omitempty"`
	hardExitAt                                                    time.Time
	continuousFrom                                                time.Time
	boardPhaseKnown, boardPhaseOpen                               bool
}

func (s *runtimeSessionSchedule) decision(session *intraday.Session, ticker string, now time.Time) sessionClockDecision {
	allowed, reason := session.EntryAllowed(now)
	v := sessionClockDecision{At: now.UTC(), Source: "configured_msk", EntryAllowed: allowed, Reason: reason,
		ProfitExit: session.ProfitExitZone(now), HardExit: session.ExitOverdue(now), hardExitAt: session.HardExitAt(now)}
	if s == nil {
		return v
	}
	v.Source = "reviewed_tqbr_and_configured_msk"
	s.mu.RLock()
	cal, observed, received, until, issue := s.Calendar, s.ObservedAt, s.ReceivedAt, s.ValidUntil, s.issue
	s.mu.RUnlock()
	v.CalendarID, v.ObservedAt, v.ReceivedAt, v.ValidUntil = cal.ID(), observed, received, until
	if now.Before(received) {
		v.EntryAllowed = false
		v.Reason = "calendar_not_yet_received"
		return v
	}
	d := cal.Window(now, now.Add(time.Nanosecond), now)
	if s.reviewedSessionHours && issue == "" && !now.Before(observed) && now.Before(until) && d.RecordID != "" {
		v.boardPhaseKnown, v.boardPhaseOpen = true, d.Allowed
	}
	if d.Allowed && ticker != "" {
		d = cal.WindowFor(ticker, now, now.Add(time.Nanosecond), now)
	}
	v.RecordID, v.PhaseUntil = d.RecordID, d.PhaseUntil
	var cfg intraday.Config
	if session != nil {
		cfg = session.Config()
	}
	// The absolute deadlines above use the signed intraday configuration.
	// ORB applies the simulator's default safety margins relative to exchange phases.
	if s.orbAbsoluteClock && cfg.Enabled {
		cfg = intraday.DefaultConfig()
	}
	if cfg.Enabled && d.RecordID != "" {
		if !d.Allowed {
			v.HardExit = true
		} else {
			phaseExitAt := d.PhaseUntil.Add(-cfg.ExitBefore)
			if v.hardExitAt.IsZero() || phaseExitAt.Before(v.hardExitAt) {
				v.hardExitAt = phaseExitAt
			}
			v.HardExit = v.HardExit || !now.Before(phaseExitAt)
			v.ProfitExit = v.ProfitExit || !now.Before(d.PhaseUntil.Add(-cfg.ProfitExitBefore))
		}
	}
	if d.Allowed {
		v.EntryDeadline = d.PhaseUntil
		if cfg.Enabled {
			v.EntryDeadline = v.EntryDeadline.Add(-cfg.EntryCutoff)
		}
	}
	switch {
	case issue != "":
		v.Reason = issue
	case now.Before(observed) || !now.Before(until):
		v.Reason = "calendar_expired"
	case !d.Allowed:
		v.Reason = d.Reason
	case ticker != "" && !cal.HasInstrumentRecord(ticker, now):
		v.Reason = "calendar_instrument_unverified"
	case !now.Before(v.EntryDeadline):
		v.continuousFrom = d.PhaseFrom
		v.Reason = "calendar_entry_cutoff"
	default:
		v.continuousFrom = d.PhaseFrom
		v.useReviewedOpening(s.reviewedSessionHours, cfg, d, now, true)
		return v
	}
	if v.Reason == "calendar_entry_cutoff" {
		v.useReviewedOpening(s.reviewedSessionHours, cfg, d, now, false)
	}
	v.EntryAllowed = false
	return v
}

func (v *sessionClockDecision) useReviewedOpening(enabled bool, cfg intraday.Config, d sessioncalendar.Decision, now time.Time, allowEntry bool) {
	if !enabled {
		return
	}
	opening := intraday.ReviewedOpening(d.PhaseFrom, now)
	if opening.IsZero() {
		return
	}
	v.ReviewedOpen = &opening
	if risk.MarketOpen(now) {
		return
	}
	v.EntryAllowed = allowEntry
	if allowEntry {
		v.Reason = ""
	}
	// The default clock treats positions outside its weekly hours as overdue.
	// Calculate exit limits from the confirmed phase during extended hours.
	if cfg.Enabled {
		v.hardExitAt = d.PhaseUntil.Add(-cfg.ExitBefore)
	}
	v.HardExit = cfg.Enabled && !now.Before(v.hardExitAt)
	v.ProfitExit = cfg.Enabled && !now.Before(d.PhaseUntil.Add(-cfg.ProfitExitBefore))
}

func (v sessionClockDecision) marketOpen(now time.Time) bool {
	if v.boardPhaseKnown {
		return v.boardPhaseOpen
	}
	return v.ReviewedOpen != nil || risk.MarketOpen(now)
}

func (e *Engine) tradingMarketOpen(now time.Time) bool {
	return e.sessionDecision("", now).marketOpen(now)
}

type sessionEntryRefusal struct{ clock sessionClockDecision }

func (r *sessionEntryRefusal) Error() string {
	switch r.clock.Reason {
	case "calendar_missing", "calendar_unavailable":
		return "нет расписания TQBR в файле --session-schedule"
	case "calendar_expired":
		if !r.clock.ValidUntil.IsZero() && !r.clock.At.Before(r.clock.ValidUntil) {
			return "нет действующего расписания TQBR для текущего времени · предыдущая публикация действовала до " +
				r.clock.ValidUntil.In(risk.MSK).Format("02.01.2006 15:04") + " МСК"
		}
		return "на момент решения нет действующего расписания TQBR"
	case "calendar_not_yet_received":
		return "на момент решения нет действующего расписания TQBR"
	case "calendar_checkpoint_unavailable":
		return "не удалось подтвердить сохранённую версию расписания TQBR"
	case "calendar_conflict", "calendar_rollback":
		return "версии расписания TQBR противоречат друг другу"
	case "calendar_invalid_publication", "calendar_invalid_declaration", "calendar_unverified_source":
		return "не удалось подтвердить расписание TQBR по исходному документу биржи"
	case "calendar_closed", "calendar_mode_unsupported":
		return "непрерывные торги по расписанию TQBR закрыты"
	case "calendar_instrument_unverified":
		return "нет подтверждения допуска акции к этой сессии TQBR"
	case "calendar_day_unknown", "calendar_not_yet_known":
		return "для этой сессии нет подтверждённого расписания TQBR"
	case "calendar_entry_cutoff":
		return fmt.Sprintf("входы закрылись в %s МСК перед окончанием непрерывных торгов", r.clock.EntryDeadline.In(risk.MSK).Format("15:04:05"))
	case "calendar_transport_exceeds_window":
		return "расписание изменилось до отправки заявки"
	default:
		return r.clock.Reason
	}
}
func (d sessionClockDecision) entryError() error {
	if !d.EntryAllowed {
		return &sessionEntryRefusal{d}
	}
	return nil
}

func (e *Engine) sessionDecision(ticker string, now time.Time) sessionClockDecision {
	e.mu.Lock()
	s, iday := e.sessionSchedule, e.iday
	e.mu.Unlock()
	return s.decision(iday, ticker, now)
}
