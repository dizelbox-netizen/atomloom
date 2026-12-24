package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"slices"
)

func registerDataTransformWave40(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.build_resource_tick_slack_int", Version: "1.0.0", Inputs: al.Ports{"slots": al.Records, "uses": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: buildResourceTickSlack},
		{Descriptor: al.Spec{Name: "records.find_joint_resource_tick_windows_int", Version: "1.0.0", Inputs: al.Ports{"slots": al.Records, "needs": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: findJointResourceTickWindows},
		{Descriptor: al.Spec{Name: "records.plan_ordered_resource_tick_requests_int", Version: "1.0.0", Inputs: al.Ports{"slots": al.Records, "requests": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: planOrderedResourceTickRequests},
		{Descriptor: al.Spec{Name: "records.plan_divisible_resource_tick_work_int", Version: "1.0.0", Inputs: al.Ports{"slots": al.Records, "requests": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: planDivisibleResourceTickWork},
		{Descriptor: al.Spec{Name: "records.admit_resource_tick_bundles_int", Version: "1.0.0", Inputs: al.Ports{"slots": al.Records, "bundles": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: admitResourceTickBundles},
		{Descriptor: al.Spec{Name: "records.allocate_max_min_integer_fair_int", Version: "1.0.0", Inputs: al.Ports{"capacity": al.Int, "requests": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: allocateMaxMinIntegerFair},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave40Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}

type wave40Cell struct {
	resource string
	tick     int64
}
type wave40Use struct {
	cell   wave40Cell
	amount int64
}
type wave40Need struct {
	resource string
	amount   int64
}

func wave40Uses(ctx context.Context, raw any, capField string) ([]wave40Use, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, e
	}
	out := make([]wave40Use, 0, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		res, e := wave12Text(r["resource"])
		if e != nil {
			return nil, e
		}
		tick, ok := r["tick"].(int64)
		a, ok2 := r[capField].(int64)
		if len(r) != 3 || !ok || !ok2 || a < 0 || capField != "capacity" && a == 0 {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, wave40Use{wave40Cell{res, tick}, a})
	}
	return out, nil
}
func wave40Slots(ctx context.Context, raw any) (map[wave40Cell]int64, []wave40Cell, []int64, error) {
	rows, e := wave40Uses(ctx, raw, "capacity")
	if e != nil {
		return nil, nil, nil, e
	}
	slots := map[wave40Cell]int64{}
	order := make([]wave40Cell, 0, len(rows))
	ticks := make([]int64, 0, len(rows))
	for _, r := range rows {
		if _, ok := slots[r.cell]; ok {
			return nil, nil, nil, al.Reject(al.Conflict)
		}
		slots[r.cell] = r.amount
		order = append(order, r.cell)
		ticks = append(ticks, r.cell.tick)
	}
	slices.Sort(ticks)
	ticks = slices.Compact(ticks)
	return slots, order, ticks, nil
}
func wave40Needs(raw any) ([]wave40Need, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, e
	}
	if len(rows) == 0 || len(rows) > 16 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]wave40Need, 0, len(rows))
	seen := map[string]bool{}
	for _, raw := range rows {
		r := raw.(al.Inputs)
		k, e := wave12Text(r["resource"])
		if e != nil {
			return nil, e
		}
		a, ok := r["amount"].(int64)
		if len(r) != 2 || !ok || a <= 0 || seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		out = append(out, wave40Need{k, a})
	}
	return out, nil
}
func buildResourceTickSlack(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave40Start(ctx, in, 2); e != nil {
		return nil, e
	}
	slots, order, _, e := wave40Slots(ctx, in["slots"])
	if e != nil {
		return nil, e
	}
	uses, e := wave40Uses(ctx, in["uses"], "amount")
	if e != nil {
		return nil, e
	}
	totals := map[wave40Cell]*big.Int{}
	for _, u := range uses {
		if totals[u.cell] == nil {
			totals[u.cell] = new(big.Int)
			if _, ok := slots[u.cell]; !ok {
				order = append(order, u.cell)
			}
		}
		totals[u.cell].Add(totals[u.cell], big.NewInt(u.amount))
	}
	if len(order) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(order))
	for _, c := range order {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sum := totals[c]
		if sum == nil {
			sum = new(big.Int)
		}
		var capacity, slack any
		status := "unknown"
		if cap, ok := slots[c]; ok {
			capacity = cap
			v := new(big.Int).Sub(big.NewInt(cap), sum)
			slack = v.String()
			status = "within"
			if v.Sign() < 0 {
				status = "over"
			}
		}
		out = append(out, al.Inputs{"resource": c.resource, "tick": c.tick, "capacity": capacity, "used": sum.String(), "slack": slack, "status": status})
	}
	return wave12Finish(ctx, out)
}
func wave40Fits(slots map[wave40Cell]int64, t int64, needs []wave40Need, work *int) (bool, error) {
	for _, n := range needs {
		(*work)++
		if *work > 1048576 {
			return false, al.Reject(al.Limit)
		}
		if slots[wave40Cell{n.resource, t}] < n.amount {
			return false, nil
		}
	}
	return true, nil
}
func wave40Consecutive(a, b int64) bool { return a != math.MaxInt64 && a+1 == b }
func findJointResourceTickWindows(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave40Start(ctx, in, 2); e != nil {
		return nil, e
	}
	slots, _, ticks, e := wave40Slots(ctx, in["slots"])
	if e != nil {
		return nil, e
	}
	needs, e := wave40Needs(in["needs"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	work := 0
	var start, end, count int64
	flush := func() {
		if count > 0 {
			out = append(out, al.Inputs{"start": start, "end": end, "count": count})
			count = 0
		}
	}
	for _, t := range ticks {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		fit, e := wave40Fits(slots, t, needs, &work)
		if e != nil {
			return nil, e
		}
		if !fit {
			flush()
			continue
		}
		if count > 0 && !wave40Consecutive(end, t) {
			flush()
		}
		if count == 0 {
			start = t
		}
		end = t
		count++
	}
	flush()
	return wave12Finish(ctx, out)
}
func wave40ID(r al.Inputs, seen map[string]bool) (string, error) {
	id, e := wave12Text(r["id"])
	if e != nil {
		return "", e
	}
	if seen[id] {
		return "", al.Reject(al.Conflict)
	}
	seen[id] = true
	return id, nil
}
func planOrderedResourceTickRequests(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave40Start(ctx, in, 2); e != nil {
		return nil, e
	}
	slots, _, ticks, e := wave40Slots(ctx, in["slots"])
	if e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["requests"])
	if e != nil {
		return nil, e
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	seen := map[string]bool{}
	work := 0
	for _, raw := range rows {
		r := raw.(al.Inputs)
		id, e := wave40ID(r, seen)
		if e != nil {
			return nil, e
		}
		a, ok := r["earliest"].(int64)
		b, ok2 := r["latest"].(int64)
		n, ok3 := r["duration"].(int64)
		if len(r) != 5 || !ok || !ok2 || !ok3 || a > b || n < 1 || n > 4096 {
			return nil, al.Reject(al.Invalid)
		}
		needs, e := wave40Needs(r["needs"])
		if e != nil {
			return nil, e
		}
		run := int64(0)
		var last int64
		result := al.Inputs{"id": id, "status": "unplaced", "start": nil, "end": nil}
		for i, t := range ticks {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if t < a || t > b {
				continue
			}
			fit, e := wave40Fits(slots, t, needs, &work)
			if e != nil {
				return nil, e
			}
			if !fit {
				run = 0
				continue
			}
			if run > 0 && !wave40Consecutive(last, t) {
				run = 0
			}
			run++
			last = t
			if run == n {
				startIndex := i - int(n) + 1
				for _, q := range ticks[startIndex : i+1] {
					for _, need := range needs {
						slots[wave40Cell{need.resource, q}] -= need.amount
					}
				}
				result["status"], result["start"], result["end"] = "placed", ticks[startIndex], t
				break
			}
		}
		out = append(out, result)
	}
	return wave12Finish(ctx, out)
}
func planDivisibleResourceTickWork(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave40Start(ctx, in, 2); e != nil {
		return nil, e
	}
	slots, _, ticks, e := wave40Slots(ctx, in["slots"])
	if e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["requests"])
	if e != nil {
		return nil, e
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	seen := map[string]bool{}
	partsCount := 0
	for _, raw := range rows {
		r := raw.(al.Inputs)
		id, e := wave40ID(r, seen)
		if e != nil {
			return nil, e
		}
		resource, e := wave12Text(r["resource"])
		if e != nil {
			return nil, e
		}
		a, ok := r["earliest"].(int64)
		b, ok2 := r["latest"].(int64)
		amount, ok3 := r["amount"].(int64)
		rate, ok4 := r["max_per_tick"].(int64)
		if len(r) != 6 || !ok || !ok2 || !ok3 || !ok4 || a > b || amount <= 0 || rate <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		remaining := amount
		proposed := make([]wave40Use, 0)
		for _, t := range ticks {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if t < a || t > b {
				continue
			}
			c := wave40Cell{resource, t}
			take := min(remaining, min(rate, slots[c]))
			if take <= 0 {
				continue
			}
			proposed = append(proposed, wave40Use{c, take})
			remaining -= take
			if remaining == 0 {
				break
			}
		}
		parts := make([]any, 0)
		status := "unplaced"
		if remaining == 0 {
			status = "placed"
			partsCount += len(proposed)
			if partsCount > 4096 {
				return nil, al.Reject(al.Limit)
			}
			for _, p := range proposed {
				slots[p.cell] -= p.amount
				parts = append(parts, al.Inputs{"tick": p.cell.tick, "amount": p.amount})
			}
		}
		out = append(out, al.Inputs{"id": id, "status": status, "parts": parts})
	}
	return wave12Finish(ctx, out)
}
func admitResourceTickBundles(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave40Start(ctx, in, 2); e != nil {
		return nil, e
	}
	slots, _, _, e := wave40Slots(ctx, in["slots"])
	if e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["bundles"])
	if e != nil {
		return nil, e
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	seen := map[string]bool{}
	work := 0
	for _, raw := range rows {
		r := raw.(al.Inputs)
		id, e := wave40ID(r, seen)
		if e != nil {
			return nil, e
		}
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		uses, e := wave40Uses(ctx, r["uses"], "amount")
		if e != nil {
			return nil, e
		}
		if len(uses) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		work += len(uses)
		if work > 32768 {
			return nil, al.Reject(al.Limit)
		}
		uniq := map[wave40Cell]bool{}
		bad := make([]any, 0)
		for i, u := range uses {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if uniq[u.cell] {
				return nil, al.Reject(al.Conflict)
			}
			uniq[u.cell] = true
			if slots[u.cell] < u.amount {
				bad = append(bad, int64(i))
			}
		}
		accepted := len(bad) == 0
		if accepted {
			for _, u := range uses {
				slots[u.cell] -= u.amount
			}
		}
		out = append(out, al.Inputs{"id": id, "accepted": accepted, "insufficient_uses": bad})
	}
	return wave12Finish(ctx, out)
}
func allocateMaxMinIntegerFair(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave40Start(ctx, in, 2); e != nil {
		return nil, e
	}
	capacity, ok := in["capacity"].(int64)
	if !ok || capacity < 0 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave12Rows(in["requests"])
	if e != nil {
		return nil, e
	}
	ids := make([]string, 0, len(rows))
	demands := make([]int64, 0, len(rows))
	seen := map[string]bool{}
	var hi int64
	for _, raw := range rows {
		r := raw.(al.Inputs)
		id, e := wave40ID(r, seen)
		if e != nil {
			return nil, e
		}
		d, ok := r["demand"].(int64)
		if len(r) != 2 || !ok || d < 0 {
			return nil, al.Reject(al.Invalid)
		}
		ids = append(ids, id)
		demands = append(demands, d)
		hi = max(hi, d)
	}
	feasible := func(level int64) bool {
		remaining := capacity
		for _, d := range demands {
			v := min(d, level)
			if v > remaining {
				return false
			}
			remaining -= v
		}
		return true
	}
	var lo int64
	for lo < hi {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		mid := lo + (hi-lo)/2 + (hi-lo)%2
		if feasible(mid) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	remaining := capacity
	allocated := make([]int64, len(demands))
	for i, d := range demands {
		allocated[i] = min(lo, d)
		remaining -= allocated[i]
	}
	out := make([]any, 0, len(ids))
	for i, id := range ids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if remaining > 0 && allocated[i] < demands[i] {
			allocated[i]++
			remaining--
		}
		out = append(out, al.Inputs{"id": id, "allocated": allocated[i], "unfilled": demands[i] - allocated[i]})
	}
	return wave12Finish(ctx, out)
}
