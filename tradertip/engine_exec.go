package main

// Файл engine_exec.go — «слой наблюдения» (trade execution layer): рекомендации движка
// (новые входы лонг/шорт и сигнальные выходы) не исполняются сразу, а берутся под
// наблюдение («в наблюдении и ведём») и исполняются только после подтверждения:
//   - решение приходит от decide() cfg.ExecConfirm циклов подряд;
//   - и наблюдается не меньше cfg.ExecHold времени.
//
// В Sandbox вход подтверждают разные закрытые M5 одной стратегии.
//
// Защитные решения исполняются ВСЕГДА сразу, минуя слой: стоп-лосс (лонг/шорт),
// тейк-профит (+ каскадная фиксация), контроль прибыли, жёсткий рез к закрытию дня,
// time-stop, rebalance. Их задерживать нельзя — иначе позиция уходит в незакрытый риск.
// Исчезновение сигнала или изменение позиции сбрасывают серию. Серия Sandbox
// может переждать короткую паузу до следующей закрытой M5.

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
	streak     int
	strategy   string
	since      time.Time
	lastBar    time.Time
	phaseUntil time.Time
	waiting    bool
}

const sandboxConfirmationInterval = 5 * time.Minute

type sandboxExecBar struct {
	begin, observedAt, phaseUntil, entryDeadline time.Time
	receiptID                                    string
	gap                                          bool
}

// Only a recent read of the same closed M5 can explain an expected gap.
// Transport failures, missing lots, other filters and an overdue next M5 all
// leave the ticker absent, so the observer discards the series.
func (e *Engine) sandboxExecBars(now time.Time, quotes []Quote, canEnter bool, blocked, working map[string]bool) map[string]sandboxExecBar {
	out := make(map[string]sandboxExecBar)
	if !canEnter {
		return out
	}
	seen := make(map[string]bool, len(quotes))
	for _, q := range quotes {
		ticker := q.Ticker
		if seen[ticker] {
			delete(out, ticker)
			continue
		}
		seen[ticker] = true
		m := q.EntryMarket
		if blocked[ticker] || working[ticker] || q.SanityBad || m == nil || m.VolumeReceiptID == "" ||
			m.IntervalMinutes != int(sandboxConfirmationInterval/time.Minute) || m.Validate() != nil ||
			!m.BarBegin.Equal(m.BarBegin.Truncate(sandboxConfirmationInterval)) ||
			m.BarBegin.Add(sandboxConfirmationInterval).After(m.ObservedAt) ||
			m.ObservedAt.After(now) || now.Sub(m.ObservedAt) > trades.EntrySignalTTL {
			continue
		}
		hasNoIssue := q.Error == "" && q.PriceDataIssue == "" && q.EntryDataIssue == ""
		expiredOnly := q.PriceDataIssue == "entry_source_bar_expired" && q.EntryDataIssue == q.PriceDataIssue
		gap := (hasNoIssue || expiredOnly) &&
			now.After(m.BarBegin.Add(sandboxConfirmationInterval+trades.EntrySignalTTL)) &&
			!now.After(sandboxNextConfirmationDeadline(m.BarBegin))
		if !gap && (!hasNoIssue || m.ValidateFreshness(now) != nil) {
			continue
		}
		session := e.sessionDecision(ticker, now)
		if session.EntryAllowed && session.configuredWindowReason(e.cfg, now) == "" {
			out[ticker] = sandboxExecBar{m.BarBegin, m.ObservedAt, session.PhaseUntil, session.EntryDeadline, m.VolumeReceiptID, gap}
		}
	}
	return out
}

func sandboxNextConfirmationDeadline(begin time.Time) time.Time {
	return begin.Add(2*sandboxConfirmationInterval + trades.EntrySignalTTL)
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
func (e *Engine) applyExecObservation(now time.Time, pos map[string]int, acts []Action, sandboxBars map[string]sandboxExecBar, report *cycleDecisionBuilder) []Action {
	if !e.execLayerEnabled() {
		return acts
	}
	e.obsMu.Lock()
	defer e.obsMu.Unlock()
	kept := make([]Action, 0, len(acts))
	present := make(map[string]bool, len(acts))
	for _, a := range acts {
		held := pos[a.Ticker]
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
			switch {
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
			case d.Market.VolumeReceiptID != bar.receiptID || d.Market.IntervalMinutes != int(sandboxConfirmationInterval/time.Minute) ||
				!d.Market.BarBegin.Equal(bar.begin) || !d.Market.ObservedAt.Equal(bar.observedAt):
				refusal = "confirmation_bar_mismatch"
			case c != nil && !c.lastBar.IsZero() && bar.begin.Before(c.lastBar):
				refusal = "confirmation_bar_regressed"
			}
			if refusal != "" {
				log.Printf("[engine] %s %s подтверждение входа остановлено: %s", a.Ticker, arrow(a.IsBuy), refusal)
				if report != nil {
					report.execution(a, held, refusal, nil)
				}
				delete(e.obs, key)
				continue
			}
			if c == nil || c.strategy != d.Strategy || !c.phaseUntil.Equal(bar.phaseUntil) || bar.begin.After(c.lastBar.Add(sandboxConfirmationInterval)) {
				c = &obsCandidate{strategy: d.Strategy, since: now, phaseUntil: bar.phaseUntil}
			}
			if !bar.begin.Equal(c.lastBar) {
				c.lastBar = bar.begin
				c.streak++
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
		if c.streak >= e.cfg.ExecConfirm && !now.Before(c.since.Add(e.cfg.ExecHold)) {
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
			delete(e.obs, key)
		case present[key]:
			continue
		case bar.gap && c.lastBar.Equal(bar.begin) && c.phaseUntil.Equal(bar.phaseUntil):
			c.waiting = true
		default:
			delete(e.obs, key)
		}
	}
	return kept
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
	Ticker        string `json:"ticker"`
	Strategy      string `json:"strategy,omitempty"`
	Kind          string `json:"kind"`   // enterLong | enterShort | exitLong | exitShort
	KindRu        string `json:"kindRu"` // человекопонятный вид (для плашки в интерфейсе)
	Streak        int    `json:"streak"` // циклов подряд подтверждено
	Need          int    `json:"need"`   // требуется всего (--exec-confirm)
	Hold          string `json:"hold"`   // минимальное время наблюдения (--exec-hold), напр. "2m0s"
	Left          string `json:"left"`   // осталось до исполнения по времени; "" — время уже прошло
	Eta           string `json:"eta"`    // абсолютный момент исполнения (RFC3339) для живого обратного отсчёта в браузере; "" — время уже прошло
	ClosedBars    bool   `json:"closedBars,omitempty"`
	WaitingForBar bool   `json:"waitingForBar,omitempty"`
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
		closedBars := !c.lastBar.IsZero()
		if closedBars && now.After(sandboxNextConfirmationDeadline(c.lastBar)) {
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
			ClosedBars: closedBars, WaitingForBar: c.waiting,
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

func (e *Engine) clearSandboxExecObservations() {
	e.obsMu.Lock()
	defer e.obsMu.Unlock()
	for key, c := range e.obs {
		if !c.lastBar.IsZero() {
			delete(e.obs, key)
		}
	}
}
