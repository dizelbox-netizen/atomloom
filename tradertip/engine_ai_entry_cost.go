package main

import (
	"errors"
	"fmt"
	"math"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/marketmeta"
)

var errAIEntryTargetCosts = errors.New("цель ИИ не покрывает расходы на покупку и продажу")

// Check the target that the engine will use for a new long. A confirmed
// proposal recovers it from the original decision of the current cycle.
func (e *Engine) checkAIEntryTarget(a Action, held int) error {
	if !e.cfg.TakeProfit || !a.IsBuy || !isNewEntry(a, held) || a.Cover {
		return nil
	}
	target := a.AITarget
	if !a.AIDriven {
		if a.EntryDecision == nil {
			return nil
		}
		e.mu.Lock()
		target = e.entryAIObservations[a.EntryDecision.ID].target
		e.mu.Unlock()
		if target == 0 {
			return nil
		}
	}
	if a.Price <= 0 || target <= 0 || math.IsInf(target, 0) || math.IsNaN(target) {
		return fmt.Errorf("%w: нет лимита покупки или цены цели", errAIEntryTargetCosts)
	}
	// The debit uses the prepared buy limit, which already bounds the price
	// including any spread/slippage on entry. The target references a future
	// market price, so model the sale friction there and charge both fees.
	entryPrice, target := a.Price, roundPrice(target)
	exitPrice := e.cost.FillPrice(target, false)
	if source, ok := e.br.(interface {
		CachedInstrumentMetadata(string) (broker.InstrumentMetadata, bool)
	}); ok {
		if info, found := source.CachedInstrumentMetadata(a.Ticker); found {
			price, err := broker.FloorPriceToTick(entryPrice, info.Tick)
			if err != nil {
				return fmt.Errorf("%w: не удалось привести лимит покупки к шагу цены", errAIEntryTargetCosts)
			}
			entryPrice = price
			var issue string
			exitPrice, issue = marketmeta.SyntheticAdversePriceOnTick(info.Tick, target, 0, e.cost.SpreadPct, e.cost.SlippagePct, false)
			if issue != "" {
				return fmt.Errorf("%w: не удалось оценить цену продажи с шагом цены", errAIEntryTargetCosts)
			}
		}
	}
	net, positive := execution.ProjectedExitNet(1, entryPrice, -e.cost.Commission(entryPrice), exitPrice, e.cost.Commission(exitPrice))
	if !positive {
		return fmt.Errorf("%w: лимит покупки %.6g ₽, цель %.6g ₽, оценка после расходов %+.6g ₽ на акцию",
			errAIEntryTargetCosts, entryPrice, target, net)
	}
	return nil
}
