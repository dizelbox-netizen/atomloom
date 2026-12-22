package std

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

type recordMultiplicity struct {
	value         al.Inputs
	before, after int64
}

func registerRecordMultisetDiff(r *al.Registry) error {
	return add(r, "records.multiset_diff", al.Ports{"before": al.Records, "after": al.Records}, al.Records, recordMultisetDiff)
}

func recordMultisetDiff(in al.Inputs) (any, error) {
	before, after := in["before"].([]any), in["after"].([]any)
	if len(before) > recordShapeMaxRows || len(after) > recordShapeMaxRows {
		return nil, al.Reject(al.Limit)
	}
	counts := make(map[string]*recordMultiplicity, len(before)+len(after))
	order := make([]*recordMultiplicity, 0, len(before)+len(after))
	inputBytes := 4
	for side, rows := range [][]any{before, after} {
		for i, item := range rows {
			value := item.(al.Inputs)
			if len(value) > recordShapeMaxColumns {
				return nil, al.Reject(al.Limit)
			}
			raw, e := json.Marshal(value)
			if e != nil {
				return bad()
			}
			inputBytes += len(raw)
			if i > 0 {
				inputBytes++
			}
			if inputBytes > recordShapeMaxOutputBytes {
				return nil, al.Reject(al.Limit)
			}
			key := string(raw) // Canonical JSON orders object keys and preserves array order and int64.
			m := counts[key]
			if m == nil {
				m = &recordMultiplicity{value: value}
				counts[key] = m
				order = append(order, m)
			}
			if side == 0 {
				m.before++
			} else {
				m.after++
			}
		}
	}
	out := []any{}
	size := 2
	for _, m := range order {
		if m.before == m.after {
			continue
		}
		row := al.Inputs{"row": m.value, "before": m.before, "after": m.after, "delta": m.after - m.before}
		raw, e := json.Marshal(row)
		if e != nil {
			return bad()
		}
		size += len(raw)
		if len(out) > 0 {
			size++
		}
		if size > recordShapeMaxOutputBytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}
