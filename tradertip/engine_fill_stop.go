package main

import "math"

// Caller holds mu inside the fillMu transaction, before its checkpoint. This
// consumes the submitted order's sizing declaration, never a later quote.
func (e *Engine) bindFilledLongStopLocked(ticker string, buy bool, lp *ledgerPos, order *orderFillEvidence) {
	if lp.qty <= 0 {
		return
	}
	if buy && order != nil && order.SizingStopDist != 0 {
		price, distance := order.SizingLimitPrice, order.SizingStopDist
		if !fillNumber(price) || price <= 0 || !fillNumber(distance) || distance <= 0 || distance >= 1 {
			e.accountingHaltLocked(ticker, "invalid filled entry sizing stop")
			return
		}
		stop := price - price*distance
		if !fillNumber(stop) || stop <= 0 {
			e.accountingHaltLocked(ticker, "invalid filled entry sizing boundary")
			return
		}
		lp.sizingStop = math.Max(lp.sizingStop, stop)
	}
	if lp.sizingStop <= 0 { // Legacy execution has no original sizing declaration.
		return
	}
	if !fillNumber(e.stops[ticker]) {
		e.accountingHaltLocked(ticker, "invalid active stop during execution")
		e.stops[ticker] = lp.sizingStop
	}
	e.stops[ticker] = math.Max(e.stops[ticker], lp.sizingStop)
	if buy {
		if lp.avg > lp.sizingStop {
			e.entryStops[ticker] = (lp.avg - lp.sizingStop) / lp.avg
		} else if order != nil && order.SizingStopDist > 0 {
			// A better fill can already be below the planned stop. Preserve the
			// declared risk denominator; the absolute stop still triggers an exit.
			e.entryStops[ticker] = order.SizingStopDist
		}
	}
}

// Missing legacy declarations stay missing. A saved declared boundary can
// repair its derived stop maps without using post-restart market information.
// Caller holds mu after restoring ledger and entryStops.
func (e *Engine) restoreFilledSizingStopsLocked() {
	for ticker, lp := range e.ledger {
		if lp == nil || lp.sizingStop == 0 {
			continue
		}
		if !fillNumber(lp.sizingStop) || lp.sizingStop < 0 || lp.qty <= 0 || !fillNumber(lp.avg) || lp.avg <= 0 {
			e.accountingHaltLocked(ticker, "invalid saved sizing stop boundary")
			continue
		}
		if !fillNumber(e.stops[ticker]) {
			e.accountingHaltLocked(ticker, "invalid saved active stop")
			e.stops[ticker] = lp.sizingStop
		}
		e.stops[ticker] = math.Max(e.stops[ticker], lp.sizingStop)
		if !fillNumber(e.entryStops[ticker]) || e.entryStops[ticker] <= 0 {
			if lp.avg > lp.sizingStop {
				e.entryStops[ticker] = (lp.avg - lp.sizingStop) / lp.avg
			} else {
				e.accountingHaltLocked(ticker, "saved sizing stop lacks positive risk distance")
			}
		}
	}
}
