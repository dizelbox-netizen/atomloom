package main

// Файл engine_exec.go — «слой наблюдения» (trade execution layer): рекомендации движка
// (новые входы лонг/шорт и сигнальные выходы) не исполняются сразу, а берутся под
// наблюдение («в наблюдении и ведём») и исполняются только после подтверждения:
//   - решение приходит от decide() cfg.ExecConfirm циклов подряд (как --ai-confirm);
//   - и наблюдается не меньше cfg.ExecHold времени.
//
// Защитные решения исполняются ВСЕГДА сразу, минуя слой: стоп-лосс (лонг/шорт),
// тейк-профит (+ каскадная фиксация), контроль прибыли, жёсткий рез к закрытию дня,
// time-stop, rebalance. Их задерживать нельзя — иначе позиция уходит в незакрытый риск.
// Серия сбрасывается, когда сигнал исчезает из decide() или позиция перестаёт
// соответствовать виду наблюдения. Включение — оба параметра ExecConfirm>0 и ExecHold>0.

import (
	"log"
	"sort"
	"strings"
	"time"
)

// obsCandidate — состояние одной дискреционной рекомендации под наблюдением.
// kind — вид наблюдения (enterLong | enterShort | exitLong | exitShort).
// streak — сколько циклов подряд decide() приносит одно и то же решение.
// since — момент начала наблюдения (для требования минимального времени ExecHold).
type obsCandidate struct {
	kind   string
	streak int
	since  time.Time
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
func (e *Engine) applyExecObservation(now time.Time, pos map[string]int, acts []Action) []Action {
	if !e.execLayerEnabled() {
		return acts
	}
	e.obsMu.Lock()
	defer e.obsMu.Unlock()
	kept := make([]Action, 0, len(acts))
	for _, a := range acts {
		held := pos[a.Ticker]
		kind := obsKind(a, held)
		if kind == "" {
			kept = append(kept, a) // защитное/недискреционное — сразу
			continue
		}
		key := a.Ticker + "|" + kind
		c := e.obs[key]
		if c == nil {
			c = &obsCandidate{kind: kind}
			e.obs[key] = c
		}
		c.streak++
		if c.since.IsZero() {
			c.since = now
		}
		if c.streak >= e.cfg.ExecConfirm && !now.Before(c.since.Add(e.cfg.ExecHold)) {
			delete(e.obs, key) // подтверждена — исполняем и сбрасываем серию
			kept = append(kept, a)
			continue
		}
		// Ещё не подтверждена — ведём дальше, в этом цикле не исполняем.
		var left time.Duration
		if t := c.since.Add(e.cfg.ExecHold); now.Before(t) {
			left = t.Sub(now)
		}
		log.Printf("[engine] %s %s в наблюдении: циклов %d/%d, до исполнения ещё %v — ждём подтверждения торговым слоем",
			a.Ticker, arrow(a.IsBuy), c.streak, e.cfg.ExecConfirm, left.Round(time.Second))
	}
	// Сброс серий, потерявших актуальность: сигнал исчез из decide() в этом цикле или
	// позиция перестала соответствовать виду наблюдения (например, защитный выход сработал,
	// или в позицию вошли иным путём) — такой кандидат больше не подтверждается.
	for key := range e.obs {
		ticker, kind := splitObsKey(key)
		if !obsApplies(kind, pos, ticker) || !obsPresent(key, acts, pos) {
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

// obsPresent — приходит ли в этом цикле от decide() действие с данным ключом наблюдения
// (т.е. решение не «разошлось» и серия должна продолжаться).
func obsPresent(key string, acts []Action, pos map[string]int) bool {
	for _, a := range acts {
		if a.Ticker+"|"+obsKind(a, pos[a.Ticker]) == key {
			return true
		}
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
	Ticker string `json:"ticker"`
	Kind   string `json:"kind"`   // enterLong | enterShort | exitLong | exitShort
	KindRu string `json:"kindRu"` // человекопонятный вид (для плашки в интерфейсе)
	Streak int    `json:"streak"` // циклов подряд подтверждено
	Need   int    `json:"need"`   // требуется всего (--exec-confirm)
	Hold   string `json:"hold"`   // минимальное время наблюдения (--exec-hold), напр. "2m0s"
	Left   string `json:"left"`   // осталось до исполнения по времени; "" — время уже прошло
	Eta    string `json:"eta"`    // абсолютный момент исполнения (RFC3339) для живого обратного отсчёта в браузере; "" — время уже прошло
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
		ticker, kind := splitObsKey(key)
		o := obsInfo{
			Ticker: ticker,
			Kind:   kind,
			KindRu: obsKindRu[kind],
			Streak: c.streak,
			Need:   e.cfg.ExecConfirm,
			Hold:   hold.Round(time.Second).String(),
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
