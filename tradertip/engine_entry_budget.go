package main

// Final size arithmetic has no broker, model, mutable engine or clock. Its
// inputs are existing owner limits; missing limits never acquire new defaults.
import (
	"fmt"
	"math"
	"sort"

	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

func nonnegativeEntryAmount(x float64) bool {
	return x >= 0 && !math.IsNaN(x) && !math.IsInf(x, 0)
}

// Reduce a known positive count without converting an unbounded quotient to
// int. The existing per-order count cap is applied before calling this helper.
func constrainEntryQuantity(shares int, budget, perShare float64) int {
	if shares <= 0 || !nonnegativeEntryAmount(budget) || !nonnegativeEntryAmount(perShare) || perShare == 0 {
		return 0
	}
	if amount := float64(shares) * perShare; nonnegativeEntryAmount(amount) && amount <= budget {
		return shares
	}
	quotient := budget / perShare
	if !nonnegativeEntryAmount(quotient) || quotient >= float64(shares) {
		return 0
	}
	quantity := int(quotient)
	if float64(quantity)*perShare > budget {
		quantity-- // division can round up at an integer boundary
	}
	return quantity
}

func meetsEntryMinimum(a Action, minimum float64) bool {
	if !nonnegativeEntryAmount(minimum) || a.Shares <= 0 || a.Price <= 0 {
		return false
	}
	notional := float64(a.Shares) * a.Price
	return nonnegativeEntryAmount(notional) && notional >= minimum
}

func constrainAdaptiveEntryQuantity(shares int, equity, limit, scale, price float64) int {
	if scale == 1 {
		return shares
	}
	if !validFractionFlag(limit, false) || !validFractionFlag(scale, false) {
		return 0
	}
	return constrainEntryQuantity(shares, equity*limit*scale, price)
}

// The two amounts are from the same sizing or submission check.
type adaptiveOrderLimit struct {
	Scale       float64 `json:"scale"`
	CapacityRUB float64 `json:"capacityRub"`
	RequiredRUB float64 `json:"requiredRub"`
}

func (*adaptiveOrderLimit) Error() string { return "entry exceeds current adaptive capital cap" }

func adaptiveEntryMinimumBelow(equity, fraction, scale, minimum float64, lot int, price float64) *adaptiveOrderLimit {
	if !nonnegativeEntryAmount(minimum) || equity <= 0 || !nonnegativeEntryAmount(equity) ||
		!validFractionFlag(scale, false) || scale >= 1 || !validFractionFlag(fraction, false) {
		return nil
	}

	required := minimum
	if lot > 0 && price > 0 && nonnegativeEntryAmount(price) {
		// Use the same multiplication as the final order check so a
		// quotient rounded at an integer boundary can't add an extra lot.
		maxLots := maxSharesPerOrder / lot
		lots := sort.Search(maxLots, func(i int) bool {
			return float64((i+1)*lot)*price >= minimum
		}) + 1
		if lots > maxLots {
			return nil
		}
		required = float64(lots*lot) * price
	}
	capacity := equity * fraction * scale
	if !nonnegativeEntryAmount(required) || capacity >= required {
		return nil
	}
	return &adaptiveOrderLimit{Scale: scale, CapacityRUB: capacity, RequiredRUB: required}
}

func calculateEntryRiskBudget(a Action, rc risk.Config, orderLimit, minimum, equity float64, held, lot int, adaptiveScale float64) Action {
	deny := func() Action { a.Shares = 0; return a }
	if a.Shares <= 0 || !nonnegativeEntryAmount(a.Price) || a.Price == 0 || !nonnegativeEntryAmount(equity) || equity == 0 ||
		!nonnegativeEntryAmount(a.StopDist) || !nonnegativeEntryAmount(minimum) || lot <= 0 || !validFractionFlag(orderLimit, true) || !validFractionFlag(rc.PerTradeRisk, true) {
		return deny()
	}
	limit := rc.MaxPosShare
	if a.Short {
		limit = rc.MaxShortShare
	}
	if !validFractionFlag(limit, true) {
		return deny()
	}
	limit = entryCapitalFraction(orderLimit, limit)
	if a.Shares > maxSharesPerOrder {
		a.Shares = maxSharesPerOrder
	}
	if a.StopDist > 0 && rc.PerTradeRisk > 0 {
		a.Shares = constrainEntryQuantity(a.Shares, rc.PerTradeRisk*equity, a.Price*a.StopDist)
	}
	if limit > 0 {
		available := equity * limit
		if held > 0 && a.IsBuy && !a.Short {
			available -= float64(held) * a.Price
		}
		if available < 0 {
			available = 0
		}
		a.Shares = constrainEntryQuantity(a.Shares, available, a.Price)
	}
	// The adaptive limit caps this order independently of the existing position.
	a.Shares = constrainAdaptiveEntryQuantity(a.Shares, equity, limit, adaptiveScale, a.Price)
	a.Shares = (a.Shares / lot) * lot
	if !meetsEntryMinimum(a, minimum) {
		return deny()
	}
	return a
}

func calculateEntryCashBudget(a Action, cost execution.CostModel, minimum, free, leverage float64, lot int) (Action, float64) {
	deny := func() (Action, float64) { a.Shares = 0; return a, 0 }
	if a.Shares <= 0 || !nonnegativeEntryAmount(a.Price) || a.Price == 0 || !nonnegativeEntryAmount(free) || free == 0 ||
		!nonnegativeEntryAmount(minimum) || lot <= 0 || !nonnegativeEntryAmount(cost.CommissionPct) || !nonnegativeEntryAmount(cost.SpreadPct) || !nonnegativeEntryAmount(cost.SlippagePct) {
		return deny()
	}
	if a.Shares > maxSharesPerOrder {
		a.Shares = maxSharesPerOrder
	}
	var perShare float64
	if a.Short {
		if !nonnegativeEntryAmount(leverage) {
			return deny()
		}
		if leverage < 1 {
			leverage = 1 // existing no-leverage compatibility, never an increase
		}
		perShare = a.Price/leverage + a.Price*(cost.CommissionPct+cost.SpreadPct+cost.SlippagePct)
	} else {
		perShare = cost.FillPrice(a.Price, true) * (1 + cost.CommissionPct)
	}
	a.Shares = constrainEntryQuantity(a.Shares, free, perShare)
	a.Shares = (a.Shares / lot) * lot
	reserve := perShare * float64(a.Shares)
	if reserve > free && a.Shares >= lot {
		a.Shares -= lot // conservative correction at a floating-point boundary
		reserve = perShare * float64(a.Shares)
	}
	if !meetsEntryMinimum(a, minimum) || !nonnegativeEntryAmount(reserve) || reserve == 0 || reserve > free {
		return deny()
	}
	return a, reserve
}

func (e *Engine) checkConfiguredEntryMinimum(a Action) error {
	return checkEntryMinimumValue(a, e.cfg.MinPositionValue)
}

func checkEntryMinimumValue(a Action, minimum float64) error {
	if !nonnegativeEntryAmount(minimum) || minimum > 0 && !meetsEntryMinimum(a, minimum) {
		return fmt.Errorf("entry below configured minimum position value or minimum unavailable")
	}
	return nil
}
