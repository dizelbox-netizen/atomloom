package broker

import (
	"fmt"
	"math"
	"strings"
)

// ReductionCapacity reserves the unfilled remainder of every same-side order.
// A portfolio quantity includes shares already committed to those orders.
// It describes one observation, not an atomic exchange reduce-only guarantee.
func ReductionCapacity(ticker string, buy bool, held int, orders []Order) (int, error) {
	if held == -int(^uint(0)>>1)-1 || (buy && held >= 0) || (!buy && held <= 0) {
		return 0, fmt.Errorf("no matching position to reduce")
	}
	capacity := held
	if buy {
		capacity = -held
	}
	seen := make(map[string]bool, len(orders))
	for _, o := range orders {
		if strings.TrimSpace(o.ID) == "" || strings.TrimSpace(o.Ticker) == "" || seen[o.ID] ||
			(o.Status != StatusWorking && o.Status != StatusPartial) ||
			o.FilledShares >= o.Shares || o.Price < 0 || math.IsNaN(o.Price) || math.IsInf(o.Price, 0) {
			return 0, fmt.Errorf("invalid working order in reduction observation")
		}
		if _, _, err := checkedOrderCounts(int64(o.Shares), int64(o.FilledShares), 1, o.Status); err != nil {
			return 0, err
		}
		if o.FilledShares > 0 && (o.FilledPrice <= 0 || math.IsNaN(o.FilledPrice) || math.IsInf(o.FilledPrice, 0)) {
			return 0, fmt.Errorf("missing executed price in reduction observation")
		}
		seen[o.ID] = true
		if o.Ticker != ticker || o.IsBuy != buy {
			continue
		}
		n := o.Shares - o.FilledShares
		if n > capacity {
			return 0, fmt.Errorf("outstanding reductions exceed position")
		}
		capacity -= n
	}
	return capacity, nil
}
