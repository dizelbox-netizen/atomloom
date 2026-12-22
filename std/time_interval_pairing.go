package std

import al "github.com/dizelbox-netizen/atomloom"

const intervalPairLimit = 1024

type labeledInterval struct {
	id         string
	start, end int64
}

func registerIntervalPairing(r *al.Registry) error {
	return add(r, "time.pair_interval_overlaps", al.Ports{"left": al.Records, "right": al.Records}, al.Records, pairIntervalOverlaps)
}
func pairIntervalOverlaps(in al.Inputs) (any, error) {
	read := func(raw []any) ([]labeledInterval, error) {
		if len(raw) > intervalPairLimit {
			return nil, al.Reject(al.Limit)
		}
		out := make([]labeledInterval, 0, len(raw))
		used := make(map[string]bool, len(raw))
		for i, v := range raw {
			row := v.(al.Inputs)
			id, idOK := row["id"].(string)
			start, sOK := row["start"].(int64)
			end, eOK := row["end"].(int64)
			if len(row) != 3 || !idOK || !sOK || !eOK || start >= end || id == "" || used[id] || (i > 0 && out[i-1].end > start) {
				return nil, al.Reject(al.Invalid)
			}
			if len(id) > 64 {
				return nil, al.Reject(al.Limit)
			}
			used[id] = true
			out = append(out, labeledInterval{id, start, end})
		}
		return out, nil
	}
	left, e := read(in["left"].([]any))
	if e != nil {
		return nil, e
	}
	right, e := read(in["right"].([]any))
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, j := 0, 0; i < len(left) && j < len(right); {
		a, b := left[i], right[j]
		start, end := max(a.start, b.start), min(a.end, b.end)
		if start < end {
			out = append(out, al.Inputs{"left_id": a.id, "right_id": b.id, "start": start, "end": end})
		}
		if a.end <= b.end {
			i++
		}
		if b.end <= a.end {
			j++
		}
	}
	return out, nil
}
