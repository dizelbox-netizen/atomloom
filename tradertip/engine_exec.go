package main

// Файл engine_exec.go — «слой наблюдения» (trade execution layer): рекомендации движка
// (новые входы лонг/шорт и сигнальные выходы) не исполняются сразу, а берутся под
// наблюдение («в наблюдении и ведём») и исполняются только после подтверждения:
//   - решение приходит от decide() cfg.ExecConfirm циклов подряд;
//   - и наблюдается не меньше cfg.ExecHold времени.
//
// В Sandbox вход подтверждают последовательные закрытые свечи одного интервала.
//
// Защитные решения исполняются ВСЕГДА сразу, минуя слой: стоп-лосс (лонг/шорт),
// тейк-профит (+ каскадная фиксация), контроль прибыли, жёсткий рез к закрытию дня,
// time-stop, rebalance. Их задерживать нельзя — иначе позиция уходит в незакрытый риск.
// Исчезновение сигнала или изменение позиции сбрасывают серию. Серия Sandbox
// может переждать короткую паузу до публикации следующей свечи.

import (
	"log"
	"sort"
	"strings"
	"time"

	"tradertip/internal/trades"
)

// obsCandidate — состояние одной дискреционной рекомендации под наблюдением.
// streak counts decisions, or distinct closed bars for a Sandbox entry.
type obsCandidate struct {
	streak         int
	strategy       string
	since          time.Time
	lastBar        time.Time
	phaseUntil     time.Time
	entryDeadline  time.Time
	step           time.Duration
	policyID       string
	waiting        bool
	resumed        bool
	needsNewBar    bool
	restartRefusal string
}

const sandboxConfirmationInterval = 5 * time.Minute

const (
	confirmationRiskDenied        = "confirmation_risk_entry_denied"
	confirmationPolicyUnavailable = "confirmation_policy_unavailable"
	confirmationProfileBlocked    = "confirmation_profile_blocked"
	confirmationCycleCancelled    = "confirmation_cycle_cancelled"
	confirmationAdaptiveBlocked   = "confirmation_adaptive_blocked"
	confirmationWorkingEntry      = "confirmation_working_entry"
)

func sandboxSignalStep(minutes int) time.Duration {
	switch minutes {
	case 1:
		return time.Minute
	case 5:
		return sandboxConfirmationInterval
	}
	return 0
}

type sandboxExecBar struct {
	begin, observedAt, phaseUntil, entryDeadline time.Time
	receiptID                                    string
	step                                         time.Duration
	gap, entryWindowClosed                       bool
	// An admission refusal has no candle or receipt for confirmation or sampling.
	admissionRefusal string
}

// A recent read of the same closed bar can explain a short publication gap.
// A read failure or an overdue next bar discards the confirmation series.
func (e *Engine) sandboxExecBars(now time.Time, quotes []Quote, cycleRefusal string, blocked, working map[string]bool) map[string]sandboxExecBar {
	out := make(map[string]sandboxExecBar)
	seen := make(map[string]bool, len(quotes))
	for _, q := range quotes {
		ticker := q.Ticker
		if seen[ticker] {
			delete(out, ticker)
			continue
		}
		seen[ticker] = true
		switch {
		case cycleRefusal != "":
			out[ticker] = sandboxExecBar{admissionRefusal: cycleRefusal}
			continue
		case blocked[ticker]:
			out[ticker] = sandboxExecBar{admissionRefusal: confirmationAdaptiveBlocked}
			continue
		case working[ticker]:
			out[ticker] = sandboxExecBar{admissionRefusal: confirmationWorkingEntry}
			continue
		}
		m := q.EntryMarket
		if q.SanityBad || m == nil || m.VolumeReceiptID == "" || m.Validate() != nil {
			continue
		}
		step := sandboxSignalStep(m.IntervalMinutes)
		if step == 0 || !m.BarBegin.Equal(m.BarBegin.Truncate(step)) || m.BarBegin.Add(step).After(m.ObservedAt) ||
			m.ObservedAt.After(now) || now.Sub(m.ObservedAt) > trades.EntrySignalTTL {
			continue
		}
		hasNoIssue := q.Error == "" && q.PriceDataIssue == "" && q.EntryDataIssue == ""
		expiredOnly := q.PriceDataIssue == "entry_source_bar_expired" && q.EntryDataIssue == q.PriceDataIssue
		gap := (hasNoIssue || expiredOnly) &&
			m.BarExpired(now) && !now.After(sandboxNextConfirmationDeadline(m.BarBegin, step))
		if !gap && (!hasNoIssue || m.ValidateFreshness(now) != nil) {
			continue
		}
		if !e.sessionSchedule.entryCandleAllowed(ticker, m, now) {
			continue
		}
		session := e.sessionDecision(ticker, now)
		deadline := session.effectiveEntryDeadline(e.cfg, now)
		if deadline.IsZero() {
			deadline = configuredEntryDeadline(e.cfg.LastEntryMinute, now)
		}
		if !deadline.IsZero() && !now.Before(deadline) {
			// Preserve the known refusal without admitting a candle for confirmation.
			out[ticker] = sandboxExecBar{entryDeadline: deadline, entryWindowClosed: true}
			continue
		}
		if session.EntryAllowed && session.configuredWindowReason(e.cfg, now) == "" {
			out[ticker] = sandboxExecBar{begin: m.BarBegin, observedAt: m.ObservedAt, phaseUntil: session.PhaseUntil,
				entryDeadline: deadline, receiptID: m.VolumeReceiptID, step: step, gap: gap}
		}
	}
	return out
}

func sandboxNextConfirmationDeadline(begin time.Time, step time.Duration) time.Time {
	if step == time.Minute {
		return begin.Add(3 * step)
	}
	return begin.Add(2*step + trades.EntrySignalTTL)
}

// execLayerEnabled — слой наблюдения включён, когда заданы ОБА параметра
// (--exec-confirm N и --exec-hold время). Если любой = 0 — выключен (как раньше).
func (e *Engine) execLayerEnabled() bool {
	return e.cfg.ExecConfirm > 0 && e.cfg.ExecHold > 0
}

// obsKind — вид наблюдения для действия, если оно ПОДЛЕЖИТ наблюдению
// (дискреционное), иначе "". Защитные решения возвращают "" — идут в обход слоя.
func obsKind(a Action, held int) string {
	// Новые входы (открытие лонга/шорта) — всегда дискреционные.
	if isNewEntry(a, held) {
		if a.Short {
			return "enterShort"
		}
		return "enterLong"
	}
	// Сигнальные выходы: продажа лонга / покрытие шорта ПО СИГНАЛУ (не стоп/тейк/рез).
	if held > 0 && !a.IsBuy && a.Shares <= held && isDiscretionaryExitReason(a.Reason) {
		return "exitLong"
	}
	if held < 0 && a.IsBuy && a.Shares <= -held && isDiscretionaryExitReason(a.Reason) {
		return "exitShort"
	}
	return ""
}

// isDiscretionaryExitReason — выход ПО СИГНАЛУ (подлежит наблюдению). Стоп/тейк/контроль
// прибыли/ребаланс/жёсткий рез/time-stop сюда не входят — они защитные и мгновенны.
// «Ранний выход/покрытие» (EarlyExitLoss) — тоже по сигналу, поэтому наблюдается.
func isDiscretionaryExitReason(r string) bool {
	return strings.HasPrefix(r, "сигнал продажи") ||
		strings.HasPrefix(r, "закрытие шорта по сигналу покупки") ||
		strings.HasPrefix(r, "ранний выход по сигналу") ||
		strings.HasPrefix(r, "раннее покрытие шорта")
}

// applyExecObservation — фильтр исполнения через «слой наблюдения»: возвращает список
// действий, из которого удалены НЕподтверждённые дискреционные решения (их ведёт e.obs),
// а защитные и подтверждённые — оставлены. Вызывается в Cycle после eodExit/time-stop и
// до sortActionsForExecution, чтобы риск-сайзинг/размещение видели только подтверждённое.
func (e *Engine) applyExecObservation(now time.Time, pos map[string]int, acts []Action, sandboxBars map[string]sandboxExecBar, report *cycleDecisionBuilder, rejectProfileEntries bool) []Action {
	if !e.execLayerEnabled() {
		return acts
	}
	e.obsMu.Lock()
	defer e.obsMu.Unlock()
	for key, candidate := range e.obs {
		refusal := candidate.restartRefusal
		var deadline *time.Time
		if refusal == "" && candidate.needsNewBar && (!now.Before(candidate.entryDeadline) ||
			now.After(sandboxNextConfirmationDeadline(candidate.lastBar, candidate.step))) {
			refusal = confirmationRestartExpired
			cutoff := candidate.entryDeadline
			if next := sandboxNextConfirmationDeadline(candidate.lastBar, candidate.step); next.Before(cutoff) {
				cutoff = next
			}
			deadline = &cutoff
		}
		if refusal != "" {
			ticker, kind := splitObsKey(key)
			report.confirmationEnded(ticker, kind, refusal, candidate, e.cfg.ExecConfirm, deadline)
			delete(e.obs, key)
		}
	}
	kept := make([]Action, 0, len(acts))
	present := make(map[string]bool, len(acts))
	for _, a := range acts {
		held := pos[a.Ticker]
		if rejectProfileEntries && manualEntry(a, held) {
			// Preserve the candidate for reporting without collecting confirmations
			// from a cycle outside the approved profile.
			kept = append(kept, a)
			continue
		}
		kind := obsKind(a, held)
		if kind == "" {
			kept = append(kept, a) // защитное/недискреционное — сразу
			continue
		}
		key := a.Ticker + "|" + kind
		c := e.obs[key]
		if sandboxBars != nil && isNewEntry(a, held) {
			bar := sandboxBars[a.Ticker]
			d := a.EntryDecision
			var refusal string
			var entryDeadline *time.Time
			switch {
			case bar.admissionRefusal != "":
				refusal = bar.admissionRefusal
			case bar.entryWindowClosed:
				refusal, entryDeadline = confirmationEntryWindowClosed, &bar.entryDeadline
			case bar.gap:
				refusal = "confirmation_next_bar_pending"
			case bar.begin.IsZero():
				refusal = "confirmation_bar_unavailable"
			case d == nil:
				refusal = "confirmation_decision_missing"
			case d.Ticker != a.Ticker || d.Buy != a.IsBuy || d.ValidateFreshness(now, true) != nil:
				refusal = "confirmation_decision_invalid"
			case strings.TrimSpace(d.Strategy) == "":
				refusal = "confirmation_strategy_missing"
			case d.Market.VolumeReceiptID != bar.receiptID || sandboxSignalStep(d.Market.IntervalMinutes) != bar.step ||
				!d.Market.BarBegin.Equal(bar.begin) || !d.Market.ObservedAt.Equal(bar.observedAt):
				refusal = "confirmation_bar_mismatch"
			case c != nil && !c.lastBar.IsZero() && bar.begin.Before(c.lastBar):
				refusal = "confirmation_bar_regressed"
			}
			if refusal != "" {
				log.Printf("[engine] %s %s подтверждение входа остановлено: %s", a.Ticker, arrow(a.IsBuy), refusal)
				if report != nil {
					report.execution(a, held, refusal, nil).EntryDeadline = entryDeadline
				}
				report.confirmationEnded(a.Ticker, kind, refusal, c, e.cfg.ExecConfirm, entryDeadline)
				delete(e.obs, key)
				continue
			}
			reset := sandboxConfirmationReset(c, d.Strategy, bar)
			if c != nil && c.needsNewBar && reset == "" && (c.policyID != d.PolicyID || !c.entryDeadline.Equal(bar.entryDeadline)) {
				reset = confirmationRestartConfigurationChanged
			}
			if c == nil || reset != "" {
				report.confirmationEnded(a.Ticker, kind, reset, c, e.cfg.ExecConfirm, nil)
				c = &obsCandidate{strategy: d.Strategy, since: now, phaseUntil: bar.phaseUntil, step: bar.step}
			}
			if !bar.begin.Equal(c.lastBar) {
				c.lastBar = bar.begin
				c.streak++
				c.needsNewBar = false
			}
			c.policyID, c.entryDeadline = d.PolicyID, bar.entryDeadline
			if !bar.entryDeadline.IsZero() && sandboxConfirmationOutsideWindow(c, e.cfg.ExecConfirm, e.cfg.ExecHold, bar.entryDeadline) {
				report.confirmationEnded(a.Ticker, kind, confirmationAfterEntryCutoff, c, e.cfg.ExecConfirm, &bar.entryDeadline)
				if report != nil && kind == "enterLong" {
					report.windowBlockedEntries = append(report.windowBlockedEntries, candidateBookConfirmation{action: a, streak: c.streak})
				}
				delete(e.obs, key)
				continue
			}
			c.waiting = false
			e.obs[key] = c
		} else {
			if c == nil || !c.lastBar.IsZero() {
				c = &obsCandidate{since: now}
				e.obs[key] = c
			}
			c.streak++
		}
		present[key] = true
		if !c.needsNewBar && c.streak >= e.cfg.ExecConfirm && !now.Before(c.since.Add(e.cfg.ExecHold)) {
			if report != nil && sandboxBars != nil && kind == "enterLong" {
				report.confirmedEntries = append(report.confirmedEntries, candidateBookConfirmation{action: a, streak: c.streak})
			}
			delete(e.obs, key) // подтверждена — исполняем и сбрасываем серию
			kept = append(kept, a)
			continue
		}
		// Ещё не подтверждена — ведём дальше, в этом цикле не исполняем.
		var left time.Duration
		if t := c.since.Add(e.cfg.ExecHold); now.Before(t) {
			left = t.Sub(now)
		}
		log.Printf("[engine] %s %s в наблюдении: подтверждений %d/%d, остаток минимальной выдержки %v",
			a.Ticker, arrow(a.IsBuy), c.streak, e.cfg.ExecConfirm, left.Round(time.Second))
	}
	for key, c := range e.obs {
		ticker, kind := splitObsKey(key)
		bar := sandboxBars[ticker]
		switch {
		case !obsApplies(kind, pos, ticker):
			report.confirmationEnded(ticker, kind, "confirmation_position_changed", c, e.cfg.ExecConfirm, nil)
			delete(e.obs, key)
		case present[key]:
			continue
		case bar.admissionRefusal != "":
			report.confirmationEnded(ticker, kind, bar.admissionRefusal, c, e.cfg.ExecConfirm, nil)
			delete(e.obs, key)
		case bar.entryWindowClosed:
			report.confirmationEnded(ticker, kind, confirmationEntryWindowClosed, c, e.cfg.ExecConfirm, &bar.entryDeadline)
			delete(e.obs, key)
		case bar.gap && c.lastBar.Equal(bar.begin) && c.phaseUntil.Equal(bar.phaseUntil) && c.step == bar.step:
			c.waiting = true
		default:
			reason := sandboxConfirmationReset(c, c.strategy, bar)
			if bar.begin.IsZero() {
				reason = "confirmation_bar_unavailable"
			} else if reason == "" {
				reason = "confirmation_entry_not_proposed"
			}
			report.confirmationEnded(ticker, kind, reason, c, e.cfg.ExecConfirm, nil)
			delete(e.obs, key)
		}
	}
	return kept
}

// Entry is closed at the cutoff itself. Count only future closes strictly
// before it, without extending the window for a delayed candle publication.
func sandboxConfirmationOutsideWindow(candidate *obsCandidate, need int, hold time.Duration, deadline time.Time) bool {
	if !candidate.since.Add(hold).Before(deadline) {
		return true
	}
	if candidate.streak >= need {
		return false
	}
	lastClose := candidate.lastBar.Add(candidate.step)
	futureCloses := (deadline.Sub(lastClose) - time.Nanosecond) / candidate.step
	return need-candidate.streak > int(futureCloses)
}

func sandboxConfirmationReset(candidate *obsCandidate, strategy string, bar sandboxExecBar) string {
	switch {
	case candidate == nil:
		return ""
	case candidate.strategy != strategy:
		return "confirmation_strategy_changed"
	case !candidate.phaseUntil.Equal(bar.phaseUntil):
		return "confirmation_phase_changed"
	case candidate.step != bar.step:
		return "confirmation_interval_changed"
	case bar.begin.After(candidate.lastBar.Add(bar.step)):
		return "confirmation_closed_bar_skipped"
	default:
		return ""
	}
}

// obsApplies — соответствует ли вид наблюдения текущему состоянию позиции тикера.
func obsApplies(kind string, pos map[string]int, ticker string) bool {
	held := pos[ticker]
	switch kind {
	case "enterLong", "enterShort":
		return held == 0
	case "exitLong":
		return held > 0
	case "exitShort":
		return held < 0
	}
	return false
}

// splitObsKey — разбор ключа «тикер|вид» наблюдения.
func splitObsKey(key string) (string, string) {
	i := strings.IndexByte(key, '|')
	return key[:i], key[i+1:]
}

// obsInfo — одна рекомендация, находящаяся под наблюдением слоя исполнения (для веб-панели
// «Рынок · подготовка заявок»): заявка по ней ещё НЕ создана, движок ведёт её и исполнит
// только после подтверждения (--exec-confirm циклов подряд и выдержки --exec-hold времени).
type obsInfo struct {
	Ticker          string `json:"ticker"`
	Strategy        string `json:"strategy,omitempty"`
	Kind            string `json:"kind"`   // enterLong | enterShort | exitLong | exitShort
	KindRu          string `json:"kindRu"` // человекопонятный вид (для плашки в интерфейсе)
	Streak          int    `json:"streak"` // циклов подряд подтверждено
	Need            int    `json:"need"`   // требуется всего (--exec-confirm)
	Hold            string `json:"hold"`   // минимальное время наблюдения (--exec-hold), напр. "2m0s"
	Left            string `json:"left"`   // осталось до конца минимальной выдержки
	Eta             string `json:"eta"`    // конец минимальной выдержки (RFC3339)
	ClosedBars      bool   `json:"closedBars,omitempty"`
	WaitingForBar   bool   `json:"waitingForBar,omitempty"`
	Resumed         bool   `json:"resumed,omitempty"`
	NextBarCloseAt  string `json:"nextBarCloseAt,omitempty"`
	NextBarDeadline string `json:"nextBarDeadline,omitempty"`
}

// obsKindRu — русские подписи видов наблюдения для отображения.
var obsKindRu = map[string]string{
	"enterLong":  "вход в лонг",
	"enterShort": "открытие шорта",
	"exitLong":   "выход из лонга",
	"exitShort":  "закрытие шорта",
}

// observedSnapshot — список рекомендаций под наблюдением в данный момент (по ним заявки
// ещё не созданы). Вызывается из веб-обработчика /api/market под RLock: безопасно
// относительно записи applyExecObservation в Cycle (обе стороны держат obsMu).
func (e *Engine) observedSnapshot(now time.Time) []obsInfo {
	e.obsMu.RLock()
	defer e.obsMu.RUnlock()
	if !e.execLayerEnabled() || len(e.obs) == 0 {
		return nil
	}
	hold := e.cfg.ExecHold
	out := make([]obsInfo, 0, len(e.obs))
	for key, c := range e.obs {
		if c.restartRefusal != "" {
			continue
		}
		closedBars := !c.lastBar.IsZero()
		deadline := sandboxNextConfirmationDeadline(c.lastBar, c.step)
		if closedBars && (now.After(deadline) || !c.entryDeadline.IsZero() && !now.Before(c.entryDeadline)) {
			continue
		}
		ticker, kind := splitObsKey(key)
		o := obsInfo{
			Ticker:     ticker,
			Strategy:   c.strategy,
			Kind:       kind,
			KindRu:     obsKindRu[kind],
			Streak:     c.streak,
			Need:       e.cfg.ExecConfirm,
			Hold:       hold.Round(time.Second).String(),
			ClosedBars: closedBars, WaitingForBar: c.waiting || c.needsNewBar, Resumed: c.resumed,
		}
		if closedBars {
			nextClose := c.lastBar.Add(2 * c.step)
			if c.phaseUntil.IsZero() || nextClose.Before(c.phaseUntil) {
				o.NextBarCloseAt = nextClose.Format(time.RFC3339)
			}
			if !c.phaseUntil.IsZero() && c.phaseUntil.Before(deadline) {
				deadline = c.phaseUntil
			}
			if !c.entryDeadline.IsZero() && c.entryDeadline.Before(deadline) {
				deadline = c.entryDeadline
			}
			o.NextBarDeadline = deadline.Format(time.RFC3339)
		}
		if t := c.since.Add(hold); now.Before(t) {
			o.Left = t.Sub(now).Round(time.Second).String()
			o.Eta = t.Format(time.RFC3339)
		}
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ticker < out[j].Ticker })
	return out
}

// An account retry can still evaluate the next candle. Retain only the prior
// streak and let the retry validate its own candle, strategy and account.
func (e *Engine) pruneSandboxExecObservations(retryBars map[string]sandboxExecBar, retryBegin time.Time) {
	e.obsMu.Lock()
	defer e.obsMu.Unlock()
	for key, c := range e.obs {
		if c.lastBar.IsZero() {
			continue
		}
		ticker, _ := splitObsKey(key)
		bar := retryBars[ticker]
		if bar.gap || !bar.begin.Equal(retryBegin) || bar.step != c.step ||
			!bar.begin.Equal(c.lastBar.Add(c.step)) || !bar.phaseUntil.Equal(c.phaseUntil) {
			delete(e.obs, key)
		}
	}
}
