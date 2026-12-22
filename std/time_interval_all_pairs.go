package std

import (
	"encoding/json"
	"math"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	intervalAllPairSide    = 256
	intervalAllPairResults = 4096
	intervalAllPairBytes   = 1 << 20
)

func registerIntervalAllPairing(r *al.Registry) error {
	return add(r, "time.pair_all_interval_overlaps", al.Ports{"left": al.Records, "right": al.Records}, al.Records, allIntervalOverlaps)
}

func intervalAllPairInput(rows []any) ([]labeledInterval, error) {
	if len(rows) > intervalAllPairSide {
		return nil, al.Reject(al.Limit)
	}
	out := make([]labeledInterval, 0, len(rows))
	used := make(map[string]bool, len(rows))
	for i, v := range rows {
		row := v.(al.Inputs)
		id, a := row["id"].(string)
		start, b := row["start"].(int64)
		end, c := row["end"].(int64)
		if len(row) != 3 || !a || !b || !c || id == "" || start >= end || used[id] || i > 0 && out[i-1].start > start {
			return nil, al.Reject(al.Invalid)
		}
		if len(id) > 64 {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, labeledInterval{id, start, end})
		used[id] = true
	}
	return out, nil
}

func allIntervalOverlaps(in al.Inputs) (any, error) {
	left, e := intervalAllPairInput(in["left"].([]any))
	if e != nil {
		return nil, e
	}
	right, e := intervalAllPairInput(in["right"].([]any))
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	size := 2
	for _, a := range left {
		for _, b := range right {
			if b.start >= a.end {
				break
			}
			start, end := max(a.start, b.start), min(a.end, b.end)
			if start >= end {
				continue
			}
			if len(out) >= intervalAllPairResults {
				return nil, al.Reject(al.Limit)
			}
			duration := uint64(end) - uint64(start)
			if duration > math.MaxInt64 {
				return nil, al.Reject(al.Invalid)
			}
			row := al.Inputs{"left_id": a.id, "right_id": b.id, "start": start, "end": end, "duration": int64(duration)}
			wire, err := json.Marshal(row)
			if err != nil {
				return nil, al.Reject(al.Invalid)
			}
			size += len(wire)
			if len(out) > 0 {
				size++
			}
			if size > intervalAllPairBytes {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, row)
		}
	}
	return out, nil
}
