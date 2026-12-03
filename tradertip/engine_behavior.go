package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"reflect"
	"sort"
	"time"
	"tradertip/internal/behavior"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

type behaviorRuntime struct {
	contextSnapshot *behavior.ContextSnapshot
	contextIssue    string
	Ticker          string                `json:"ticker"`
	Status          string                `json:"status"`
	Issue           string                `json:"issue,omitempty"`
	At              time.Time             `json:"at"`
	Days            int                   `json:"days"`
	RequiredDays    int                   `json:"requiredDays"`
	Evidence        *trades.EntryBehavior `json:"evidence,omitempty"`
	History         *behaviorHistoryInfo  `json:"history,omitempty"`
	PreparedHistory *behaviorHistoryInfo  `json:"preparedHistory,omitempty"`
}

type behaviorDayInput struct {
	Day                 string
	Open, Close         float64
	FirstBegin, LastEnd time.Time
	Bars                int
}

func behaviorHash(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}

func behaviorBlockedPrior(issue string) behavior.Prior {
	return behavior.Prior{VetoLong: true, VetoShort: true, Why: "поведение: контекст не подтверждён (" + issue + ")"}
}

// Reevaluate each accepted prefix. A neutral result replaces the previous
// prior, and missing data do not mark an entire day as already completed.
// Hashing and reading model parameters never holds execution locks.
func (e *Engine) behaviorUpdate(candlesBy map[string][]moex.Candle, now time.Time, intervals ...int) {
	interval := 5
	if len(intervals) > 0 {
		interval = intervals[0]
	}
	e.behaviorUpdateWithHistory(candlesBy, now, interval, nil)
}

func (e *Engine) behaviorUpdateWithHistory(candlesBy map[string][]moex.Candle, now time.Time, interval int, history *behaviorHistoryBatch) {
	_ = e.behaviorUpdateWithHistoryContext(context.Background(), candlesBy, now, interval, history)
}

func (e *Engine) behaviorUpdateWithHistoryContext(ctx context.Context, candlesBy map[string][]moex.Candle, now time.Time, interval int, history *behaviorHistoryBatch) error {
	if ctx == nil {
		return fmt.Errorf("operation context required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	e.mu.Lock()
	passports, epoch, previous := e.cfg.Behavior, e.behConfigGeneration, e.behRuntime
	e.mu.Unlock()
	if history != nil && history.generation != epoch {
		return nil
	}
	next := make(map[string]behaviorRuntime, len(passports))
	priors := make(map[string]behavior.Prior, len(passports))
	for ticker, sb := range passports {
		if err := ctx.Err(); err != nil {
			return err
		}
		r := behaviorRuntime{Ticker: ticker, Status: "CONTEXT_BLOCKED", At: now.UTC()}
		if err := sb.ValidateAt(ticker, now); err != nil {
			r.Issue = err.Error()
		} else {
			r.RequiredDays = sb.RequiredContextDays()
			var ctx behavior.DayCtx
			var days int
			var end time.Time
			var inputID, issue string
			if history != nil {
				h := history.records[ticker]
				r.History = &h.info
				ctx, days, end, inputID, issue = behaviorContextWithHistory(h, candlesBy[ticker], now, interval)
			} else {
				ctx, days, end, inputID, issue = causalBehaviorDayCtx(candlesBy[ticker], now, interval)
			}
			r.Days = days
			if issue == "" && days < r.RequiredDays {
				issue = "behavior_coverage_insufficient"
			}
			if issue == "" {
				passport, err := configurationValue(reflect.ValueOf(sb), 0)
				passportID := ""
				if err == nil {
					passportID, err = behaviorHash(map[string]any{"passport": passport, "policy": behavior.PolicySnapshot()})
				}
				if err != nil {
					issue = "behavior_passport_unrecordable"
				} else {
					p := sb.Prior(ctx)
					until := now.Add(trades.EntrySignalTTL)
					if r.History != nil && r.History.ValidUntil.Before(until) {
						until = r.History.ValidUntil
					}
					if coverage := end.Add(time.Duration(interval)*time.Minute + trades.EntrySignalTTL); coverage.Before(until) {
						until = coverage
					}
					local := now.In(risk.MSK)
					midnight := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, risk.MSK)
					if midnight.Before(until) {
						until = midnight
					}
					if !until.After(now) {
						issue = "behavior_source_expired"
					} else {
						r.Evidence, err = trades.SealEntryBehavior(trades.EntryBehavior{Ticker: ticker, MarketDay: local.Format("2006-01-02"), PassportID: passportID, InputsID: inputID, At: now, ValidUntil: until, BarEnd: end, IntervalMinutes: interval, Days: days, GapPct: ctx.GapPct, Streak: ctx.Streak, DDPct: ctx.DDPct, MinScoreAdd: p.MinScoreAdd, VetoLong: p.VetoLong, VetoShort: p.VetoShort, Why: p.Why})
						if err != nil {
							issue = "behavior_evidence_invalid"
						} else {
							r.Status = "CONTEXT_READY"
							var sourceHistory *behaviorHistoryResult
							if history != nil {
								value := history.records[ticker]
								sourceHistory = &value
							}
							r.contextSnapshot, r.contextIssue = captureBehaviorContext(passport, candlesBy[ticker], sourceHistory, r.Evidence)
							priors[ticker] = p
						}
					}
				}
			}
			r.Issue = issue
		}
		if r.Status != "CONTEXT_READY" {
			priors[ticker] = behaviorBlockedPrior(r.Issue)
		}
		next[ticker] = r
	}
	// Configuration replacement and publication serialize with local submission.
	if err := e.orderMu.LockContext(ctx); err != nil {
		return err
	}
	e.mu.Lock()
	if e.behConfigGeneration != epoch {
		e.mu.Unlock()
		e.orderMu.Unlock()
		return nil
	}
	e.behDay = now.In(risk.MSK).Format("2006-01-02")
	e.behPriors, e.behRuntime = priors, next
	e.mu.Unlock()
	e.orderMu.Unlock()
	for ticker, r := range next {
		old := previous[ticker]
		if old.Status != r.Status || old.Issue != r.Issue || (r.Evidence != nil && old.Evidence != nil && old.Evidence.Why != r.Evidence.Why) {
			log.Printf("[behavior] %s: %s %s", ticker, r.Status, r.Issue)
		}
	}
	return nil
}

// Closed candles only. Ignore future/forming suffixes; reject invalid accepted
// values, duplicates and unordered bars. Today's session is still partial.
func causalBehaviorDayCtx(cs []moex.Candle, now time.Time, interval int) (behavior.DayCtx, int, time.Time, string, string) {
	days, issue := collectBehaviorDays(cs, now, interval)
	if issue != "" {
		return behavior.DayCtx{}, 0, time.Time{}, "", issue
	}
	return summarizeBehaviorDays(days, now, interval, "")
}

func collectBehaviorDays(cs []moex.Candle, now time.Time, interval int) ([]behaviorDayInput, string) {
	if now.IsZero() {
		return nil, "behavior_clock_invalid"
	}
	switch interval {
	case 1, 2, 3, 5, 10, 15, 30, 60, 120, 240, 1440:
	default:
		return nil, "behavior_interval_invalid"
	}
	days := []behaviorDayInput{}
	var previous time.Time
	for _, c := range cs {
		if c.Begin.IsZero() {
			return nil, "behavior_bar_time_invalid"
		}
		end := c.Begin.Add(time.Duration(interval) * time.Minute)
		if end.After(now) {
			continue
		}
		if !previous.IsZero() && !c.Begin.After(previous) {
			return nil, "behavior_bars_unordered"
		}
		previous = c.Begin
		for _, v := range []float64{c.Open, c.Close, c.High, c.Low} {
			if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, "behavior_ohlcv_invalid"
			}
		}
		if c.Volume < 0 || c.High < c.Low || c.Open < c.Low || c.Open > c.High || c.Close < c.Low || c.Close > c.High {
			return nil, "behavior_ohlcv_invalid"
		}
		if c.Volume == 0 {
			continue
		}
		day := c.Begin.In(risk.MSK).Format("2006-01-02")
		if len(days) == 0 || days[len(days)-1].Day != day {
			days = append(days, behaviorDayInput{Day: day, Open: c.Open, FirstBegin: c.Begin.UTC()})
		}
		d := &days[len(days)-1]
		d.Close, d.LastEnd = c.Close, end.UTC()
		d.Bars++
	}
	return days, ""
}

func summarizeBehaviorDays(days []behaviorDayInput, now time.Time, interval int, historyID string) (behavior.DayCtx, int, time.Time, string, string) {
	fail := func(issue string) (behavior.DayCtx, int, time.Time, string, string) {
		return behavior.DayCtx{}, 0, time.Time{}, "", issue
	}
	today := now.In(risk.MSK).Format("2006-01-02")
	if len(days) < 2 || days[len(days)-1].Day != today {
		return fail("behavior_current_day_or_history_missing")
	}
	if len(days) > 21 {
		days = days[len(days)-21:]
	}
	last := days[len(days)-1]
	prior := days[len(days)-2]
	ctx := behavior.DayCtx{GapPct: (last.Open/prior.Close - 1) * 100}
	streak := 0
	for i := len(days) - 1; i > 0; i-- {
		chg := days[i].Close - days[i-1].Close
		if chg == 0 {
			break
		}
		direction := 1
		if chg < 0 {
			direction = -1
		}
		if streak == 0 || streak*direction > 0 {
			streak += direction
		} else {
			break
		}
	}
	ctx.Streak = streak
	hi := last.Close
	for _, d := range days {
		if d.Close > hi {
			hi = d.Close
		}
	}
	ctx.DDPct = (1 - last.Close/hi) * 100
	if math.IsNaN(ctx.GapPct) || math.IsInf(ctx.GapPct, 0) || math.IsNaN(ctx.DDPct) || math.IsInf(ctx.DDPct, 0) {
		return fail("behavior_derived_value_invalid")
	}
	inputsID, err := behaviorHash(struct {
		Interval  int
		Days      []behaviorDayInput
		HistoryID string `json:",omitempty"`
	}{interval, days, historyID})
	if err != nil {
		return fail("behavior_inputs_unrecordable")
	}
	return ctx, len(days), last.LastEnd, inputsID, ""
}

func behaviorDayCtx(cs []moex.Candle, now time.Time) (behavior.DayCtx, bool) {
	ctx, _, _, _, issue := causalBehaviorDayCtx(cs, now, 5)
	return ctx, issue == ""
}

// Caller holds mu. Context permission is never restored after restart.
func (e *Engine) behaviorEntryIssueLocked(a Action, now time.Time) string {
	_, covered := e.cfg.Behavior[a.Ticker]
	var saved *trades.EntryBehavior
	if a.EntryDecision != nil {
		saved = a.EntryDecision.Behavior
	}
	if !covered {
		if saved != nil {
			return "behavior_configuration_changed"
		}
		return ""
	}
	r, ok := e.behRuntime[a.Ticker]
	if !ok || r.Status != "CONTEXT_READY" || r.Evidence == nil {
		if r.Issue != "" {
			return r.Issue
		}
		return "behavior_context_missing"
	}
	if r.Evidence.ValidateAt(a.Ticker, now) != nil {
		return "behavior_context_expired"
	}
	if saved == nil {
		return "behavior_original_context_missing"
	}
	if saved.ValidateAt(a.Ticker, now) != nil {
		return "behavior_original_context_expired_or_invalid"
	}
	if saved.StateID != r.Evidence.StateID {
		return "behavior_context_changed"
	}
	if (a.IsBuy && r.Evidence.VetoLong) || (!a.IsBuy && r.Evidence.VetoShort) {
		return "behavior_direction_veto"
	}
	return ""
}

func (e *Engine) checkBehaviorEntry(a Action, now time.Time) error {
	e.mu.Lock()
	issue := e.behaviorEntryIssueLocked(a, now)
	e.mu.Unlock()
	if issue != "" {
		return fmt.Errorf("new entry denied by behavior context: %s", issue)
	}
	return nil
}

func (e *Engine) behaviorPriorsAtLocked(now time.Time) map[string]behavior.Prior {
	out := make(map[string]behavior.Prior, len(e.cfg.Behavior))
	for ticker := range e.cfg.Behavior {
		r := e.behRuntime[ticker]
		if r.Status != "CONTEXT_READY" || r.Evidence == nil || r.Evidence.ValidateAt(ticker, now) != nil {
			issue := r.Issue
			if issue == "" {
				issue = "behavior_context_missing_or_expired"
			}
			out[ticker] = behaviorBlockedPrior(issue)
			continue
		}
		b := r.Evidence
		out[ticker] = behavior.Prior{MinScoreAdd: b.MinScoreAdd, VetoLong: b.VetoLong, VetoShort: b.VetoShort, Why: b.Why}
	}
	return out
}

func (e *Engine) behaviorRuntimeAt(now time.Time) []behaviorRuntime {
	e.mu.Lock()
	defer e.mu.Unlock()
	var preparation map[string]behaviorHistoryInfo
	if e.sessionSchedule.behaviorPreparationWindow(now) && !e.sessionSchedule.decision(e.iday, "", now).marketOpen(now) {
		preparation = e.behHistory.preparation(e.behConfigGeneration, now)
	}
	out := make([]behaviorRuntime, 0, len(e.cfg.Behavior))
	for ticker := range e.cfg.Behavior {
		r, ok := e.behRuntime[ticker]
		if !ok {
			r = behaviorRuntime{Ticker: ticker, Status: "CONTEXT_BLOCKED", Issue: "behavior_context_missing"}
		}
		r.Evidence = trades.CopyEntryBehavior(r.Evidence)
		if r.History != nil {
			copy := *r.History
			r.History = &copy
		}
		if r.Evidence != nil && r.Evidence.ValidateAt(ticker, now) != nil {
			r.Status, r.Issue, r.Evidence = "CONTEXT_BLOCKED", "behavior_context_expired", nil
		}
		if info, ok := preparation[ticker]; ok {
			r.PreparedHistory = &info
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ticker < out[j].Ticker })
	return out
}

func (e *Engine) attachBehaviorQuotes(quotes []Quote, at time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range quotes {
		quotes[i].BehaviorStateID = ""
		if _, covered := e.cfg.Behavior[quotes[i].Ticker]; !covered {
			continue
		}
		r := e.behRuntime[quotes[i].Ticker]
		if r.Status == "CONTEXT_READY" && r.Evidence != nil && r.Evidence.ValidateAt(quotes[i].Ticker, at) == nil {
			quotes[i].BehaviorStateID = r.Evidence.StateID
		}
	}
}

// Caller holds mu. Preparation and decision capture bind the quote's context,
// never silently replace it with a later market state.
func (e *Engine) behaviorQuoteEvidenceLocked(ticker, stateID string, at time.Time) (*trades.EntryBehavior, error) {
	if _, covered := e.cfg.Behavior[ticker]; !covered {
		if stateID != "" {
			return nil, fmt.Errorf("behavior_configuration_changed")
		}
		return nil, nil
	}
	r := e.behRuntime[ticker]
	if r.Status != "CONTEXT_READY" || r.Evidence == nil {
		issue := r.Issue
		if issue == "" {
			issue = "behavior_context_missing"
		}
		return nil, fmt.Errorf("%s", issue)
	}
	if r.Evidence.ValidateAt(ticker, at) != nil {
		return nil, fmt.Errorf("behavior_context_expired")
	}
	if stateID == "" || stateID != r.Evidence.StateID {
		return nil, fmt.Errorf("behavior_quote_context_changed")
	}
	return trades.CopyEntryBehavior(r.Evidence), nil
}
