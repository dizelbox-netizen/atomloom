package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// Transient observations of the trading loop. These fields never authorize
// an order and are not restored as evidence of a new process being healthy.
type cycleObservation struct {
	State                 string    `json:"state"`
	Stage                 string    `json:"stage"`
	StartedAt             time.Time `json:"startedAt"`
	FinishedAt            time.Time `json:"finishedAt"`
	nextClosedCheckAt     time.Time
	accountRetryUntil     time.Time
	orbRetryUntil         time.Time
	closedIntervalMinutes int
	Quotes                int   `json:"quotes"`
	QuoteElapsedMS        int64 `json:"quoteElapsedMS,omitempty"`
	AccountElapsedMS      int64 `json:"accountElapsedMS,omitempty"`
	DecisionAfterQuotesMS int64 `json:"decisionAfterQuotesMS,omitempty"`
	QuoteDeadlineReached  bool  `json:"quoteDeadlineReached,omitempty"`
	ClosedSandboxCandles  bool  `json:"closedSandboxCandles,omitempty"`
	InvalidPrices         int   `json:"invalidPrices"`
	ExpiredSourceBars     int   `json:"expiredSourceBars,omitempty"`
	ExpiredAfterReadM5    int   `json:"expiredAfterReadM5,omitempty"`
	CandleReadTimeouts    int   `json:"candleReadTimeouts,omitempty"`
	EntryDataIssues       int   `json:"entryDataIssues"`
	BuySignals            int   `json:"buySignals"`
	Decisions             int   `json:"decisions"`
	ConfirmationWaits     int   `json:"confirmationWaits,omitempty"`
	Proposed              int   `json:"proposed"`
	ProposalErrors        int   `json:"proposalErrors"`
	PlacementAttempts     int   `json:"placementAttempts"`
	PlacementOK           int   `json:"placementReturnedOK"` // not a broker fill acknowledgement
	PlacementErrors       int   `json:"placementErrors"`
	ResearchBlocked       int   `json:"researchReleaseBlocked"`
}

type cycleObserver struct {
	engine    *Engine
	sequence  uint64
	finished  bool
	decisions *cycleDecisionBuilder
}

func (e *Engine) beginCycleObservation() *cycleObserver {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cycleSequence++
	e.cycleObservation = cycleObservation{State: "running", Stage: "context", StartedAt: time.Now()}
	return &cycleObserver{engine: e, sequence: e.cycleSequence}
}

func (o *cycleObserver) update(f func(*cycleObservation)) {
	o.engine.mu.Lock()
	defer o.engine.mu.Unlock()
	if o.sequence == o.engine.cycleSequence {
		f(&o.engine.cycleObservation)
	}
}

func (o *cycleObserver) stage(stage string) {
	o.update(func(s *cycleObservation) { s.Stage = stage })
}

func (o *cycleObserver) finish(state, stage string) {
	o.finished = true
	finishedAt := time.Now()
	var report *cycleDecisionReport
	if state == "completed" {
		report = o.decisions.complete(finishedAt)
	}
	waits := 0
	if report != nil {
		for _, symbol := range report.Symbols {
			waits += len(symbol.Awaiting)
		}
	}
	published := false
	o.update(func(s *cycleObservation) {
		s.State, s.Stage, s.FinishedAt = state, stage, finishedAt
		s.ConfirmationWaits = waits
		if report != nil {
			completed := *s
			report.Observation = &completed
			o.engine.lastCycleDecisions = report
			published = true
		}
	})
	if published {
		o.engine.saveCycleDecision(report)
	}
}

func (o *cycleObserver) end(ctx context.Context) {
	if o.finished {
		return
	}
	state := "interrupted"
	if ctx != nil && ctx.Err() != nil {
		state = "cancelled"
	}
	o.finished = true
	o.update(func(s *cycleObservation) { s.State, s.FinishedAt = state, time.Now() })
}

func (o *cycleObserver) quotes(quotes []Quote, now time.Time, requireFresh bool) {
	o.update(func(s *cycleObservation) {
		s.Quotes = len(quotes)
		s.InvalidPrices, s.ExpiredSourceBars, s.EntryDataIssues, s.BuySignals = 0, 0, 0, 0
		s.CandleReadTimeouts, s.ExpiredAfterReadM5 = 0, 0
		for _, q := range quotes {
			countedBuy := false
			if issue := sourceQuotePriceIssue(q, now, requireFresh); issue != "" {
				s.InvalidPrices++
				switch issue {
				case "entry_source_bar_expired":
					s.ExpiredSourceBars++
					if s.ClosedSandboxCandles {
						until := sandboxM5FreshReceiptUntil(q.EntryMarket)
						if !until.IsZero() && now.After(until) {
							s.ExpiredAfterReadM5++
						}
					}
				case entrySourceCandleReadDeadline:
					s.CandleReadTimeouts++
				}
			} else if q.EntryDataIssue != "" {
				s.EntryDataIssues++
			} else if q.Raw == strategy.Buy {
				s.BuySignals++
				countedBuy = true
			}
			if o.decisions != nil {
				o.decisions.symbol(q.Ticker).CountedBuy = &countedBuy
			}
		}
	})
}

// Return a deadline only for a verified closed M5 that was still fresh when
// received. A historical candle received after this deadline was already stale.
func sandboxM5FreshReceiptUntil(m *trades.EntryMarketData) time.Time {
	if m == nil || m.IntervalMinutes != int(sandboxConfirmationInterval/time.Minute) ||
		m.VolumeReceiptID == "" || !m.BarBegin.Equal(m.BarBegin.Truncate(sandboxConfirmationInterval)) ||
		m.Validate() != nil {
		return time.Time{}
	}
	closeAt := m.BarBegin.Add(sandboxConfirmationInterval)
	until := closeAt.Add(trades.EntrySignalTTL)
	if m.ObservedAt.Before(closeAt) || m.ObservedAt.After(until) {
		return time.Time{}
	}
	return until
}

func (o *cycleObserver) proposal(err error) {
	o.update(func(s *cycleObservation) {
		if err == nil {
			s.Proposed++
		} else {
			s.ProposalErrors++
			if researchEntryReleaseDenied(err) {
				s.ResearchBlocked++
			}
		}
	})
}

func (o *cycleObserver) placement(err error) {
	o.update(func(s *cycleObservation) {
		if err == nil {
			s.PlacementOK++
		} else {
			s.PlacementErrors++
			if researchEntryReleaseDenied(err) {
				s.ResearchBlocked++
			}
		}
	})
}

func researchEntryReleaseDenied(err error) bool {
	return errors.Is(err, errResearchForecastRelease) || errors.Is(err, errResearchBehaviorRelease) || errors.Is(err, errResearchExperienceRelease)
}

func (e *Engine) CycleObservation() cycleObservation {
	observation, _ := e.cycleStatusSnapshot()
	return observation
}

func (e *Engine) cycleStatusSnapshot() (cycleObservation, *cycleDecisionReport) {
	if e == nil {
		return cycleObservation{State: "disabled"}, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.cycleObservation
	if s.State == "" {
		s.State = "not_started"
	}
	return s, e.lastCycleDecisions
}

func cycleObservationText(s cycleObservation) string {
	stage := map[string]string{
		"context": "проверка запуска", "account_precheck": "сверка счёта перед загрузкой котировок",
		"entry_cancellation": "отмена рабочих входов", "account_after_entry_cancellation": "сверка после отмены рабочих входов",
		"quotes": "получение котировок", "account": "сверка счёта и заявок",
		"account_refresh": "повторная сверка счёта перед расчётом риска",
		"behavior":        "обновление рыночного контекста", "decision": "подготовка решений",
		"execution": "проверка и обработка заявок", "checkpoint": "сохранение состояния",
	}[s.Stage]
	if stage == "" {
		stage = "завершение"
	}
	switch s.State {
	case "disabled":
		return "торговый движок выключен"
	case "not_started":
		return "ожидается первый торговый цикл после запуска"
	case "running":
		return "цикл выполняется: " + stage
	case "waiting":
		return fmt.Sprintf("счёт сверен. Следующая проверка закрытой свечи M%d в %s МСК", s.closedIntervalMinutes,
			s.nextClosedCheckAt.In(risk.MSK).Format("15:04:05"))
	case "blocked":
		return "цикл не завершён — недоступно: " + stage
	case "cancelled", "interrupted":
		return "цикл прерван: " + stage
	case "completed":
		if s.ResearchBlocked > 0 {
			return fmt.Sprintf("последний цикл: %d входов запрещены — исследовательские модули не прошли независимый допуск", s.ResearchBlocked)
		}
		if s.PlacementErrors+s.ProposalErrors > 0 {
			return "последний цикл: часть заявок отклонена — проверьте ошибки и причины отказов"
		}
		if s.Proposed == 0 && s.PlacementAttempts == 0 {
			if s.ClosedSandboxCandles && s.ExpiredSourceBars > 0 && s.InvalidPrices == s.Quotes {
				if !s.FinishedAt.IsZero() && s.ExpiredAfterReadM5 == 0 {
					step, delay, usable := sandboxConfirmationInterval, sandboxClosedM5StartDelay, trades.EntrySignalTTL
					if s.closedIntervalMinutes == 1 {
						step, delay, usable = time.Minute, orbFirstReadDelay, time.Minute
					}
					closeAt := s.FinishedAt.Truncate(step)
					if !s.StartedAt.Before(closeAt.Add(usable)) {
						next := closeAt.Add(step + delay)
						return fmt.Sprintf("Проверка счёта и заявок завершена. Следующая проверка закрытых свечей M%d в %s МСК", int(step/time.Minute), next.In(risk.MSK).Format("15:04:05"))
					}
				}
				text := fmt.Sprintf("в последнем цикле истёк срок M5 Sandbox для %d бумаг", s.ExpiredSourceBars)
				if s.ExpiredAfterReadM5 > 0 {
					text += fmt.Sprintf(" · после получения — у %d", s.ExpiredAfterReadM5)
				}
				return text + ". Движок ждёт новые закрытые свечи"
			}
			if s.BuySignals > 0 || s.Decisions > 0 || s.ConfirmationWaits > 0 {
				text := fmt.Sprintf("последний цикл завершён без новых заявок. Сигналы покупки %d · кандидатов по стратегиям %d", s.BuySignals, s.Decisions)
				if s.ConfirmationWaits > 0 {
					text += fmt.Sprintf(" · ждут подтверждения %d", s.ConfirmationWaits)
				}
				return text
			}
			return "последний цикл завершён без новых заявок — проверьте сигналы и причины отказов"
		}
		return "последний цикл завершён; фактические статусы — в списке заявок"
	default:
		return "состояние торгового цикла недоступно"
	}
}
