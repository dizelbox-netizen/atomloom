package main

// engine_agent.go — серверная поддержка API ИИ-агента (web_agent.go).
//
// ПРИЗНАК ВЛАДЕЛЬЦА ПОЗИЦИИ: сделки, открытые ИИ-агентом (reason с префиксом
// «ИИ-агент»), получают owner=agent (карта e.agentOwned). ТОРГОВЫЙ ДВИЖОК
// такие позиции НЕ ЗАКРЫВАЕТ и не ведёт: ни стопы/тейки decide(), ни трейлинг,
// ни time-stop, ни EOD-рез, ни ensureProtects. Управление позицией агента —
// целиком на агенте (его собственные защитные ордера через /api/agent/protect
// исполняются движком как поручения агента, а не как «стратегия движка»).
// Владелец переживает смену owner при догруппах: добавление к позиции агента
// через агентский API сохраняет owner=agent; движковая позиция не становится
// агентской, а продажа агентом движковой позиции — обычный ручной выход.
//
// Атрибуция переживает закрытие сделки: на входе штампуется entryStrat
// «ИИ-агент» → закрытая сделка в хранилище имеет Strategy="ИИ-агент".

import (
	"context"
	"log"

	"tradertip/internal/tune"
	"strings"
	"time"
)

// agentReasonPrefix — метка источника заявки ИИ-агента.
const agentReasonPrefix = "ИИ-агент"

// isAgentReason — определяет заявку агента по reason.
func isAgentReason(reason string) bool {
	return strings.HasPrefix(reason, agentReasonPrefix)
}

// setAgentOwned — помечает тикер как позицию агента (on=true) или снимает метку.
func (e *Engine) setAgentOwned(ticker string, on bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.agentOwned == nil {
		e.agentOwned = map[string]bool{}
	}
	if on {
		e.agentOwned[ticker] = true
	} else {
		delete(e.agentOwned, ticker)
	}
}

// isAgentOwned — владелец позиции: true — ИИ-агент, false — движок.
func (e *Engine) isAgentOwned(ticker string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.agentOwned[ticker]
}

// IsAgentOwned — публичная проверка владельца для web-слоя.
func (e *Engine) IsAgentOwned(ticker string) bool { return e.isAgentOwned(ticker) }

// stampAgentEntryPublic — штамп атрибуции «ИИ-агент» на входе (web-слой).
func (e *Engine) stampAgentEntryPublic(ticker string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.prevStrat[ticker] = "ИИ-агент"
	e.prevStrats[ticker] = []float64{}
	if lp := e.ledger[ticker]; lp != nil {
		lp.entryStrat = "ИИ-агент"
	}
}

// AgentOwned — снимок карты владельцев (для API/тестов).
func (e *Engine) AgentOwned() map[string]bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]bool, len(e.agentOwned))
	for t, on := range e.agentOwned {
		out[t] = on
	}
	return out
}

// isClosingAction — закрывает ли действие текущую позицию тикера (по леджеру).
func (e *Engine) isClosingAction(ticker string, isBuy bool) bool {
	e.mu.Lock()
	lp := e.ledger[ticker]
	qty := 0
	if lp != nil {
		qty = lp.qty
	}
	e.mu.Unlock()
	if qty > 0 {
		return !isBuy // продажа лонга
	}
	if qty < 0 {
		return isBuy // выкуп шорта
	}
	return false
}

// filterAgentOwned — выкидывает из действий движка закрытия позиций агента.
// Вызывается в Cycle на каждом движковом действии перед размещением: так все
// пути выходов (стопы/тейки/сигналы decide, трейлинг, time-stop, EOD, защита)
// гарантированно не трогают сделки агента. Входы движка на чужом тикере с
// открытой агентской позицией тоже подавляются — позиция принадлежит агенту.
func (e *Engine) filterAgentOwned(a Action) bool {
	e.mu.Lock()
	owned := e.agentOwned[a.Ticker]
	e.mu.Unlock()
	if !owned {
		return true
	}
	if e.isClosingAction(a.Ticker, a.IsBuy) || !a.IsBuy {
		log.Printf("[agent] движковое действие подавлено (позиция принадлежит ИИ-агенту): %s %s %d шт — %s",
			a.Ticker, arrow(a.IsBuy), a.Shares, a.Reason)
		return false
	}
	return true
}

// PositionOf — позиция тикера (qty>0 лонг, qty<0 шорт) и средняя.
func (e *Engine) PositionOf(ticker string) (int, float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if lp := e.ledger[ticker]; lp != nil && lp.qty != 0 {
		return lp.qty, lp.avg
	}
	return 0, 0
}

// AgentPositions — открытые позиции с профилем входа и владельцем.
func (e *Engine) AgentPositions() []map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]map[string]any, 0, len(e.ledger))
	now := time.Now()
	for tk, lp := range e.ledger {
		if lp == nil || lp.qty == 0 {
			continue
		}
		price := e.prevPrice[tk]
		unreal := 0.0
		if price > 0 {
			unreal = (price - lp.avg) * float64(lp.qty)
		}
		owner := "engine"
		if e.agentOwned[tk] {
			owner = "agent"
		}
		out = append(out, map[string]any{
			"ticker": tk, "qty": lp.qty, "avgPrice": lp.avg, "price": price,
			"unrealPnL": unreal, "owner": owner,
			"entryTime": lp.entryTime.Format(time.RFC3339),
			"strategy":  lp.entryStrat,
			"held":      now.Sub(lp.entryTime).Round(time.Minute).String(),
		})
	}
	return out
}

// AgentOrders — рабочие (неисполненные) заявки движка.
func (e *Engine) AgentOrders() []map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]map[string]any, 0, 8)
	for _, o := range e.pending {
		if o == nil || (o.Status != statusWorking && o.Status != statusPartial) {
			continue
		}
		out = append(out, map[string]any{
			"ticker": o.Ticker, "isBuy": o.IsBuy, "qty": o.Shares, "price": o.Price,
			"status": o.Status, "reason": o.Reason, "created": o.Created.Format(time.RFC3339),
		})
	}
	return out
}

// AgentRiskSummary — действующие лимиты риска (агент учитывает их в размере).
func (e *Engine) AgentRiskSummary() map[string]any {
	c := e.cfg
	lev := c.Leverage
	if lev <= 0 {
		lev = 1
	}
	return map[string]any{
		"maxSharePct": c.MaxShare * 100, "maxPositions": c.MaxPositions,
		"maxShorts": c.MaxShorts, "minStopPct": c.MinStopPct * 100,
		"leverage": lev, "minPrice": c.MinEntryPrice, "minTurnover": c.MinTurnover,
		"timeStop": c.TimeStop.String(),
	}
}

// BlockedTickers — тикер → причина запрета входов (оси самонастройки/поведения).
func (e *Engine) BlockedTickers() map[string]string {
	if e.tuneP == nil {
		return nil
	}
	if lp, ok := e.tuneP.(*tune.LiveProvider); ok {
		return lp.BlockedAxes()
	}
	return nil
}

// agentProtect — защитные уровни, порученные агентом для своей позиции.
type agentProtect struct {
	Stop float64 // стоп-лосс (цена); 0 — не задан
	Take float64 // тейк-профит (цена); 0 — не задан
}

// SetAgentProtect — агент поручает движку защитные уровни для СВОЕЙ позиции.
func (e *Engine) SetAgentProtect(ticker string, stop, take float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if stop <= 0 && take <= 0 {
		delete(e.agentProtects, ticker)
		return
	}
	e.agentProtects[ticker] = agentProtect{Stop: stop, Take: take}
}

// CheckAgentProtects — исполнение поручений агента: цена коснулась уровня —
// рыночный выход с атрибуцией агента. Вызывается из Cycle (поручение агента,
// НЕ движковая стратегия).
func (e *Engine) CheckAgentProtects(now time.Time) {
	e.mu.Lock()
	jobs := make([]struct {
		tk          string
		stop, take  float64
		qty         int
	}, 0, len(e.agentProtects))
	for tk, p := range e.agentProtects {
		lp := e.ledger[tk]
		if lp == nil || lp.qty == 0 {
			delete(e.agentProtects, tk)
			continue
		}
		price := e.prevPrice[tk]
		if price <= 0 {
			continue
		}
		if p.Stop > 0 && price <= p.Stop {
			jobs = append(jobs, struct {
				tk         string
				stop, take float64
				qty        int
			}{tk, p.Stop, p.Take, lp.qty})
		} else if p.Take > 0 && price >= p.Take {
			jobs = append(jobs, struct {
				tk         string
				stop, take float64
				qty        int
			}{tk, p.Stop, p.Take, lp.qty})
		}
	}
	e.mu.Unlock()
	for _, j := range jobs {
		if err := e.ManualOrder(context.Background(), false, j.tk, j.qty, e.prevPrice[j.tk],
			"ИИ-агент: защитный ордер агента сработал"); err == nil {
			e.SetAgentProtect(j.tk, 0, 0)
		}
	}
}

// RiskCanEnter — текстовая причина отказа риск-блока ("" — пускает).
func (e *Engine) RiskCanEnter(now time.Time) string {
	if r := e.rk.CanEnter(now); !r.Allow {
		return "риск-блок: " + r.Reason
	}
	return ""
}
