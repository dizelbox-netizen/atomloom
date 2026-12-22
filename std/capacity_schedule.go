package std

import (
	"cmp"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const maxCapacityOverrides = 4096

type capacitySpan struct{ start, end, capacity int64 }
type capacityBalanceSpan struct{ start, end, demand, capacity int64 }

func registerCapacitySchedule(r *al.Registry) error {
	ports := al.Ports{"window": al.Object, "demands": al.Records, "default_capacity": al.Int, "overrides": al.Records}
	if e := add(r, "time.scheduled_capacity_profile", ports, al.Records, scheduledCapacityProfile); e != nil {
		return e
	}
	return add(r, "time.scheduled_capacity_totals", ports, al.Object, scheduledCapacityTotals)
}

func capacitySchedule(in al.Inputs) ([]capacityBalanceSpan, error) {
	window, e := availabilityRange(in["window"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	fallback := in["default_capacity"].(int64)
	if fallback < 0 {
		return nil, al.Reject(al.Invalid)
	}
	overrides := in["overrides"].([]any)
	if len(overrides) > maxCapacityOverrides {
		return nil, al.Reject(al.Limit)
	}
	schedule := make([]capacitySpan, 0, len(overrides))
	for _, raw := range overrides {
		rec := raw.(al.Inputs)
		start, startOK := rec["start"].(int64)
		end, endOK := rec["end"].(int64)
		capacity, capacityOK := rec["capacity"].(int64)
		if len(rec) != 3 || !startOK || !endOK || !capacityOK || start >= end || capacity < 0 {
			return nil, al.Reject(al.Invalid)
		}
		schedule = append(schedule, capacitySpan{start, end, capacity})
	}
	slices.SortFunc(schedule, func(a, b capacitySpan) int { return cmp.Compare(a.start, b.start) })
	levels := make([]capacitySpan, 0, 2*len(schedule)+1)
	left := window.start
	for i, s := range schedule {
		if i > 0 && schedule[i-1].end > s.start {
			return nil, al.Reject(al.Conflict)
		}
		start, end := max(s.start, window.start), min(s.end, window.end)
		if start >= end {
			continue
		}
		if left < start {
			levels = append(levels, capacitySpan{left, start, fallback})
		}
		levels = append(levels, capacitySpan{start, end, s.capacity})
		left = end
	}
	if left < window.end {
		levels = append(levels, capacitySpan{left, window.end, fallback})
	}
	demand, e := sweepWeightedCapacity(in)
	if e != nil {
		return nil, e
	}
	out := make([]capacityBalanceSpan, 0, len(demand)+len(levels))
	for i, j := 0, 0; i < len(demand) && j < len(levels); {
		d, c := demand[i], levels[j]
		start, end := max(d.start, c.start), min(d.end, c.end)
		if n := len(out); n > 0 && out[n-1].end == start && out[n-1].demand == d.demand && out[n-1].capacity == c.capacity {
			out[n-1].end = end
		} else {
			out = append(out, capacityBalanceSpan{start, end, d.demand, c.capacity})
		}
		if d.end <= c.end {
			i++
		}
		if c.end <= d.end {
			j++
		}
	}
	return out, nil
}

func scheduledCapacityProfile(in al.Inputs) (any, error) {
	spans, e := capacitySchedule(in)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(spans))
	for _, s := range spans {
		out = append(out, al.Inputs{"start": s.start, "end": s.end, "demand": s.demand, "capacity": s.capacity, "excess": max(s.demand-s.capacity, 0)})
	}
	return out, nil
}

func scheduledCapacityTotals(in al.Inputs) (any, error) {
	spans, e := capacitySchedule(in)
	if e != nil {
		return nil, e
	}
	var served, idle, shortage, overloaded big.Int
	var duration, level, amount big.Int
	accumulate := func(to *big.Int, units int64) {
		to.Add(to, amount.Mul(&duration, level.SetInt64(units)))
	}
	for _, s := range spans {
		duration.Sub(duration.SetInt64(s.end), level.SetInt64(s.start))
		accumulate(&served, min(s.demand, s.capacity))
		accumulate(&idle, max(s.capacity-s.demand, 0))
		if s.demand > s.capacity {
			accumulate(&shortage, s.demand-s.capacity)
			overloaded.Add(&overloaded, &duration)
		}
	}
	return al.Inputs{"served_unit_ticks": served.String(), "idle_unit_ticks": idle.String(),
		"shortage_unit_ticks": shortage.String(), "overloaded_ticks": overloaded.String()}, nil
}
