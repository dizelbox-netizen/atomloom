package std

import (
	"cmp"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	weightedCapacityMaxDemands  = 4096
	weightedCapacityMaxSegments = weightedCapacityMaxDemands*2 + 1
)

func registerWeightedCapacity(r *al.Registry) error {
	if e := add(r, "time.weighted_overlap_profile", al.Ports{"window": al.Object, "demands": al.Records}, al.Records, weightedOverlapProfile); e != nil {
		return e
	}
	return add(r, "time.capacity_violations", al.Ports{"window": al.Object, "demands": al.Records, "capacity": al.Int}, al.Records, weightedCapacityViolations)
}

type weightedCapacityEvent struct {
	at, delta int64
}

type weightedCapacitySegment struct {
	start, end, demand int64
}

func sweepWeightedCapacity(in al.Inputs) ([]weightedCapacitySegment, error) {
	window, e := availabilityRange(in["window"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	rows := in["demands"].([]any)
	if len(rows) > weightedCapacityMaxDemands {
		return nil, al.Reject(al.Limit)
	}
	events := make([]weightedCapacityEvent, 0, len(rows)*2)
	for _, raw := range rows {
		row := raw.(al.Inputs)
		start, startOK := row["start"].(int64)
		end, endOK := row["end"].(int64)
		units, unitsOK := row["units"].(int64)
		if len(row) != 3 || !startOK || !endOK || !unitsOK || start >= end || units < 0 {
			return nil, al.Reject(al.Invalid)
		}
		left, right := max(start, window.start), min(end, window.end)
		if left < right && units != 0 {
			events = append(events, weightedCapacityEvent{left, units}, weightedCapacityEvent{right, -units})
		}
	}
	slices.SortFunc(events, func(a, b weightedCapacityEvent) int { return cmp.Compare(a.at, b.at) })
	out := make([]weightedCapacitySegment, 0, len(events)+1)
	left := window.start
	var active int64
	var next, delta big.Int
	for i := 0; i < len(events); {
		at := events[i].at
		next.SetInt64(active)
		for i < len(events) && events[i].at == at {
			next.Add(&next, delta.SetInt64(events[i].delta))
			i++
		}
		// No activity is observable between coincident endpoints. Do not
		// reject an intermediate overflow solely due to equal-time sorting.
		if !next.IsInt64() || next.Sign() < 0 {
			return nil, al.Reject(al.Invalid)
		}
		demand := next.Int64()
		if demand != active {
			if left < at {
				out = append(out, weightedCapacitySegment{left, at, active})
			}
			left, active = at, demand
		}
	}
	if left < window.end {
		out = append(out, weightedCapacitySegment{left, window.end, active})
	}
	if len(out) > weightedCapacityMaxSegments {
		return nil, al.Reject(al.Limit)
	}
	return out, nil
}

func weightedOverlapProfile(in al.Inputs) (any, error) {
	segments, e := sweepWeightedCapacity(in)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(segments))
	for _, s := range segments {
		out = append(out, al.Inputs{"start": s.start, "end": s.end, "demand": s.demand})
	}
	return out, nil
}

func weightedCapacityViolations(in al.Inputs) (any, error) {
	limit := in["capacity"].(int64)
	if limit < 0 {
		return nil, al.Reject(al.Invalid)
	}
	segments, e := sweepWeightedCapacity(in)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(segments))
	for _, s := range segments {
		if s.demand > limit {
			out = append(out, al.Inputs{"start": s.start, "end": s.end, "demand": s.demand, "capacity": limit, "excess": s.demand - limit})
		}
	}
	return out, nil
}
