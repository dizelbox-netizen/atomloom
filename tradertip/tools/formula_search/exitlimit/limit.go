// Package exitlimit models price tolerance in a historical long-only replay.
// It has no broker integration. A limit is never an execution confirmation.
package exitlimit

import "github.com/shopspring/decimal"

type Quote struct {
	Entry, Debit, CreditFactor decimal.Decimal
	Limit, Tick, Noise, Low    decimal.Decimal
	MinReturn                  decimal.Decimal
}

// Bound returns the lowest allowed sell price on the exchange tick grid.
// Debit includes the paid buy commission. CreditFactor is 1 minus the sell fee.
func Bound(q Quote) (decimal.Decimal, bool) {
	if !q.Entry.IsPositive() || q.Debit.LessThan(q.Entry) || !q.CreditFactor.IsPositive() ||
		q.CreditFactor.GreaterThan(decimal.NewFromInt(1)) || !q.Tick.IsPositive() || !q.Limit.IsPositive() ||
		!q.Limit.Mod(q.Tick).IsZero() || q.Noise.IsNegative() || q.Low.IsNegative() ||
		q.MinReturn.LessThan(decimal.NewFromInt(-1)) || q.MinReturn.IsNegative() && !q.Low.IsPositive() {
		return decimal.Zero, false
	}
	target := q.Debit.Add(q.Entry.Mul(q.MinReturn))
	ticks, remainder := target.QuoRem(q.CreditFactor.Mul(q.Tick), 0)
	if remainder.IsPositive() {
		ticks = ticks.Add(decimal.NewFromInt(1))
	}
	floor := ticks.Mul(q.Tick)
	if q.Low.IsPositive() {
		n, _ := q.Low.QuoRem(q.Tick, 0)
		floor = decimal.Max(floor, n.Add(decimal.NewFromInt(1)).Mul(q.Tick))
	}
	room, _ := q.Noise.QuoRem(q.Tick, 0)
	price := decimal.Max(floor, q.Limit.Sub(room.Mul(q.Tick)))
	if !price.IsPositive() || price.GreaterThan(q.Limit) || price.Mul(q.CreditFactor).LessThan(target) {
		return decimal.Zero, false
	}
	return price, true
}
