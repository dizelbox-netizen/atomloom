package std

import (
	"context"
	"encoding/json"
	"math/big"
	"math/bits"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	knapsackMaxRows     = 128
	knapsackMaxCapacity = 8192
	knapsackMaxIDBytes  = 128
	knapsackMaxOutput   = 64 << 10
)

type knapsackItem struct {
	id          string
	cost, value int64
}

// A sum of at most 128 nonnegative signed int64 values fits below 2^70.
// Store the exact value in fixed-width words, avoiding per-state big.Int
// allocation. Convert only the final optimum to decimal text.
type knapsackState struct {
	reachable bool
	hi, lo    uint64
}

func registerKnapsack(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "optimization.knapsack_01_int", Version: "1.0.0",
			Inputs: al.Ports{"rows": al.Records, "capacity": al.Int}, Output: al.Object, Effect: al.Pure,
		},
		Apply: knapsack01,
	})
}

func knapsackBetter(a, b knapsackState) bool {
	return a.reachable && (!b.reachable || a.hi > b.hi || a.hi == b.hi && a.lo > b.lo)
}

func knapsack01(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, rowsOK := in["rows"].([]any)
	capacity, capOK := in["capacity"].(int64)
	if !rowsOK || !capOK || capacity < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > knapsackMaxRows || capacity > knapsackMaxCapacity {
		return nil, al.Reject(al.Limit)
	}
	items := make([]knapsackItem, 0, len(rows))
	ids := make(map[string]bool, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, rowOK := raw.(al.Inputs)
		id, idOK := row["id"].(string)
		cost, costOK := row["cost"].(int64)
		value, valueOK := row["value"].(int64)
		if !rowOK || len(row) != 3 || !idOK || len(id) == 0 || !utf8.ValidString(id) || !costOK || !valueOK || cost < 0 || value < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if len(id) > knapsackMaxIDBytes {
			return nil, al.Reject(al.Limit)
		}
		for _, r := range id {
			if unicode.IsControl(r) {
				return nil, al.Reject(al.Invalid)
			}
		}
		if ids[id] {
			return nil, al.Reject(al.Invalid)
		}
		ids[id] = true
		items = append(items, knapsackItem{id, cost, value})
	}

	width := int(capacity) + 1
	prev, next := make([]knapsackState, width), make([]knapsackState, width)
	prev[0].reachable = true
	decisions := make([]uint64, (len(items)*width+63)/64)

	// Exact-cost recurrence: either exclude the current item, or include it
	// from the previous row at spent-cost. Two rows also handle cost=0
	// without reusing the item. On equal value at the same exact cost keep
	// the exclusion; by induction this excludes the largest differing
	// input ordinal, giving deterministic minimal colex subset.
	for i, item := range items {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for spent := 0; spent < width; spent++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			next[spent] = prev[spent]
			if item.cost > int64(spent) {
				continue
			}
			prior := prev[spent-int(item.cost)]
			if !prior.reachable {
				continue
			}
			lo, carry := bits.Add64(prior.lo, uint64(item.value), 0)
			hi, overflow := bits.Add64(prior.hi, 0, carry)
			if overflow != 0 {
				return nil, al.Reject(al.Limit)
			} // unreachable under declared caps
			candidate := knapsackState{true, hi, lo}
			if knapsackBetter(candidate, next[spent]) {
				next[spent] = candidate
				bit := i*width + spent
				decisions[bit/64] |= uint64(1) << uint(bit%64)
			}
		}
		prev, next = next, prev
	}
	// Exact-cost states are visited in ascending cost; only a strictly
	// higher objective replaces the incumbent, so equal value minimizes cost.
	bestCost := 0
	for spent := 1; spent < width; spent++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if knapsackBetter(prev[spent], prev[bestCost]) {
			bestCost = spent
		}
	}
	chosen := make([]bool, len(items))
	remaining := bestCost
	for i := len(items) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		bit := i*width + remaining
		if decisions[bit/64]&(uint64(1)<<uint(bit%64)) != 0 {
			chosen[i] = true
			remaining -= int(items[i].cost)
		}
	}
	if remaining != 0 {
		return nil, al.Reject(al.Failed)
	}
	selected := make([]any, 0, len(items))
	for i, item := range items {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if chosen[i] {
			selected = append(selected, al.Inputs{"ordinal": int64(i), "id": item.id, "cost": item.cost, "value": item.value})
		}
	}
	v := prev[bestCost]
	var total, low big.Int
	total.SetUint64(v.hi)
	total.Lsh(&total, 64)
	total.Add(&total, low.SetUint64(v.lo))
	result := al.Inputs{"capacity": capacity, "total_cost": int64(bestCost), "remaining_capacity": capacity - int64(bestCost), "total_value": total.String(), "selected": selected}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(raw) > knapsackMaxOutput {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return result, nil
}
