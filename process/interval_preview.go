package process

import (
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

// MaxIntervalPreviewSlots bounds one simulation.
const MaxIntervalPreviewSlots = 4096

type IntervalSlotPlan struct {
	Due       []int64 `json:"due"`
	Skipped   int64   `json:"skipped"`
	NextDue   int64   `json:"next_due"`
	Remaining int64   `json:"remaining"`
}

// PlanIntervalSlots simulates available aligned slots at an explicit asOf,
// inclusive. It does not observe or alter a running watch or worker. "skip"
// selects only the latest due slot; "catch_up" selects up to maxSlots earliest
// due slots. All inputs use the same caller-selected tick unit.
func PlanIntervalSlots(nextDue, asOf, period int64, policy string, maxSlots int) (IntervalSlotPlan, error) {
	if period <= 0 || maxSlots < 1 || (policy != "skip" && policy != "catch_up") {
		return IntervalSlotPlan{}, al.Reject(al.Invalid)
	}
	if maxSlots > MaxIntervalPreviewSlots {
		return IntervalSlotPlan{}, al.Reject(al.Limit)
	}
	plan := IntervalSlotPlan{Due: []int64{}, NextDue: nextDue}
	if nextDue > asOf {
		return plan, nil
	}
	var start, end, step, count, one big.Int
	start.SetInt64(nextDue)
	end.SetInt64(asOf)
	step.SetInt64(period)
	one.SetInt64(1)
	count.Sub(&end, &start).Quo(&count, &step).Add(&count, &one)
	if !count.IsInt64() {
		return IntervalSlotPlan{}, al.Reject(al.Limit)
	}
	n := count.Int64()
	selected := min(int64(maxSlots), n)
	index := int64(0)
	if policy == "skip" {
		selected = 1
		index = n - 1
		plan.Skipped = index
	}
	plan.Remaining = n - index - selected
	var offset, next big.Int
	offset.SetInt64(index+selected).Mul(&offset, &step)
	next.Add(&start, &offset)
	if !next.IsInt64() {
		return IntervalSlotPlan{}, al.Reject(al.Limit)
	}
	plan.NextDue = next.Int64()
	offset.SetInt64(index).Mul(&offset, &step)
	next.Add(&start, &offset)
	plan.Due = make([]int64, 0, selected)
	for range selected {
		plan.Due = append(plan.Due, next.Int64())
		next.Add(&next, &step)
	}
	return plan, nil
}
