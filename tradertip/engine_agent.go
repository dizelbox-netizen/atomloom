package main

// engine_agent.go — серверная поддержка API ИИ-агента (web_agent.go).
//
// ПРИЗНАК ВЛАДЕЛЬЦА ПОЗИЦИИ: owner=agent сохраняет источник сделки.
// Он не отключает независимые выходы движка. Движок может сокращать позицию
// любого владельца, но не наращивает позицию агента своими входами.
// Дополнительные стоп/тейк агента проходят общий контур исполнения.
//
// Атрибуция переживает закрытие сделки: на входе штампуется entryStrat
// «ИИ-агент» → закрытая сделка в хранилище имеет Strategy="ИИ-агент".

import (
	"log"
	"strings"
	"time"
	"tradertip/internal/tune"
)

// agentReasonPrefix — метка источника заявки ИИ-агента.
const agentReasonPrefix = "ИИ-агент"

// isAgentReason — определяет заявку агента по reason.
func isAgentReason(reason string) bool {
	return strings.HasPrefix(reason, agentReasonPrefix)
}

// isAgentOwned — владелец позиции: true — ИИ-агент, false — движок.
func (e *Engine) isAgentOwned(ticker string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.agentOwned[ticker]
}

// IsAgentOwned — публичная проверка владельца для web-слоя.
func (e *Engine) IsAgentOwned(ticker string) bool { return e.isAgentOwned(ticker) }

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

// filterAgentOwned permits bounded reductions regardless of attribution.
// Ownership cannot suppress stops, time/EOD exits, or authorize new exposure.
func (e *Engine) filterAgentOwned(a Action) bool {
	e.mu.Lock()
	owned := e.agentOwned[a.Ticker]
	held := 0
	if lp := e.ledger[a.Ticker]; lp != nil {
		held = lp.qty
	}
	e.mu.Unlock()
	if !owned {
		return true
	}
	if a.Shares > 0 && ((held > 0 && !a.IsBuy && a.Shares <= held) ||
		(held < 0 && a.IsBuy && a.Shares <= -held)) {
		return true
	}
	log.Printf("[agent] вход движка в позицию ИИ-агента отклонён: %s %s %d шт", a.Ticker, arrow(a.IsBuy), a.Shares)
	return false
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
		condition, hasCondition := e.agentProtects[tk]
		var agentCondition any
		if hasCondition {
			agentCondition = condition
		}
		out = append(out, map[string]any{
			"riskExempt": false, "agentProtection": agentCondition,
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
		if !e.pendingUsableLocked(o) {
			continue
		}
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

// RiskCanEnter — текстовая причина отказа риск-блока ("" — пускает).
func (e *Engine) RiskCanEnter(now time.Time) string {
	if r := e.rk.CanEnterWithSession(now, e.sessionDecision("", now).ReviewedOpen != nil); !r.Allow {
		return "риск-блок: " + r.Reason
	}
	return ""
}
