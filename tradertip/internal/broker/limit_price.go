package broker

import (
	"fmt"
	"math"
	"math/big"
	"strconv"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

// Amounts on the wire are integral nanorubles. Compare cross-products so a
// lot, a partial fill or a very large total never requires rounded division.
type priceParts interface {
	GetUnits() int64
	GetNano() int32
}

func priceNanos(p priceParts) *big.Int {
	units := new(big.Int).Mul(big.NewInt(p.GetUnits()), big.NewInt(1_000_000_000))
	return units.Add(units, big.NewInt(int64(p.GetNano())))
}

func withinLimit(amount priceParts, shares int, bound priceParts, boundShares int, buy bool) bool {
	cost := priceNanos(amount)
	cost.Mul(cost, big.NewInt(int64(boundShares)))
	maxOrMin := priceNanos(bound)
	maxOrMin.Mul(maxOrMin, big.NewInt(int64(shares)))
	cmp := cost.Cmp(maxOrMin)
	if buy {
		return cmp <= 0
	}
	return cmp >= 0
}

// The decoder has already validated amounts, currencies, counts and stages.
// The wire may contain only stages, only the total, or both.
func stateFillsWithinLimit(s *pb.OrderState, filled int, bound priceParts, boundShares int) bool {
	buy := s.Direction == pb.OrderDirection_ORDER_DIRECTION_BUY
	for _, stage := range s.Stages {
		if !withinLimit(stage.Price, 1, bound, boundShares, buy) {
			return false
		}
	}
	return s.ExecutedOrderPrice == nil || withinLimit(s.ExecutedOrderPrice, filled, bound, boundShares, buy)
}

// AllowsPrice checks the owner's persisted boundary in normalized observations.
// Allow one floating-point rounding step for conversion of an aggregate to a
// unit price. At the broker boundary the integral wire amounts are checked exactly.
func (r OrderRequest) AllowsPrice(unit float64) bool {
	if !finite(unit) || unit <= 0 || !finite(r.Limit) || r.Limit < 0 {
		return false
	}
	if r.Limit == 0 {
		return true
	}
	if r.IsBuy {
		return unit <= math.Nextafter(r.Limit, math.Inf(1))
	}
	return unit >= math.Nextafter(r.Limit, math.Inf(-1))
}

// FloorPriceToTick rounds down using the same decimal grid as a buy limit.
func FloorPriceToTick(price, tick float64) (float64, error) {
	q, err := limitQuotation(price, tick, true)
	if err != nil {
		return 0, err
	}
	return quotationToFloat(q), nil
}

// Preserve the requested bound: buy <= maximum, sell >= minimum. Exact decimal
// arithmetic avoids nearest-tick and float-to-nanos widening of that bound.
func limitQuotation(limit, tick float64, buy bool) (*pb.Quotation, error) {
	if !finite(limit) || !finite(tick) || limit <= 0 || tick <= 0 {
		return nil, fmt.Errorf("positive finite limit and known tick required")
	}
	price, priceOK := new(big.Rat).SetString(strconv.FormatFloat(limit, 'f', -1, 64))
	step, stepOK := new(big.Rat).SetString(strconv.FormatFloat(tick, 'f', -1, 64))
	if !priceOK || !stepOK {
		return nil, fmt.Errorf("limit/tick decimal representation unavailable")
	}
	nanoScale := big.NewInt(1_000_000_000)
	stepNanos := new(big.Rat).Mul(step, new(big.Rat).SetInt(nanoScale))
	if !stepNanos.IsInt() {
		return nil, fmt.Errorf("tick cannot be represented by API nanos")
	}
	quantity := new(big.Rat).Quo(price, step)
	count, remainder := new(big.Int).QuoRem(quantity.Num(), quantity.Denom(), new(big.Int))
	if !buy && remainder.Sign() > 0 {
		count.Add(count, big.NewInt(1))
	}
	nanos := new(big.Int).Mul(count, stepNanos.Num())
	if nanos.Sign() <= 0 {
		return nil, fmt.Errorf("limit is below one executable tick")
	}
	units, fraction := new(big.Int).QuoRem(nanos, nanoScale, new(big.Int))
	if !units.IsInt64() {
		return nil, fmt.Errorf("limit exceeds API quotation range")
	}
	return &pb.Quotation{Units: units.Int64(), Nano: int32(fraction.Int64())}, nil
}
